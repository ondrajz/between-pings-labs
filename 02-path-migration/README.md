[Between Pings](../) / Lab 02

# Can I stop accepting traffic on the old path?

Replace one IPv4 route from A to B. Wait for the GoVPP call to return, then
send packet **501**. When it reaches the receiver via B, how many older
packets are still on the way via A?

```text
                         ┌── A (eth1) ───┐
UDP sender ──── VPP ─────┤               ├── one UDP socket
                         └── B (eth2) ───┘   198.51.100.42:40322
```

## Replay

The [recording](example/) is included. Replay and tests use the Go 1.24+
standard library and work offline.

```sh
git clone https://github.com/ondrajz/between-pings-labs.git
cd between-pings-labs/02-path-migration
go run .            # Summary and trial 2, both paths open
go run . -trial 42  # Stop accepting A when 501 arrives via B
go test .
```

The detail view lists packets 489–513 in **receiver arrival order**. Time
zero is the arrival of 501, which can differ from the first arrival via B.
Use `go run . -json -trial 42` for the complete trial with Unix nanoseconds.

### Trial 42

The sender wrote 500, replaced the route, then wrote 501. Packet 501
arrived first. The receiver accepted it on B and stopped accepting A.

```text
                         Sent       Arrived       Receiver
501 via B            -2.782 ms      0.000 ms      accepted
500 via A            -3.899 ms     +6.987 ms      rejected
```

The capture shows all 1,000 probes. The application accepted 992. It
rejected 493–500, all sent before the route change. Other packets on B
continued to arrive between them.

### All 120 trials

Each scenario ran 30 times. “Late A” counts arrivals on A after 501
arrived on B. The delays are added by Linux `netem`.

| Scenario | A → B delay | Trials with late A | Late A packets | Receiver outcome |
|---|---:|---:|---:|---|
| `equal` | 1 → 1 ms | 0/30 | 0 | ✅ All accepted |
| `faster` | 10 → 1 ms | 30/30 | 241 | ✅ All accepted |
| `slower` | 1 → 10 ms | 0/30 | 0 | ✅ All accepted |
| `retire` | 10 → 1 ms | 30/30 | 232 | ⚠️ **232 rejected by design** |

All 120,000 probes reached the receiver exactly once. All 60,000 sent after
the API returned arrived via B. The two 10 → 1 ms scenarios are separate
runs, so their late counts differ. In `slower` the median interval from
the last arrival via A to the first via B was 11.00 ms.

## Run a new experiment

Use a disposable Linux x86-64 host with Bash, rootful Docker and kernel
support for `sch_netem`. The image builds both Go binaries. The host doesn't
need Go or VPP.

```sh
./run.sh 1   # One trial of each scenario
./run.sh     # 30 each, about 2½ minutes after the build
```

Each run saves `probes.pcap.gz` and `run.json` in a new `results/run-…/`
directory. Replay one with `go run . -trial 4 results/run-XXXXXXXX`, using
your run ID. Expect different packet counts and timings across runs.

Docker runs with `--network none`, `NET_ADMIN` for veth pairs and qdiscs,
and `SYS_ADMIN` for network namespaces. Only the new output directory is
mounted. The build downloads checksum-verified upstream VPP 25.10 packages
and GoVPP v0.13.0.

## What is measured

* The [sender](live/probe_linux.go) schedules 1,000 numbered UDP datagrams
  at 1 ms intervals on one socket. When 501 is due, that same goroutine
  calls [IPRouteAddDel](live/controller.go) once with `IsMultipath=false`
  and waits for its return before sending 501. Packets 1–500 were sent
  before the call. A queued packet from that group can still take B.
* [VPP](live/setup.sh) runs single-threaded with static neighbors and
  AF_PACKET qdisc bypass disabled. Linux `netem` adds delay on each
  outgoing link. The [runner](live/run_linux.go) rotates the four scenarios,
  checks the route before and after each change and leaves 100 ms to drain
  the links before resetting them.
* One receiver namespace owns both interfaces. The UDP socket uses
  `IP_PKTINFO` to identify the path. In `retire`, reading 501 on B makes
  the application reject any subsequent A packets in this trial. Both links
  stay up. The receiver logs rejected sequence numbers separately.
* `tcpdump` observes both receiver interfaces before the socket decision.
  Each probe carries `PM01`, a 32-bit trial ID, a 32-bit sequence and a
  64-bit timestamp taken just before `WriteToUDP`, in network byte order.
  All timestamps use the same host clock. Nanosecond storage doesn't imply
  nanosecond accuracy.
* The [replay](replay.go) checks the schedule, marker timing and path,
  unique delivery, capture drops, receiver counts, late A sequences and
  rejection decisions. Incomplete or inconsistent recordings fail validation.
  It counts a probe as reordered when a higher sequence has already arrived.

This tests a receiver policy. It doesn't measure the VPP lookup instant,
the effects of removing a physical link, or a universally safe wait time.
