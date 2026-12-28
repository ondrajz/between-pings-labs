package main

import (
	"cmp"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/ondrajz/between-pings-labs/02-path-migration/internal/record"
)

type probe struct {
	Seq           int
	Path          string
	Send, Arrival int64
}

type result struct {
	record.Trial
	Packets                   []probe
	MarkerTime, LastA, FirstB int64
	Reordered, PostCallA      int
}

func replay(dir string) ([]result, error) {
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		return nil, err
	}
	run := record.Run{CaptureDrops: -1}
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, err
	}
	if run.CaptureDrops != 0 || run.Ports[0] <= 0 || run.Ports[1] <= 0 || run.Ports[0] == run.Ports[1] {
		return nil, errors.New("expected two receiver interfaces and zero capture drops")
	}
	n := len(run.Trials)
	if n == 0 || n%len(record.Scenarios) != 0 {
		return nil, errors.New("incomplete schedule")
	}
	results := make([]result, n)
	for i, scenario := range record.Schedule(n / len(record.Scenarios)) {
		t := run.Trials[i]
		if t.ID != i+1 || t.Scenario != scenario || t.Start <= 0 || t.End <= t.Start {
			return nil, fmt.Errorf("trial %d: invalid metadata", i+1)
		}
		results[i] = result{Trial: t, Packets: make([]probe, record.Probes)}
	}
	f, err := os.Open(filepath.Join(dir, "probes.pcap.gz"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer func() { _ = z.Close() }()
	if err := readCapture(z, run.Ports, results); err != nil {
		return nil, err
	}
	for i := range results {
		if err := results[i].analyze(); err != nil {
			return nil, fmt.Errorf("trial %d: %w", i+1, err)
		}
	}
	return results, nil
}

// The lab writes nanosecond PCAP: Linux SLL2, IPv4, UDP, 20-byte probe.
func readCapture(r io.Reader, ports [2]int, results []result) error {
	le, be := binary.LittleEndian, binary.BigEndian
	var header [24]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	if le.Uint32(header[:]) != 0xa1b23c4d || le.Uint32(header[20:]) != 276 {
		return errors.New("expected little-endian nanosecond PCAP with Linux SLL2")
	}
	var h [16]byte
	var frame [68]byte
	for {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if le.Uint32(h[8:]) != 68 || le.Uint32(h[12:]) != 68 || le.Uint32(h[4:]) >= 1e9 {
			return errors.New("invalid PCAP record")
		}
		if _, err := io.ReadFull(r, frame[:]); err != nil {
			return err
		}
		if be.Uint16(frame[:]) != 0x0800 || frame[20] != 0x45 || frame[29] != 17 ||
			be.Uint16(frame[40:]) != 40321 || be.Uint16(frame[42:]) != 40322 ||
			string(frame[48:52]) != record.Magic {
			return errors.New("unexpected UDP frame")
		}
		id, seq := int(be.Uint32(frame[52:])), int(be.Uint32(frame[56:]))
		if id < 1 || id > len(results) || seq < 1 || seq > record.Probes {
			return fmt.Errorf("unknown probe %d:%d", id, seq)
		}
		p := &results[id-1].Packets[seq-1]
		if p.Seq != 0 {
			return fmt.Errorf("duplicate probe %d:%d", id, seq)
		}
		switch int(be.Uint32(frame[4:])) {
		case ports[0]:
			p.Path = "A"
		case ports[1]:
			p.Path = "B"
		default:
			return errors.New("unknown receiver interface")
		}
		p.Seq = seq
		p.Send = int64(be.Uint64(frame[60:]))
		p.Arrival = int64(le.Uint32(h[:]))*1e9 + int64(le.Uint32(h[4:]))
	}
}

func (r *result) analyze() error {
	var counts [2]int
	var prev int64
	for i, p := range r.Packets {
		if p.Seq != i+1 {
			return fmt.Errorf("missing probe %d at receiver", i+1)
		}
		if p.Send < prev || p.Arrival < p.Send || (p.Seq < record.Marker && p.Send > r.Start) ||
			(p.Seq >= record.Marker && p.Send < r.End) {
			return fmt.Errorf("invalid timing for probe %d", p.Seq)
		}
		prev = p.Send
		if p.Path == "A" {
			counts[0]++
			r.LastA = max(r.LastA, p.Arrival)
			if p.Seq >= record.Marker {
				r.PostCallA++
			}
		} else {
			counts[1]++
			if r.FirstB == 0 || p.Arrival < r.FirstB {
				r.FirstB = p.Arrival
			}
			if p.Seq == record.Marker {
				r.MarkerTime = p.Arrival
			}
		}
	}
	if r.MarkerTime == 0 || r.LastA == 0 {
		return errors.New("expected traffic via A and marker 501 via B")
	}
	slices.SortStableFunc(r.Packets, func(a, b probe) int { return cmp.Compare(a.Arrival, b.Arrival) })
	var late []int
	highest := 0
	for _, p := range r.Packets {
		if p.Seq < highest {
			r.Reordered++
		}
		highest = max(highest, p.Seq)
		if p.Path == "A" && p.Arrival > r.MarkerTime {
			late = append(late, p.Seq)
		}
	}
	if counts != r.Received || !slices.Equal(late, r.LateA) {
		return fmt.Errorf("capture and socket disagree: counts %v vs %v, late A %v vs %v", counts, r.Received, late, r.LateA)
	}
	var rejected []int
	if r.CloseA {
		rejected = late
	}
	if !slices.Equal(rejected, r.Rejected) || r.Accepted != record.Probes-len(rejected) {
		return errors.New("receiver decisions disagree with capture")
	}
	return nil
}
