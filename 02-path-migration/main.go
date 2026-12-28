package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"

	"github.com/ondrajz/between-pings-labs/02-path-migration/internal/record"
)

func main() {
	log.SetFlags(0)
	id := flag.Int("trial", 2, "trial to inspect, numbered from 1")
	asJSON := flag.Bool("json", false, "print the selected trial with nanosecond timestamps")
	flag.Parse()
	dir := "example"
	if flag.NArg() == 1 {
		dir = flag.Arg(0)
	} else if flag.NArg() > 1 {
		log.Fatal("usage: go run . [-trial ID] [-json] [recording-directory]")
	}
	results, err := replay(dir)
	if err != nil {
		log.Fatal(err)
	}
	if *id < 1 || *id > len(results) {
		log.Fatalf("trial must be between 1 and %d", len(results))
	}
	r := results[*id-1]
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(r); err != nil {
			log.Fatal(err)
		}
		return
	}
	fmt.Printf("Receiver capture: %d unique probes, none missing, no capture drops\n", len(results)*record.Probes)
	fmt.Println("Scenario   A/B ms    Runs  Runs with late A  Late A  Reordered  Rejected  Median last A - #501")
	for _, s := range record.Scenarios {
		var delta []int64
		var late, affected, reordered, rejected int
		for _, trial := range results {
			if trial.Scenario != s {
				continue
			}
			delta = append(delta, trial.LastA-trial.MarkerTime)
			if len(trial.LateA) > 0 {
				affected++
			}
			late += len(trial.LateA)
			reordered += trial.Reordered
			rejected += len(trial.Rejected)
		}
		slices.Sort(delta)
		medianMS := float64(delta[(len(delta)-1)/2]+delta[len(delta)/2]) / 2e6
		fmt.Printf("%-9s %2d/%-2d %7d %17d %7d %10d %9d %+17.3f ms\n", s.Name, s.A, s.B, len(delta), affected, late, reordered, rejected, medianMS)
	}
	fmt.Printf("\nTrial %d (%s) in receiver order. Time zero = arrival of #501 on B.\n", r.ID, r.Name)
	fmt.Println("Sequence   Path    Sent (ms)   Arrived (ms)   Decision")
	for _, p := range r.Packets {
		if p.Seq < record.Marker-12 || p.Seq > record.Marker+12 {
			continue
		}
		decision := "accepted"
		if slices.Contains(r.Rejected, p.Seq) {
			decision = "rejected"
		}
		if p.Seq == record.Marker {
			decision += " (marker)"
		}
		fmt.Printf("%8d %6s %12.3f %14.3f   %s\n", p.Seq, p.Path, float64(p.Send-r.MarkerTime)/1e6, float64(p.Arrival-r.MarkerTime)/1e6, decision)
	}
	fmt.Printf("A after #501: %v; sent after GoVPP returned and seen on A: %d\n", r.LateA, r.PostCallA)
	fmt.Printf("Accepted: %d; rejected: %d; first B minus last A: %+.3f ms\n", r.Accepted, len(r.Rejected), float64(r.FirstB-r.LastA)/1e6)
}
