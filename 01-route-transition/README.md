[Between Pings](../) / Lab 01

# What happens to packets when a route changes?

Move one IPv4 prefix from next hop A to B in [FD.io VPP](https://fd.io/).
Count which numbered UDP probes reach each receiver, then compare the packet
timestamps with the [GoVPP](https://github.com/FDio/govpp) calls.

## Replay the two posts

The capture is included. Replay uses only the Go 1.24+ standard library
and runs offline without Docker or elevated privileges.

```sh
git clone https://github.com/ondrajz/between-pings-labs.git
cd between-pings-labs/01-route-transition
go run .
```

The command checks all 63 trials and prints two examples from the recording.
Use `go run . -trial 13 -trial 18` to select them explicitly.

### Missing packets

[Where did packets 1998 and 1999 go?](https://www.linkedin.com/feed/update/urn:li:activity:7540098652246040576/)

Both methods finish with the same route via B. The difference is how the
[controller](live/controller.go) gets there:

| Method | GoVPP calls | Probes sent | Runs with loss | Missing |
| --- | --- | ---: | ---: | ---: |
| Delete + add | Delete A, wait for the reply, add B | 120,000 | ⚠️ **5/30** | **9** |
| Replace | Add B with `IsMultipath=false` in one request | 120,000 | ✅ 0/30 observed | 0 |

In trial 13, all four of these probes reached the router:

```text
Sequence        1997    1998    1999    2000
Receiver          A       —       —       B
```

### Packet 2001

[Packet 2001 took the new path.](https://www.linkedin.com/posts/ondrajz_packet-2001-was-already-at-the-router-before-share-7542653813480943616-ErRQ/)

In trial 18, a replacement, the Linux capture and the controller log show:

```text
−1,635 µs   Packet 2001 at ingress
     0 µs   Controller starts the replacement
  +252 µs   Packet 2001 on egress B
  +315 µs   GoVPP call returns
```

Across 30 replacements, 29 probes in 21 runs appeared at ingress before the
call and still took B. Five probes in three runs appeared on B before the
call returned. All 59,961 probes captured at ingress **after** return went to B.

The capture points are outside VPP. They cannot establish when VPP looked up
the route, applied the change, or whether forwarding paused. Zero observed
loss in this sample is no guarantee of lossless replacement.

## Run a new experiment

Use a disposable **Linux x86-64** machine with Bash and rootful Docker.
The first build downloads the upstream packages and Go dependencies.
The experiment runs in a container with `--network none`. It needs `NET_ADMIN`
and `SYS_ADMIN` to create private network namespaces and veth pairs. Only the
new output directory is mounted from the host.

```sh
./run.sh 1    # Quick check: three controls and one pair, about 20 s after build
./run.sh      # Full experiment: three controls and 30 pairs, about 4.5 min
```

Each run prints the results and saves `probes.pcap.gz` and `run.json` under a
new `results/run-…/` directory. Pass that directory to `go run .` to replay
it, for example `go run . -trial 4 results/run-XXXXXXXX` with your run ID.
Trial IDs start at zero. By default the analyzer shows the first
delete/add trial with loss and the first replacement with egress B before
return. If either event never occurs, it shows the first trial of that method.
Expect different timings and loss counts across runs.

```text
                                             ┌─ A  10.23.1.2
UDP sender ── 1,000 probes/s ── VPP table 77 ┤
10.23.0.2                                    └─ B  10.23.2.2
```

* Upstream VPP 25.10, single-threaded, AF_PACKET, static neighbors and GoVPP
  v0.13.0. Each receiver owns `198.51.100.42/32` in its own namespace.
  Only the next hop for `198.51.100.0/24` changes.
* Each trial sends one UDP flow for four seconds, with sequence numbers
  0–3999. Updates start near two seconds, with seeded jitter of ±4 ms.
  The [Go runner](live/run_linux.go) checks the route before and after each trial.
  The [sender and receivers](live/probe_linux.go) use separate network namespaces.
  The runner leaves 100 ms for queued probes to drain before resetting the
  route. Go's timer scheduling and jitter sequence differ from the original recording.
* Trials 0 and 1 hold A and B steady. Trial 2 deliberately waits 50 ms between
  delete and add to check that the test detects loss. These controls are
  excluded from the comparison. Subsequent trials alternate delete/add and replace.
* One Linux SLL2 capture covers all three router interfaces. The [analyzer](replay.go)
  pairs `(trial, sequence)` across interfaces, checks capture drops, missing
  ingress probes and duplicate delivery, and compares egress totals with the
  two UDP applications. `run.json` holds interface indices (ingress, A, B),
  receiver counts and client call boundaries in Unix nanoseconds.

`go test .` checks the published recording against the original results.
