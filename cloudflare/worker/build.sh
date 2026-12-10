#!/bin/sh
set -eu
mkdir -p build
cd ../backend
GOOS=js GOARCH=wasm go build -tags nethttpomithttp2 -trimpath -ldflags="-s -w" -o ../cloudflare/build/museum.wasm ./cmd/worker
install -m 644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" ../cloudflare/build/wasm_exec.js
