// Run inside the private network created by setup.sh.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ondrajz/between-pings-labs/01-route-transition/internal/record"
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

func startCapture() func() {
	cmd := exec.Command("tcpdump", "-i", "any", "-y", "LINUX_SLL2", "-n", "-B", "8192",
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
		log.Fatal("usage: record trials-per-method")
	}
	pairs, err := strconv.Atoi(os.Args[1])
	if err != nil || pairs < 1 {
		log.Fatal("expected a positive number of trials")
	}
	methods := record.Schedule(pairs)
	var run record.Run
	for i := range 3 {
		iface, err := net.InterfaceByName(fmt.Sprintf("port%d", i))
		check(err)
		run.Ports = append(run.Ports, iface.Index)
	}
	conn, err := govpp.Connect("/run/route-api.sock")
	check(err)
	defer conn.Disconnect()
	c := newController(ip.NewServiceClient(conn))
	sender, a, b := endpoint(0), endpoint(1), endpoint(2)
	defer func() { check(sender.Close()) }()
	countsA, countsB := receive(a, len(methods)), receive(b, len(methods))
	stopCapture := startCapture()
	rng := rand.New(rand.NewPCG(4891, 1))
	for id, method := range methods {
		fmt.Printf("Trial %d/%d: %s\n", id, len(methods)-1, method)
		initial, final := "A", "B"
		switch method {
		case "steady-B":
			initial = "B"
		case "steady-A":
			final = "A"
		}
		c.update(initial)
		checkRoute(initial)
		started, done := make(chan struct{}), make(chan struct{})
		go send(sender, id, started, done)
		<-started
		jitter := time.Duration(rng.IntN(8001)-4000) * time.Microsecond
		time.Sleep(2*time.Second + jitter)
		calls := c.move(method)
		<-done
		// Let queued probes leave VPP before the next trial resets the route.
		time.Sleep(100 * time.Millisecond)
		checkRoute(final)
		run.Trials = append(run.Trials, record.Trial{ID: id, Method: method, Sent: record.Probes, Calls: calls})
	}
	time.Sleep(time.Second)
	stopCapture()
	check(a.Close())
	check(b.Close())
	left, right := <-countsA, <-countsB
	for i := range run.Trials {
		run.Trials[i].Received = []int{left[i], right[i]}
	}
	data, err := json.MarshalIndent(run, "", "  ")
	check(err)
	check(os.WriteFile("/output/run.json", append(data, '\n'), 0644))
}
