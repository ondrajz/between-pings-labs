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

	"github.com/ondrajz/between-pings-labs/02-path-migration/internal/record"
	"golang.org/x/sys/unix"
)

var target = &net.UDPAddr{IP: net.IPv4(198, 51, 100, 42), Port: 40322}

// Only socket creation needs the endpoint namespace. The socket stays there
// when the calling thread returns to the router namespace.
func endpoint(port int, ports *[2]int) *net.UDPConn {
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
	} else {
		for i := range ports {
			iface, err := net.InterfaceByName(fmt.Sprintf("eth%d", i+1))
			check(err)
			ports[i] = iface.Index
		}
	}
	conn, err := net.ListenUDP("udp4", addr)
	check(unix.Setns(int(router.Fd()), unix.CLONE_NEWNET))
	check(err)
	return conn
}

func send(conn *net.UDPConn, c controller, t *record.Trial) {
	var packet [20]byte
	copy(packet[:], record.Magic)
	binary.BigEndian.PutUint32(packet[4:], uint32(t.ID))
	start := time.Now()
	for seq := 1; seq <= record.Probes; seq++ {
		time.Sleep(time.Until(start.Add(time.Duration(seq-1) * time.Millisecond)))
		// The same goroutine sends from one socket on both sides of the call.
		if seq == record.Marker {
			t.Start, t.End = c.replace("B")
		}
		binary.BigEndian.PutUint32(packet[8:], uint32(seq))
		binary.BigEndian.PutUint64(packet[12:], uint64(time.Now().UnixNano()))
		_, err := conn.WriteToUDP(packet[:], target)
		check(err)
	}
}

func receive(conn *net.UDPConn, ports [2]int, cases []record.Scenario) <-chan []record.Receiver {
	raw, err := conn.SyscallConn()
	check(err)
	check(raw.Control(func(fd uintptr) {
		check(unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_PKTINFO, 1))
	}))
	done := make(chan []record.Receiver, 1)
	go func() {
		stats := make([]record.Receiver, len(cases))
		marked := make([]bool, len(cases))
		seen := make([][record.Probes + 1]bool, len(cases))
		var buf [64]byte
		oob := make([]byte, unix.CmsgSpace(unix.SizeofInet4Pktinfo))
		for {
			n, size, _, _, err := conn.ReadMsgUDP(buf[:], oob)
			if errors.Is(err, net.ErrClosed) {
				done <- stats
				return
			}
			check(err)
			i := int(binary.BigEndian.Uint32(buf[4:])) - 1
			seq := int(binary.BigEndian.Uint32(buf[8:]))
			if n != 20 || string(buf[:4]) != record.Magic || i < 0 || i >= len(cases) || seq < 1 || seq > record.Probes {
				log.Fatal("unexpected UDP payload")
			}
			if seen[i][seq] {
				log.Fatalf("duplicate probe %d:%d", i+1, seq)
			}
			seen[i][seq] = true
			msgs, err := unix.ParseSocketControlMessage(oob[:size])
			check(err)
			if len(msgs) != 1 || msgs[0].Header.Type != unix.IP_PKTINFO || len(msgs[0].Data) < 4 {
				log.Fatal("missing IP_PKTINFO")
			}
			ifindex := int(binary.NativeEndian.Uint32(msgs[0].Data))
			s := &stats[i]
			switch ifindex {
			case ports[0]:
				s.Received[0]++
				if marked[i] {
					s.LateA = append(s.LateA, seq)
					if cases[i].CloseA {
						s.Rejected = append(s.Rejected, seq)
						continue
					}
				}
			case ports[1]:
				s.Received[1]++
				if seq == record.Marker {
					marked[i] = true
				}
			default:
				log.Fatal("unknown receiving interface")
			}
			s.Accepted++
		}
	}()
	return done
}
