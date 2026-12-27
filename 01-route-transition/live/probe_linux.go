package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/ondrajz/between-pings-labs/01-route-transition/internal/record"
	"golang.org/x/sys/unix"
)

var target = &net.UDPAddr{IP: net.IPv4(198, 51, 100, 42), Port: 40322}

// Only socket creation needs the endpoint namespace. The socket stays there
// when the calling thread returns to the router namespace.
func endpoint(port int) *net.UDPConn {
	pid, err := os.ReadFile(fmt.Sprintf("/run/ns%d", port))
	check(err)
	ns, err := os.Open("/proc/" + strings.TrimSpace(string(pid)) + "/ns/net")
	check(err)
	defer func() { check(ns.Close()) }()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	router, err := os.Open("/proc/thread-self/ns/net")
	check(err)
	defer func() { check(router.Close()) }()
	check(unix.Setns(int(ns.Fd()), unix.CLONE_NEWNET))
	addr := target
	if port == 0 {
		addr = &net.UDPAddr{IP: net.IPv4(10, 23, 0, 2), Port: 40321}
	}
	conn, err := net.ListenUDP("udp4", addr)
	check(unix.Setns(int(router.Fd()), unix.CLONE_NEWNET))
	check(err)
	return conn
}

func send(conn *net.UDPConn, tid int, started, done chan<- struct{}) {
	var packet [12]byte
	copy(packet[:], record.Magic)
	binary.BigEndian.PutUint32(packet[4:], uint32(tid))
	start := time.Now()
	for seq := range record.Probes {
		time.Sleep(time.Until(start.Add(time.Duration(seq) * time.Millisecond)))
		binary.BigEndian.PutUint32(packet[8:], uint32(seq))
		_, err := conn.WriteToUDP(packet[:], target)
		check(err)
		if seq == 0 {
			close(started)
		}
	}
	close(done)
}

func receive(conn *net.UDPConn, trials int) <-chan []int {
	done := make(chan []int, 1)
	go func() {
		counts := make([]int, trials)
		var buf [64]byte
		for {
			n, _, err := conn.ReadFromUDP(buf[:])
			if errors.Is(err, net.ErrClosed) {
				done <- counts
				return
			}
			check(err)
			tid := binary.BigEndian.Uint32(buf[4:])
			if n != 12 || string(buf[:4]) != record.Magic || int(tid) >= trials {
				log.Fatal("unexpected UDP payload")
			}
			counts[tid]++
		}
	}()
	return done
}
