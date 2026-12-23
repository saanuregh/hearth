#!/bin/sh
# Packs the web app in each format that browsers unpack: scripts/pack.sh <hearth.wasm> <folder>
# It has to be there as gzip. Where brotli or zstd is not installed, the server does without that format.
set -eu
program=$1
folder=$2

pack() { # <ending> <tool> <options>
  packed=$folder/hearth.wasm.$1
  tool=$2
  shift 2
  if ! command -v "$tool" >/dev/null; then
    rm -f "$packed"
    echo "$tool is not installed, so browsers cannot download the web app in that smaller format"
  elif ! "$tool" -dc "$packed" 2>/dev/null | cmp -s - "$program"; then
    "$tool" "$@" -c "$program" >"$packed"
  fi
}

pack br brotli -q 11 &
brotli=$!
pack zst zstd -q -19 & # a higher level needs more memory to unpack than browsers allow
zstd=$!
pack gz gzip -9 -n
wait $brotli
wait $zstd
