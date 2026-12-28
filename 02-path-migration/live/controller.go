//go:build linux

package main

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"time"

	"go.fd.io/govpp/binapi/fib_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
)

type controller struct {
	client ip.RPCService
	prefix ip_types.Prefix
	paths  map[string]fib_types.FibPath
}

func newController(client ip.RPCService) controller {
	interfaces := cli("show", "interface")
	prefix, err := ip_types.ParsePrefix("198.51.100.0/24")
	check(err)
	paths := make(map[string]fib_types.FibPath)
	for i, name := range []string{"A", "B"} {
		pattern := fmt.Sprintf(`(?m)^host-port%d\s+(\d+)\s+up`, i+1)
		match := regexp.MustCompile(pattern).FindStringSubmatch(interfaces)
		if match == nil {
			log.Fatalf("missing interface for %s:\n%s", name, interfaces)
		}
		index, err := strconv.ParseUint(match[1], 10, 32)
		check(err)
		hop, err := ip_types.ParseIP4Address(fmt.Sprintf("10.23.%d.2", i+1))
		check(err)
		paths[name] = fib_types.FibPath{
			SwIfIndex: uint32(index), Weight: 1,
			Nh: fib_types.FibPathNh{Address: ip_types.AddressUnionIP4(hop)},
		}
	}

	return controller{client, prefix, paths}
}

func (c controller) replace(path string) (int64, int64) {
	req := &ip.IPRouteAddDel{
		IsAdd: true, IsMultipath: false,
		Route: ip.IPRoute{TableID: 77, Prefix: c.prefix, Paths: []fib_types.FibPath{c.paths[path]}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now().UnixNano()
	_, err := c.client.IPRouteAddDel(ctx, req)
	end := time.Now().UnixNano()
	check(err)
	return start, end
}
