#!/usr/bin/env bash
# 一键复跑：gofmt、go vet、给定+加固测试（含 race）、准入清单审计重建。
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export GOCACHE="${GOCACHE:-/tmp/gocache-batch55-go-app-procure-10}"
export GOPATH="${GOPATH:-/tmp/gopath-batch55-go-app-procure-10}"
export GOTMPDIR="${GOTMPDIR:-/tmp}"
mkdir -p "$GOCACHE" "$GOPATH" artifacts

echo "== gofmt check =="
UNFORMATTED="$(gofmt -l procure_supplier_onboarding.go tests cmd)"
if [ -n "$UNFORMATTED" ]; then
  echo "gofmt needs formatting: $UNFORMATTED"
  exit 1
fi
echo "gofmt clean"

echo "== go vet ./... =="
go vet ./...

echo "== go test ./... -count=1 -v =="
go test ./... -count=1 -v | tee artifacts/test_run_verbose.txt

echo "== go test ./... -count=1 -race =="
go test ./... -count=1 -race | tee artifacts/test_run_race.txt

echo "== admission checklist audit (cmd/audit) =="
go run ./cmd/audit | tee artifacts/admission_checklist_report.txt

echo "ALL VERIFY STEPS PASSED"
