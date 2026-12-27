// A persistent GoVPP client. Each input line triggers one update and returns its timings.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"go.fd.io/govpp"
	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
)

type call struct {
	Op    string `json:"op"`
	Start int64  `json:"start_ns"`
	End   int64  `json:"end_ns"`
}

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: control A_sw_if_index B_sw_if_index")
	}
	conn, err := govpp.Connect("/run/route-api.sock")
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Disconnect()
	client := ip.NewServiceClient(conn)
	prefix, err := ip_types.ParsePrefix("198.51.100.0/24")
	if err != nil {
		log.Fatal(err)
	}
	paths := make(map[string]fib_types.FibPath)
	for i, name := range []string{"A", "B"} {
		index, err := strconv.ParseUint(os.Args[i+1], 10, 32)
		if err != nil {
			log.Fatal(err)
		}
		hop, err := ip_types.ParseIP4Address(fmt.Sprintf("10.23.%d.2", i+1))
		if err != nil {
			log.Fatal(err)
		}
		paths[name] = fib_types.FibPath{
			SwIfIndex: uint32(index), Weight: 1,
			Nh: fib_types.FibPathNh{Address: ip_types.AddressUnionIP4(hop)},
		}
	}

	update := func(op string) call {
		req := &ip.IPRouteAddDel{
			IsAdd: op != "delete", IsMultipath: false,
			Route: ip.IPRoute{TableID: 77, Prefix: prefix},
		}
		if req.IsAdd {
			req.Route.Paths = []fib_types.FibPath{paths[op]}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		start := time.Now().UnixNano()
		_, err := client.IPRouteAddDel(ctx, req)
		end := time.Now().UnixNano()
		if err != nil {
			log.Fatal(err)
		}
		return call{op, start, end}
	}

	input := bufio.NewScanner(os.Stdin)
	output := json.NewEncoder(os.Stdout)
	for input.Scan() {
		var calls []call
		switch cmd := input.Text(); cmd {
		case "A", "B":
			calls = append(calls, update(cmd))
		case "delete-add", "pause":
			calls = append(calls, update("delete"))
			if cmd == "pause" {
				time.Sleep(50 * time.Millisecond)
			}
			calls = append(calls, update("B"))
		default:
			log.Fatalf("unknown command %q", cmd)
		}
		if err := output.Encode(calls); err != nil {
			log.Fatal(err)
		}
	}
	if err := input.Err(); err != nil {
		log.Fatal(err)
	}
}
