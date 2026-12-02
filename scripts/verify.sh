#!/usr/bin/env bash
# 一键复跑：给定 15 用例 + 并发/恢复补跑 8 用例、race 检测、逐单审计重建。
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export GOCACHE="${GOCACHE:-/tmp/gocache-batch55-go-app-org-07}"
export GOPATH="${GOPATH:-/tmp/gopath-batch55-go-app-org-07}"
mkdir -p "$GOCACHE" "$GOPATH" artifacts

echo "== gofmt check =="
UNFORMATTED="$(gofmt -l org_management_chain_snapshot.go cmd/audit/main.go tests/supplement_concurrency_test.go)"
if [ -n "$UNFORMATTED" ]; then
  echo "gofmt needs formatting: $UNFORMATTED"
  exit 1
fi

echo "== go vet ./... =="
go vet ./...

echo "== go test ./... -count=1 -v (15 given cases + 8 supplement cases) =="
go test ./... -count=1 -v | tee artifacts/test_run_verbose.txt

echo "== go test ./... -count=1 -race =="
go test ./... -count=1 -race | tee artifacts/test_run_race.txt

echo "== audit reconstruction (per-order chain report) =="
go run ./cmd/audit | tee artifacts/chain_snapshot_audit_report.txt

echo "ALL VERIFY STEPS PASSED"
