package main

import (
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/ondrajz/between-pings-labs/01-route-transition/internal/record"
)

type probe struct {
	ingress, a, b int64
}

type result struct {
	record.Trial
	probes                              []probe
	missing                             []int
	firstB                              int
	early, beforeReturn, afterA, afterB int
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
	if run.CaptureDrops != 0 || len(run.Ports) != 3 {
		return nil, errors.New("expected zero capture drops and three interface indices")
	}
	n := len(run.Trials)
	if n < 5 || n%2 == 0 {
		return nil, errors.New("incomplete trial schedule")
	}
	results := make([]result, n)
	for id, method := range record.Schedule((n - 3) / 2) {
		t := run.Trials[id]
		if t.ID != id || t.Method != method || t.Sent != record.Probes {
			return nil, fmt.Errorf("unexpected trial %d: expected %s with %d probes", id, method, record.Probes)
		}
		results[id] = result{Trial: t, probes: make([]probe, t.Sent)}
	}
	file, err := os.Open(filepath.Join(dir, "probes.pcap.gz"))
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	stream, err := gzip.NewReader(file)
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	if err := readCapture(stream, run.Ports, results); err != nil {
		return nil, err
	}
	for i := range results {
		if err := results[i].analyze(); err != nil {
			return nil, fmt.Errorf("trial %d: %w", i, err)
		}
	}
	return results, nil
}

// Lab PCAP layout: SLL2 (20 bytes), IPv4 (20), UDP (8), payload (12).
func readCapture(r io.Reader, ports []int, results []result) error {
	le, be := binary.LittleEndian, binary.BigEndian
	var header [24]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return err
	}
	if le.Uint32(header[:]) != 0xa1b2c3d4 || le.Uint32(header[20:]) != 276 {
		return errors.New("expected little-endian microsecond PCAP with Linux SLL2")
	}
	var h [16]byte
	var frame [65535]byte
	for {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		size, original := le.Uint32(h[8:]), le.Uint32(h[12:])
		if size < 60 || size > original || original > uint32(len(frame)) {
			return errors.New("invalid capture record length")
		}
		if _, err := io.ReadFull(r, frame[:size]); err != nil {
			return err
		}
		if be.Uint16(frame[:]) != 0x0800 || frame[20] != 0x45 || frame[29] != 17 ||
			be.Uint16(frame[40:]) != 40321 || be.Uint16(frame[42:]) != 40322 ||
			string(frame[48:52]) != record.Magic {
			return errors.New("expected an IPv4 UDP lab probe")
		}
		id, seq := be.Uint32(frame[52:]), be.Uint32(frame[56:])
		if id >= uint32(len(results)) || seq >= record.Probes {
			return fmt.Errorf("unexpected probe %d:%d", id, seq)
		}
		p := &results[id].probes[seq]
		port := slices.Index(ports, int(be.Uint32(frame[4:])))
		if port < 0 {
			return errors.New("unknown capture interface")
		}
		dst := [3]*int64{&p.ingress, &p.a, &p.b}[port]
		if *dst != 0 {
			return fmt.Errorf("duplicate probe %d:%d on port %d", id, seq, port)
		}
		*dst = int64(le.Uint32(h[:]))*1e9 + int64(le.Uint32(h[4:]))*1000
	}
}

func (r *result) analyze() error {
	counts := []int{0, 0}
	r.firstB = -1
	var call record.Call
	if r.Method == "replace" && len(r.Calls) == 1 {
		call = r.Calls[0]
	}
	for seq, p := range r.probes {
		switch {
		case p.ingress == 0:
			return fmt.Errorf("missing ingress probe %d", seq)
		case p.a != 0 && p.b != 0:
			return fmt.Errorf("duplicate delivery of probe %d", seq)
		case p.a == 0 && p.b == 0:
			r.missing = append(r.missing, seq)
			continue
		case max(p.a, p.b) < p.ingress:
			return fmt.Errorf("egress precedes ingress for probe %d", seq)
		}
		if p.a != 0 {
			counts[0]++
		} else {
			counts[1]++
			if r.firstB < 0 {
				r.firstB = seq
			}
		}
		if r.Method == "replace" {
			if p.b != 0 && p.ingress < call.Start {
				r.early++
			}
			if p.b != 0 && p.b < call.End {
				r.beforeReturn++
			}
			if p.ingress > call.End {
				if p.a != 0 {
					r.afterA++
				} else {
					r.afterB++
				}
			}
		}
	}
	if !slices.Equal(counts, r.Received) {
		return fmt.Errorf("egress counts %v disagree with receivers %v", counts, r.Received)
	}
	if r.Method == "steady-A" || r.Method == "steady-B" {
		if len(r.Calls) != 0 || len(r.missing) != 0 ||
			(r.Method == "steady-A" && counts[1] != 0) || (r.Method == "steady-B" && counts[0] != 0) {
			return fmt.Errorf("failed %s control", r.Method)
		}
		return nil
	}
	if r.probes[0].a == 0 || r.probes[r.Sent-1].b == 0 {
		return errors.New("expected a transition from A to B")
	}
	if r.Method == "pause" && len(r.missing) == 0 {
		return errors.New("positive control detected no loss")
	}
	ops := []string{"delete", "B"}
	if r.Method == "replace" {
		ops = []string{"B"}
	}
	if len(r.Calls) != len(ops) {
		return errors.New("unexpected number of calls")
	}
	prev := r.probes[0].ingress
	for i, c := range r.Calls {
		if c.Op != ops[i] || c.Start < prev || c.Start >= c.End || c.End >= r.probes[r.Sent-1].ingress {
			return errors.New("invalid call log")
		}
		prev = c.End
	}
	return nil
}
