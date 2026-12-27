"""One fixed UDP flow, identified by (trial, sequence) in the payload."""
import json
import signal
import socket
import struct
import sys
import time
from collections import Counter

wire = struct.Struct("!4sII")
target = ("198.51.100.42", 40322)


def send(sock, trial, count):
    sock.bind(("10.23.0.2", 40321))
    start = time.monotonic()
    for seq in range(count):
        delay = start + seq / 1000 - time.monotonic()
        if delay > 0:
            time.sleep(delay)
        sock.sendto(wire.pack(b"RTv1", trial, seq), target)
        if seq == 0:
            print("ready", flush=True)


def receive(sock):
    counts = Counter()

    def finish(*_):
        print(json.dumps(counts), flush=True)
        sys.exit()

    signal.signal(signal.SIGTERM, finish)
    sock.bind(target)
    print("ready", flush=True)
    while True:
        magic, trial, _ = wire.unpack(sock.recv(1024))
        if magic == b"RTv1":
            counts[trial] += 1


with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as udp:
    if sys.argv[1] == "send":
        send(udp, int(sys.argv[2]), int(sys.argv[3]))
    else:
        receive(udp)
