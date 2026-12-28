// Run inside the private network created by setup.sh.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ondrajz/between-pings-labs/02-path-migration/internal/record"
	"go.fd.io/govpp"
	"go.fd.io/govpp/binapi/ip"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func cli(args ...string) string {
	out, err := exec.Command("vppctl", append([]string{"-s", "/run/route-cli.sock"}, args...)...).CombinedOutput()
	if err != nil {
		log.Fatalf("vppctl: %v: %s", err, out)
	}
	return string(out)
}

func checkRoute(path string) {
	fib := cli("show", "ip", "fib", "table", "77", "198.51.100.42")
	a := strings.Contains(fib, "via 10.23.1.2")
	b := strings.Contains(fib, "via 10.23.2.2")
	if !strings.Contains(fib, "198.51.100.0/24") || a == b || a != (path == "A") {
		log.Fatalf("expected a single path via %s:\n%s", path, fib)
	}
}

func delay(port, ms int) {
	out, err := exec.Command("tc", "qdisc", "replace", "dev", fmt.Sprintf("port%d", port),
		"root", "netem", "delay", fmt.Sprintf("%dms", ms)).CombinedOutput()
	if err != nil {
		log.Fatalf("tc netem (check kernel support for sch_netem): %v: %s", err, out)
	}
}

func startCapture() func() {
	pid, err := os.ReadFile("/run/ns1")
	check(err)
	cmd := exec.Command("nsenter", "-t", strings.TrimSpace(string(pid)), "-n",
		"tcpdump", "-i", "any", "-y", "LINUX_SLL2", "--time-stamp-precision=nano", "-n", "-B", "8192",
		"-Z", "root", "-w", "/output/probes.pcap", "udp and src port 40321 and dst port 40322")
	stderr, err := cmd.StderrPipe()
	check(err)
	check(cmd.Start())
	reader := bufio.NewReader(stderr)
	for {
		line, err := reader.ReadString('\n')
		if strings.Contains(line, "listening on") {
			break
		}
		fmt.Fprint(os.Stderr, line)
		check(err)
	}
	return func() {
		check(cmd.Process.Signal(os.Interrupt))
		stats, err := io.ReadAll(reader)
		check(err)
		check(cmd.Wait())
		fmt.Print(string(stats))
		if !regexp.MustCompile(`(?m)^0 packets dropped by kernel$`).Match(stats) {
			log.Fatal("capture dropped packets or did not report statistics")
		}
	}
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: record trials-per-scenario")
	}
	rounds, err := strconv.Atoi(os.Args[1])
	if err != nil || rounds < 1 || rounds > 1000 {
		log.Fatal("expected 1 to 1000 trials per scenario")
	}
	cases := record.Schedule(rounds)
	var run record.Run
	conn, err := govpp.Connect("/run/route-api.sock")
	check(err)
	defer conn.Disconnect()
	c := newController(ip.NewServiceClient(conn))
	sender, receiver := endpoint(0, nil), endpoint(1, &run.Ports)
	defer func() { check(sender.Close()) }()
	received := receive(receiver, run.Ports, cases)
	stopCapture := startCapture()
	for i, scenario := range cases {
		fmt.Printf("Trial %d/%d: %s\n", i+1, len(cases), scenario.Name)
		delay(1, scenario.A)
		delay(2, scenario.B)
		c.replace("A")
		checkRoute("A")
		trial := record.Trial{ID: i + 1, Scenario: scenario}
		send(sender, c, &trial)
		// Let queued probes leave VPP before the next trial resets the route.
		time.Sleep(100 * time.Millisecond)
		checkRoute("B")
		run.Trials = append(run.Trials, trial)
	}
	time.Sleep(time.Second)
	stopCapture()
	check(receiver.Close())
	stats := <-received
	for i := range run.Trials {
		run.Trials[i].Receiver = stats[i]
	}
	data, err := json.MarshalIndent(run, "", "  ")
	check(err)
	check(os.WriteFile("/output/run.json", append(data, '\n'), 0644))
}
