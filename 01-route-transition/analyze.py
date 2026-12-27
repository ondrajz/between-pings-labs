"""Replay UDP sequence numbers and GoVPP client timings."""
import argparse
import gzip
import json
import struct
from pathlib import Path


def read_capture(path, ports, trials):
    """Map (trial, port, sequence) to Linux capture time in Unix nanoseconds."""
    packets = {tid: [{}, {}, {}] for tid in trials}
    with gzip.open(path, "rb") as stream:
        magic, _, _, _, _, _, link = struct.unpack("<IHHIIII", stream.read(24))
        if magic != 0xA1B2C3D4 or link != 276:
            raise ValueError("expected little-endian microsecond PCAP with Linux SLL2")
        while header := stream.read(16):
            sec, usec, size, original = struct.unpack("<4I", header)
            if not 60 <= size <= original <= 65535:
                raise ValueError("invalid record length")
            frame = stream.read(size)
            if len(frame) != size or frame[:2] != b"\x08\x00" or frame[20] != 0x45 or frame[29] != 17:
                raise ValueError("expected a complete SLL2 / IPv4 / UDP lab probe")
            port = ports.index(struct.unpack_from("!I", frame, 4)[0])
            # Linux SLL2 (20 bytes), IPv4 (20), UDP (8), then our 12-byte payload.
            tag, tid, seq = struct.unpack_from("!4sII", frame, 48)
            if tag != b"RTv1" or tid not in trials or seq >= trials[tid]["sent"]:
                raise ValueError(f"unexpected probe {tid}:{seq}")
            seen = packets[tid][port]
            if seq in seen:
                raise ValueError(f"duplicate probe {tid}:{seq} on port {port}")
            seen[seq] = (sec * 1_000_000 + usec) * 1000
    return packets


def check_trial(trial, ingress, a, b):
    tid, method = trial["trial"], trial["method"]
    if set(ingress) != set(range(trial["sent"])):
        raise ValueError(f"trial {tid}: incomplete ingress capture")
    if a.keys() & b.keys():
        raise ValueError(f"trial {tid}: duplicate delivery across A and B")
    if [len(a), len(b)] != trial["received"]:
        raise ValueError(f"trial {tid}: receiver counts disagree with capture")
    if any(t < ingress[s] for port in (a, b) for s, t in port.items()):
        raise ValueError(f"trial {tid}: egress precedes ingress")

    missing = sorted(ingress.keys() - a.keys() - b.keys())
    calls = trial["calls"]
    if method in ("steady-A", "steady-B"):
        if calls or missing or (b if method == "steady-A" else a):
            raise ValueError(f"trial {tid}: failed {method} control")
    else:
        if 0 not in a or trial["sent"] - 1 not in b:
            raise ValueError(f"trial {tid}: expected a transition from A to B")
        if method == "pause" and not missing:
            raise ValueError(f"trial {tid}: positive control detected no loss")
        ops = ["B"] if method == "replace" else ["delete", "B"]
        times = [c[key] for c in calls for key in ("start_ns", "end_ns")]
        if ([c["op"] for c in calls] != ops or times != sorted(times)
                or not min(ingress.values()) < times[0] < times[-1] < max(ingress.values())):
            raise ValueError(f"trial {tid}: invalid call log")
    return missing


def replay(folder):
    run = json.loads((folder / "run.json").read_text())
    if run["capture_drops"] != 0:
        raise ValueError("capture dropped packets")
    methods = [t["method"] for t in run["trials"]]
    repeats = (len(methods) - 3) // 2
    schedule = ["steady-A", "steady-B", "pause"] + ["delete-add", "replace"] * repeats
    trials = {t["trial"]: t for t in run["trials"]}
    if repeats < 1 or methods != schedule or list(trials) != list(range(len(methods))):
        raise ValueError("incomplete or unexpected trial schedule")
    packets = read_capture(folder / "probes.pcap.gz", run["ports"], trials)
    for tid, trial in trials.items():
        ingress, a, b = packets[tid]
        trial["missing"] = check_trial(trial, ingress, a, b)
        if trial["method"] == "replace":
            call = trial["calls"][0]
            trial["early"] = sum(ingress[s] < call["start_ns"] for s in b)
            trial["before_return"] = sum(t < call["end_ns"] for t in b.values())
            trial["after_a"] = sum(ingress[s] > call["end_ns"] for s in a)
            trial["after_b"] = sum(ingress[s] > call["end_ns"] for s in b)
    return trials, packets


def summary(trials):
    print("Method        Runs     Sent   Runs with loss   Missing")
    for method in ("steady-A", "steady-B", "pause", "delete-add", "replace"):
        rows = [t for t in trials.values() if t["method"] == method]
        sent = sum(t["sent"] for t in rows)
        affected = sum(bool(t["missing"]) for t in rows)
        lost = sum(len(t["missing"]) for t in rows)
        print(f"{method:12} {len(rows):5} {sent:8} {affected:16} {lost:9}")
    replacements = [t for t in trials.values() if t["method"] == "replace"]
    print("\nReplacements:")
    for field, label in [("early", "Ingress before call, forwarded to B"),
                         ("before_return", "Egress B before call returned")]:
        count = sum(t[field] for t in replacements)
        runs = sum(t[field] > 0 for t in replacements)
        print(f"  {label}: {count} packets in {runs}/{len(replacements)} runs")
    a = sum(t["after_a"] for t in replacements)
    b = sum(t["after_b"] for t in replacements)
    print(f"  Ingress after return, delivered to A: {a}, B: {b}")


def show_trial(trial, packets):
    ingress, a, b = packets
    print(f"\nTrial {trial['trial']} ({trial['method']}): A={len(a)}, B={len(b)}, "
          f"missing={len(trial['missing'])}")
    if not trial["calls"]:
        return
    zero = trial["calls"][0]["start_ns"]

    def us(ns):
        return f"{(ns - zero) / 1000:+.0f}"

    print("  Microseconds relative to first GoVPP call:")
    for call in trial["calls"]:
        print(f"  {call['op']}: start {us(call['start_ns'])}, return {us(call['end_ns'])}")
    print("  Sequence   Ingress    Egress   Path")
    for seq in range(max(0, min(b) - 3), min(len(ingress), min(b) + 3)):
        path = "A" if seq in a else "B" if seq in b else "missing"
        timestamp = a.get(seq, b.get(seq))
        egress = us(timestamp) if timestamp is not None else "-"
        print(f"  {seq:8} {us(ingress[seq]):>9} {egress:>9}   {path}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", nargs="?", type=Path, default=Path(__file__).parent / "example")
    parser.add_argument("--trial", type=int, action="append", help="show a trial by ID (repeatable)")
    args = parser.parse_args()
    trials, packets = replay(args.folder)
    summary(trials)
    ids = args.trial
    if not ids:
        ids = [next((i for i, t in trials.items() if t["method"] == "delete-add" and t["missing"]), 3),
               next((i for i, t in trials.items() if t.get("before_return")), 4)]
    for tid in ids:
        if tid not in trials:
            parser.error(f"no trial {tid} in this recording")
        show_trial(trials[tid], packets[tid])


if __name__ == "__main__":
    main()
