#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
if [[ $# -gt 1 || ! ${1:-30} =~ ^[1-9][0-9]*$ ]]; then
    echo "Usage: ./run.sh [trials-per-scenario]" >&2
    exit 2
fi

image=$(docker build -q --platform linux/amd64 .)
mkdir -p results
out=$(mktemp -d "$PWD/results/run-XXXXXXXX")
echo "Recording to $out"
docker run --rm --platform linux/amd64 --network none --ulimit memlock=-1:-1 \
    --cap-add NET_ADMIN --cap-add SYS_ADMIN --tmpfs /run:rw,size=96m \
    --mount "type=bind,src=$out,dst=/output" "$image" "${1:-30}"
