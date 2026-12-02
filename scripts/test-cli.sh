#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export GOTOOLCHAIN=go1.24.9
export GOMAXPROCS=4
# Legacy mux/pmux tests start fixed-port services and include infinite waits.
go test -race -p 2 ./lib/nps_mux -run '^(TestReceive|TestConnMap|TestMuxClose|TestMuxConcurrentClose|TestMuxAccept|TestBufChain|TestQueueStop|TestPriorityQueue|TestConnQueue)' -count=1 -timeout=90s
go test -race -p 2 ./lib/pmux -run '^(TestPortConn|TestPortListener|TestPortMuxCloseConcurrently)' -count=1 -timeout=60s
go test -race -p 2 ./lib/install ./lib/config ./lib/common ./lib/conn ./lib/file ./lib/rate ./lib/version ./lib/crypt ./lib/goroutine ./server ./server/proxy ./bridge ./web/controllers ./web/views ./client ./cmd/nps -count=1 -timeout=300s
mkdir -p test-results/bin
go test -race -p 2 ./cmd/npc/npc.go ./cmd/npc/security_test.go -count=1 -timeout=60s
CGO_ENABLED=0 go build -p 2 -o test-results/bin/nps ./cmd/nps/nps.go
CGO_ENABLED=0 go build -p 2 -o test-results/bin/npc ./cmd/npc/npc.go
test-results/bin/nps -version
test-results/bin/npc -version
go test ./tests -v -count=1 -timeout=15m
