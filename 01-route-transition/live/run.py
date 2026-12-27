"""Record the route changes, receiver counts and a single router-side capture."""
import json
import random
import re
import signal
import socket
import subprocess as sp
import sys
import time
from pathlib import Path

out = Path("/output")
sent = 4000


def cli(*args):
    return sp.check_output(["vppctl", "-s", "/run/route-cli.sock", *args], text=True)


def check_route(path):
    fib = cli("show", "ip", "fib", "table", "77", "198.51.100.42")
    hops = set(re.findall(r"via 10\.23\.([12])\.2", fib))
    expected = "1" if path == "A" else "2"
    if hops != {expected} or "198.51.100.0/24" not in fib:
        raise RuntimeError(f"expected one route via {path}:\n{fib}")


def endpoint(port, *args):
    pid = Path(f"/run/ns{port}").read_text().strip()
    proc = sp.Popen(["nsenter", "-t", pid, "-n", "python3", "probe.py", *args],
                    stdout=sp.PIPE, text=True)
    if proc.stdout.readline().strip() != "ready":
        raise RuntimeError(f"probe on port {port} failed to start")
    return proc


def update(command):
    controller.stdin.write(command + "\n")
    controller.stdin.flush()
    return json.loads(controller.stdout.readline())


interfaces = cli("show", "interface")
indices = [re.search(rf"^host-port{i}\s+(\d+)\s+up", interfaces, re.M)[1] for i in (1, 2)]
controller = sp.Popen(["./control", *indices], stdin=sp.PIPE, stdout=sp.PIPE, text=True)
receivers = [endpoint(i, "receive") for i in (1, 2)]
capture = sp.Popen(["tcpdump", "-i", "any", "-y", "LINUX_SLL2", "-n", "-B", "8192",
                    "-Z", "root", "-w", str(out / "probes.pcap"),
                    "udp and src port 40321 and dst port 40322"], stderr=sp.PIPE, text=True)
for line in capture.stderr:
    if "listening on" in line:
        break
    print(line, file=sys.stderr, end="")
else:
    raise RuntimeError("capture failed to start")

rng = random.Random(4891)
schedule = ["steady-A", "steady-B", "pause"] + ["delete-add", "replace"] * int(sys.argv[1])
trials = []
for tid, method in enumerate(schedule):
    print(f"Trial {tid}/{len(schedule) - 1}: {method}", flush=True)
    initial = "B" if method == "steady-B" else "A"
    update(initial)
    check_route(initial)
    sender = endpoint(0, "send", str(tid), str(sent))
    time.sleep(2 + rng.uniform(-.004, .004))
    calls = [] if method.startswith("steady") else update("B" if method == "replace" else method)
    if sender.wait(timeout=8):
        raise RuntimeError("probe sender failed")
    check_route("B" if calls else initial)
    trials.append(dict(trial=tid, method=method, sent=sent, calls=calls))

controller.stdin.close()
if controller.wait(timeout=5):
    raise RuntimeError("controller failed")
time.sleep(1)
capture.send_signal(signal.SIGINT)
stats = capture.communicate(timeout=5)[1]
if capture.returncode or not re.search(r"^0 packets dropped by kernel$", stats, re.M):
    raise RuntimeError(stats)
print(stats, end="")
for receiver in receivers:
    receiver.terminate()
    counts = json.loads(receiver.communicate(timeout=5)[0])
    if receiver.returncode:
        raise RuntimeError("receiver failed")
    for trial in trials:
        trial.setdefault("received", []).append(counts.get(str(trial["trial"]), 0))
ports = [socket.if_nametoindex(f"port{i}") for i in range(3)]
(out / "run.json").write_text(json.dumps(dict(ports=ports, capture_drops=0, trials=trials),
                                         indent=2) + "\n")
