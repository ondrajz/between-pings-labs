# Between Pings

Small networking experiments you can replay from a packet capture or run
yourself. Each lab includes the original measurements, the code that checks
them, and a way to collect a fresh recording.

## [01 · What happens to packets when a route changes?](01-route-transition/)

Moving one prefix from A to B left the same route in VPP either way.
Deleting and adding the route lost nine probes across 30 runs. Replacing it
in one call lost none in the recorded sample.

* [Packets 1998 and 1999](01-route-transition/#missing-packets) reached the router. Neither receiver saw them.
* [Packet 2001](01-route-transition/#packet-2001) reached the router before the controller requested a change and took the new path.

Replay both observations with Go 1.24+ and the standard library:

```sh
git clone https://github.com/ondrajz/between-pings-labs.git
cd between-pings-labs/01-route-transition
go run .
```

For a fresh run, see the [Linux and Docker instructions](01-route-transition/#run-a-new-experiment).

## [02 · Can I stop accepting traffic on the old path?](02-path-migration/)

One receiver, two paths. In [trial 42](02-path-migration/#trial-42),
packet 501 arrived on B almost 7 ms before packet 500 arrived on A.
The receiver rejected eight older packets after it saw 501.

From the repository root:

```sh
cd 02-path-migration
go run . -trial 42
```
