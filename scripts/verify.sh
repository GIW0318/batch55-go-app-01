#!/usr/bin/env bash
# 一键复跑 batch55-go-app-finance-02 的全部验证：
#   gofmt 检查 -> go vet -> 全部测试（含 15 个给定用例 + 13 个补充用例）
#   -> -race 检测 -> 生成并发激活记录与账期明细导出样例。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# 沙箱内默认 GOCACHE 路径可能只读；普通环境可直接使用系统缓存或通过环境变量覆盖。
export GOCACHE="${GOCACHE:-/tmp/gocache-batch55-finance-02}"
export GOPATH="${GOPATH:-/tmp/gopath-batch55-finance-02}"
mkdir -p "$GOCACHE" "$GOPATH" artifacts

GO_FILES="finance_billing_run.go tests/test_finance_billing_run_test.go tests/supplement_finance_test.go cmd/finance-demo/main.go"

echo "== gofmt check =="
UNFORMATTED="$(gofmt -l $GO_FILES)"
if [ -n "$UNFORMATTED" ]; then
  echo "gofmt needs formatting: $UNFORMATTED"
  gofmt -d $UNFORMATTED
  exit 1
fi
echo "gofmt clean"

echo "== go vet ./... =="
go vet ./...

echo "== go test ./... -count=1 -v =="
go test ./... -count=1 -v 2>&1 | tee artifacts/test_run_verbose.txt

echo "== go test ./... -count=1 -race =="
go test ./... -count=1 -race 2>&1 | tee artifacts/test_run_race.txt

echo "== race stress: supplement concurrency tests x10 =="
go test ./tests/ -run 'TestSuppFinConcurrent|TestSuppFinSendActivateRace' -count=10 -race 2>&1 | tee artifacts/test_race_stress.txt

echo "== generate deliverable artifacts =="
go run ./cmd/finance-demo -out artifacts 2>&1 | tee artifacts/demo_run.txt

echo "ALL VERIFY STEPS PASSED"
