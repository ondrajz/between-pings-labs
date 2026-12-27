package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ondrajz/between-pings-labs/01-route-transition/internal/record"
)

func TestPublishedRecording(t *testing.T) {
	results, err := replay("example")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 63 || !slices.Equal(examples(results), []int{13, 18}) {
		t.Fatalf("got %d trials, examples %v", len(results), examples(results))
	}
	t.Run("loss", func(t *testing.T) {
		var affected, lost int
		for _, r := range results {
			if len(r.missing) == 0 {
				continue
			}
			switch r.Method {
			case "delete-add":
				affected++
				lost += len(r.missing)
			case "replace":
				t.Errorf("trial %d: lost %v", r.ID, r.missing)
			}
		}
		if affected != 5 || lost != 9 {
			t.Errorf("delete/add: lost %d in %d trials", lost, affected)
		}
		r := results[13]
		if r.probes[1997].a == 0 || !slices.Equal(r.missing, []int{1998, 1999}) || r.firstB != 2000 {
			t.Errorf("trial 13: missing %v, first B %d", r.missing, r.firstB)
		}
	})
	t.Run("packet 2001", func(t *testing.T) {
		p, c := results[18].probes[2001], results[18].Calls[0]
		if p.ingress-c.Start != -1635408 || p.b-c.Start != 251592 || c.End-c.Start != 314557 {
			t.Errorf("trial 18: ingress=%d egress=%d return=%d ns",
				p.ingress-c.Start, p.b-c.Start, c.End-c.Start)
		}
	})
	t.Run("replacement totals", func(t *testing.T) {
		var early, earlyRuns, before, beforeRuns, afterA, afterB int
		for _, r := range results {
			if r.early != 0 {
				earlyRuns++
			}
			if r.beforeReturn != 0 {
				beforeRuns++
			}
			early += r.early
			before += r.beforeReturn
			afterA += r.afterA
			afterB += r.afterB
		}
		got := []int{early, earlyRuns, before, beforeRuns, afterA, afterB}
		if !slices.Equal(got, []int{29, 21, 5, 3, 0, 59961}) {
			t.Errorf("ingress before, B before return, A/B after return: %v", got)
		}
	})
}

func TestBadMeasurements(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    probe
	}{
		{"missing ingress", probe{}},
		{"duplicate delivery", probe{ingress: 1, a: 2, b: 3}},
		{"egress precedes ingress", probe{ingress: 3, a: 2}},
		{"disagree with receivers", probe{ingress: 1, a: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := result{Trial: record.Trial{Method: "steady-A", Sent: 1, Received: []int{0, 0}}, probes: []probe{tc.p}}
			if err := r.analyze(); err == nil || !strings.Contains(err.Error(), tc.name) {
				t.Fatalf("expected %s error, got %v", tc.name, err)
			}
		})
	}
}

func TestRouteResetBeforeDrain(t *testing.T) {
	// All probes arrived once, but the last one took A after traffic switched to B.
	r := result{
		Trial: record.Trial{
			Method: "delete-add", Sent: 3, Received: []int{2, 1},
			Calls: []record.Call{
				{Op: "delete", Start: 3, End: 4},
				{Op: "B", Start: 5, End: 6},
			},
		},
		probes: []probe{{ingress: 1, a: 2}, {ingress: 7, b: 8}, {ingress: 9, a: 10}},
	}
	if err := r.analyze(); err == nil || !strings.Contains(err.Error(), "transition from A to B") {
		t.Fatalf("expected invalid transition, got %v", err)
	}
}

func TestCaptureErrors(t *testing.T) {
	file, err := os.Open("example/probes.pcap.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	// First PCAP record, including the 24-byte file header.
	var data [24 + 16 + 60]byte
	if _, err := io.ReadFull(stream, data[:]); err != nil {
		t.Fatal(err)
	}
	results := []result{{probes: make([]probe, record.Probes)}}
	ports := []int{2, 3, 4}
	if err := readCapture(bytes.NewReader(data[:len(data)-1]), ports, results); err != io.ErrUnexpectedEOF {
		t.Fatalf("truncated record: %v", err)
	}
	repeated := io.MultiReader(bytes.NewReader(data[:]), bytes.NewReader(data[24:]))
	if err := readCapture(repeated, ports, results); err == nil || !strings.Contains(err.Error(), "duplicate probe") {
		t.Fatalf("repeated record: %v", err)
	}
}
