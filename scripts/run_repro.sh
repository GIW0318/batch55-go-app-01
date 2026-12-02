#!/usr/bin/env bash
# Local reproduction entry point for batch55-go-app-support-05.
# Re-runs the original 15 verifier tests plus the extra boundary suite,
# vet/fmt checks, and the scenario driver that regenerates the delivery records
# (coverage ledger, transfer before/after comparison, concurrency and recovery).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${ROOT}"

export GOCACHE="${GOCACHE:-/tmp/gocache-warranty-repro}"
mkdir -p "${GOCACHE}" artifacts

echo "== gofmt =="
UNFORMATTED="$(gofmt -l .)"
if [ -n "${UNFORMATTED}" ]; then
  echo "gofmt needs formatting:"
  echo "${UNFORMATTED}"
  exit 1
fi
echo "gofmt clean"

echo "== go vet =="
go vet ./...

echo "== go test (original 15 + extra boundary suite) =="
go test ./... -count=1

echo "== scenario repro + delivery records =="
go run ./scripts/warranty_repro

echo "ALL REPRO CHECKS PASSED"
