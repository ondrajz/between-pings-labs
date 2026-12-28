#!/usr/bin/env bash
set -euo pipefail
cli() { vppctl -s /run/route-cli.sock "$@"; }

# Endpoint namespaces live only as long as this container.
for i in 0 1; do
    unshare -n sleep infinity &
    pid=$!
    echo "$pid" > "/run/ns$i"
    while [[ $(readlink "/proc/$pid/ns/net") == "$(readlink /proc/self/ns/net)" ]]; do
        sleep .02
    done
    kill -0 "$pid"
    nsenter -t "$pid" -n ip link set lo up
done

# Both egress links terminate in the same namespace and UDP socket.
for i in 0 1 2; do
    pid=$(cat "/run/ns$((i > 0))")
    ip link add "port$i" type veth peer name "eth$i" netns "$pid"
    ip link set "port$i" address "02:00:00:00:01:0$i" up
    ns=(nsenter -t "$pid" -n)
    "${ns[@]}" ip link set "eth$i" address "02:00:00:00:02:0$i" up
    "${ns[@]}" ip addr add "10.23.$i.2/24" dev "eth$i"
    if [[ $i == 0 ]]; then
        "${ns[@]}" ip neigh replace 10.23.0.1 lladdr 02:00:00:00:01:00 dev eth0 nud permanent
        "${ns[@]}" ip route add 198.51.100.0/24 via 10.23.0.1
    elif [[ $i == 1 ]]; then
        "${ns[@]}" ip addr add 198.51.100.42/32 dev lo
    else
        "${ns[@]}" ip route add 10.23.0.0/24 nexthop via 10.23.1.1 nexthop via 10.23.2.1
    fi
done

mkdir -p /run/vpp
vpp unix '{' nodaemon cli-listen /run/route-cli.sock runtime-dir /run/vpp '}' \
    socksvr '{' socket-name /run/route-api.sock '}' \
    plugins '{' plugin default '{' disable '}' plugin af_packet_plugin.so '{' enable '}' '}' \
    buffers '{' buffers-per-numa 4096 '}' >/run/vpp.log 2>&1 &
for _ in {1..100}; do
    [[ -S /run/route-cli.sock && -S /run/route-api.sock ]] && break
    sleep .1
done
cli show version || { cat /run/vpp.log >&2; exit 1; }
cli ip table add 77
for i in 0 1 2; do
    # AF_PACKET must traverse the netem qdiscs.
    cli create host-interface name "port$i" hw-addr "02:00:00:00:01:0$i" qdisc-bypass-disable
    cli set interface ip table "host-port$i" 77
    cli set interface state "host-port$i" up
    cli set interface ip address "host-port$i" "10.23.$i.1/24"
    cli set ip neighbor static "host-port$i" "10.23.$i.2" "02:00:00:00:02:0$i"
done
./record "$1"
gzip /output/probes.pcap
./replay /output
