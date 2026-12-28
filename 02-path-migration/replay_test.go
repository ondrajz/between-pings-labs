package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ondrajz/between-pings-labs/02-path-migration/internal/record"
)

func exampleTrial() result {
	r := result{
		Trial: record.Trial{
			Scenario: record.Scenarios[1], Start: 5001, End: 5005,
			Receiver: record.Receiver{
				Received: [2]int{499, 501}, Accepted: 1000, LateA: []int{499},
			},
		},
	}
	for seq := 1; seq <= record.Probes; seq++ {
		sent := int64(seq * 10)
		p := probe{Seq: seq, Send: sent, Arrival: sent + 1, Path: "B"}
		if seq <= 499 {
			p.Path = "A"
		}
		if seq == 499 {
			p.Arrival = 5012
		}
		r.Packets = append(r.Packets, p)
	}
	return r
}

func TestMarkerIsNotNecessarilyFirstB(t *testing.T) {
	r := exampleTrial()
	if err := r.analyze(); err != nil {
		t.Fatal(err)
	}
	if r.FirstB != 5001 || r.MarkerTime != 5011 || r.LastA != 5012 || r.Reordered != 1 || r.PostCallA != 0 {
		t.Fatal("expected #500, #501, then #499")
	}
	r = exampleTrial()
	r.Scenario = record.Scenarios[3]
	r.Rejected = []int{499}
	r.Accepted--
	if err := r.analyze(); err != nil {
		t.Fatal(err)
	}
}

func TestReceiverChecks(t *testing.T) {
	for _, tc := range []struct {
		want   string
		change func(*result)
	}{
		{"missing probe", func(r *result) { r.Packets[3] = probe{} }},
		{"invalid timing", func(r *result) { r.Packets[500].Send = r.End - 1 }},
		{"marker 501 via B", func(r *result) { r.Packets[500].Path = "A" }},
		{"socket disagree", func(r *result) { r.LateA = nil }},
		{"socket disagree", func(r *result) { r.Received[0]-- }},
		{"receiver decisions", func(r *result) { r.Rejected = []int{499} }},
		{"receiver decisions", func(r *result) { r.CloseA = true }},
	} {
		t.Run(tc.want, func(t *testing.T) {
			r := exampleTrial()
			tc.change(&r)
			if err := r.analyze(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestBrokenCapture(t *testing.T) {
	f, err := os.Open("example/probes.pcap.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = z.Close() }()
	var b [24 + 16 + 68]byte
	if _, err := io.ReadFull(z, b[:]); err != nil {
		t.Fatal(err)
	}
	ports := [2]int{int(binary.BigEndian.Uint32(b[44:])), -1}
	results := []result{{Packets: make([]probe, record.Probes)}}
	if err := readCapture(bytes.NewReader(b[:len(b)-1]), ports, results); err != io.ErrUnexpectedEOF {
		t.Fatalf("truncated frame: %v", err)
	}
	repeated := io.MultiReader(bytes.NewReader(b[:]), bytes.NewReader(b[24:]))
	if err := readCapture(repeated, ports, results); err == nil || !strings.Contains(err.Error(), "duplicate probe") {
		t.Fatalf("duplicate frame: %v", err)
	}
}

func TestRecording(t *testing.T) {
	results, err := replay("example")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 120 {
		t.Fatalf("got %d trials", len(results))
	}
	var late, rejected, reordered, affected [4]int
	for _, r := range results {
		if r.PostCallA != 0 {
			t.Errorf("trial %d: %d post-call probes via A", r.ID, r.PostCallA)
		}
		i := slices.Index(record.Scenarios, r.Scenario)
		late[i] += len(r.LateA)
		rejected[i] += len(r.Rejected)
		reordered[i] += r.Reordered
		if len(r.LateA) > 0 {
			affected[i]++
		}
	}
	if late != [4]int{0, 241, 0, 232} || rejected != [4]int{0, 0, 0, 232} ||
		reordered != [4]int{0, 243, 0, 238} || affected != [4]int{0, 30, 0, 30} {
		t.Errorf("late %v, rejected %v, reordered %v, affected %v", late, rejected, reordered, affected)
	}
	r := results[41]
	if r.LastA-r.MarkerTime != 6987481 || r.Accepted != 992 ||
		!slices.Equal(r.Rejected, []int{493, 494, 495, 496, 497, 498, 499, 500}) {
		t.Errorf("trial 42: last A %+d ns, accepted %d, rejected %v", r.LastA-r.MarkerTime, r.Accepted, r.Rejected)
	}
}
