// Replay the bundled recording or a directory produced by run.sh.
package main

import (
	"flag"
	"fmt"
	"log"
	"strconv"

	"github.com/ondrajz/between-pings-labs/01-route-transition/internal/record"
)

func main() {
	log.SetFlags(0)
	var ids []int
	flag.Func("trial", "show a trial by ID (repeatable)", func(s string) error {
		id, err := strconv.Atoi(s)
		ids = append(ids, id)
		return err
	})
	flag.Parse()
	if flag.NArg() > 1 {
		log.Fatal("usage: go run . [-trial ID ...] [recording-directory]")
	}
	dir := "example"
	if flag.NArg() == 1 {
		dir = flag.Arg(0)
	}
	results, err := replay(dir)
	if err != nil {
		log.Fatal(err)
	}
	if len(ids) == 0 {
		ids = examples(results)
	}
	summary(results)
	for _, id := range ids {
		if id < 0 || id >= len(results) {
			log.Fatalf("no trial %d in this recording", id)
		}
		showTrial(results[id])
	}
}

func examples(results []result) []int {
	ids := []int{3, 4}
	for _, r := range results {
		if r.Method == "delete-add" && len(r.missing) > 0 {
			ids[0] = r.ID
			break
		}
	}
	for _, r := range results {
		if r.beforeReturn > 0 {
			ids[1] = r.ID
			break
		}
	}
	return ids
}

func summary(results []result) {
	fmt.Println("Method        Runs     Sent   Runs with loss   Missing")
	for _, method := range record.Schedule(1) {
		var runs, sent, affected, lost int
		for _, r := range results {
			if r.Method != method {
				continue
			}
			runs++
			sent += r.Sent
			if len(r.missing) > 0 {
				affected++
				lost += len(r.missing)
			}
		}
		fmt.Printf("%-12s %5d %8d %16d %9d\n", method, runs, sent, affected, lost)
	}
	var runs, early, earlyRuns, before, beforeRuns, a, b int
	for _, r := range results {
		if r.Method == "replace" {
			runs++
			if r.early > 0 {
				earlyRuns++
				early += r.early
			}
			if r.beforeReturn > 0 {
				beforeRuns++
				before += r.beforeReturn
			}
			a += r.afterA
			b += r.afterB
		}
	}
	fmt.Println("\nReplacements:")
	fmt.Printf("  Ingress before call, forwarded to B: %d packets in %d/%d runs\n", early, earlyRuns, runs)
	fmt.Printf("  Egress B before call returned: %d packets in %d/%d runs\n", before, beforeRuns, runs)
	fmt.Printf("  Ingress after return, delivered to A: %d, B: %d\n", a, b)
}

func showTrial(r result) {
	fmt.Printf("\nTrial %d (%s): A=%d, B=%d, missing=%d\n", r.ID, r.Method, r.Received[0], r.Received[1], len(r.missing))
	if len(r.Calls) == 0 {
		return
	}
	us := func(ns int64) string {
		return fmt.Sprintf("%+.0f", float64(ns-r.Calls[0].Start)/1000)
	}
	fmt.Println("  Microseconds relative to first GoVPP call:")
	for _, c := range r.Calls {
		fmt.Printf("  %s: start %s, return %s\n", c.Op, us(c.Start), us(c.End))
	}
	fmt.Println("  Sequence   Ingress    Egress   Path")
	for i := max(0, r.firstB-3); i < min(r.Sent, r.firstB+3); i++ {
		p := r.probes[i]
		path, egress := "missing", "-"
		if p.a != 0 {
			path, egress = "A", us(p.a)
		} else if p.b != 0 {
			path, egress = "B", us(p.b)
		}
		fmt.Printf("  %8d %9s %9s   %s\n", i, us(p.ingress), egress, path)
	}
}
