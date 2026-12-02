#!/usr/bin/env bash
# One-click verification for batch55-go-app-privacy-10:
# gofmt, go vet, official + hardening tests (with race), and the audit table rebuild.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
export GOCACHE="${GOCACHE:-/tmp/gocache-privacy-uid64787}"
export GOPATH="${GOPATH:-/tmp/gopath-privacy-uid64787}"
export GOTMPDIR="${GOTMPDIR:-/tmp}"
mkdir -p "$GOCACHE" "$GOPATH" artifacts

echo "== gofmt check =="
UNFORMATTED="$(gofmt -l privacy_processing_agreement_gate.go tests cmd)"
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

echo "== sign/admission checklist audit (cmd/audit) =="
go run ./cmd/audit artifacts/privacy_agreement_checklist_report.md | tee artifacts/privacy_agreement_checklist_console.txt

echo "ALL VERIFY STEPS PASSED"
