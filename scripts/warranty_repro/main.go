// Command warranty_repro re-runs the customer-service warranty scenarios from
// the batch55-go-app-support-05 brief and writes the delivery records:
//
//   - artifacts/warranty_ledger.json / .csv  覆盖判定台账
//   - artifacts/transfer_before_after.md/.json 过户前后对照
//   - artifacts/concurrency_repro.json        并发判定复跑结果
//   - artifacts/snapshot_recovery_record.md/.json 重启恢复与损坏载荷记录
//
// It exits non-zero if any invariant check fails. Only the Go standard library
// and the task module itself are used.
package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	warranty "gsb/batch55-go-app-support-05"
)

var base = time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC)

type check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type recorder struct {
	checks []check
	failed int
}

func (r *recorder) expect(name string, ok bool, detail string) bool {
	r.checks = append(r.checks, check{Name: name, OK: ok, Detail: detail})
	if !ok {
		r.failed++
		fmt.Printf("[FAIL] %s — %s\n", name, detail)
		return false
	}
	fmt.Printf("[PASS] %s\n", name)
	return true
}

func (r *recorder) checkErr(name string, err error) bool {
	if err != nil {
		return r.expect(name, false, fmt.Sprintf("unexpected error: %v", err))
	}
	return r.expect(name, true, "")
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func scopeCNBattery() warranty.CoverageScope {
	return warranty.CoverageScope{Regions: []string{"CN"}, Components: []string{warranty.ComponentBattery}}
}

func joinReasons(reasons []string) string {
	out := ""
	for i, reason := range reasons {
		if i > 0 {
			out += " | "
		}
		out += reason
	}
	return out
}

func sanitizeCell(value string) string {
	out := ""
	for _, r := range value {
		switch r {
		case '|', '\n', '\r':
			out += " "
		default:
			out += string(r)
		}
	}
	return out
}

func main() {
	outDir := flag.String("out", "artifacts", "directory for generated delivery records")
	flag.Parse()
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "create out dir: %v\n", err)
		os.Exit(2)
	}

	rec := &recorder{}
	ledger := runLedgerScenario(rec)
	concurrency := runConcurrencyScenario(rec)
	recovery := runRecoveryScenario(rec, *outDir)

	if err := writeConcurrencyReport(filepath.Join(*outDir, "concurrency_repro.json"), concurrency); err != nil {
		rec.expect("report.concurrency-write", false, err.Error())
		rec.failed++
	}
	if err := writeLedgerReports(*outDir, ledger); err != nil {
		rec.expect("report.ledger-write", false, err.Error())
		rec.failed++
	}
	if err := writeTransferReport(*outDir, ledger.transfer); err != nil {
		rec.expect("report.transfer-write", false, err.Error())
		rec.failed++
	}
	if err := writeRecoveryReport(*outDir, recovery); err != nil {
		rec.expect("report.recovery-write", false, err.Error())
		rec.failed++
	}
	writeSummary(*outDir, rec, ledger, concurrency, recovery)

	fmt.Printf("\n%d check(s) failed, %d total\n", rec.failed, len(rec.checks))
	if rec.failed > 0 {
		os.Exit(1)
	}
	fmt.Println("WARRANTY REPRO ALL CHECKS PASSED")
}

// ---------- Scenario 1-4: decision ledger with the story cases ----------

type ledgerBundle struct {
	decisions []warranty.CoverageDecision
	transfer  transferRecord
}

type transferRecord struct {
	Serial         string                    `json:"serial"`
	BeforeProfile  warranty.WarrantyProfile  `json:"before_profile"`
	AfterProfile   warranty.WarrantyProfile  `json:"after_profile"`
	BeforeDecision warranty.CoverageDecision `json:"before_decision"`
	StoredAfter    warranty.CoverageDecision `json:"stored_after_transfer"`
	OldHolderNew   warranty.CoverageDecision `json:"old_holder_new_ticket"`
	NewHolder      warranty.CoverageDecision `json:"new_holder_ticket"`
	Repairs        []warranty.RepairRecord   `json:"repair_history"`
}

func runLedgerScenario(rec *recorder) ledgerBundle {
	svc := warranty.NewSupportWarrantyCoverage(warranty.WarrantyConfig{
		DefaultWarrantyDays:    365,
		MaxProofsPerSerial:     2,
		MaxExtensionsPerSerial: 3,
	})
	bundle := ledgerBundle{}

	// Case A: two extension contracts synthesize the latest endpoint; never sum.
	const serialSum = "SN-CASE-01"
	_, err := svc.Register(serialSum, "alice", base.AddDate(0, 0, -30))
	rec.checkErr("ledger.register.synthesis", err)
	_, err = svc.AttachProof(warranty.PurchaseProof{
		ProofID: "PR-CASE-01", Serial: serialSum, Holder: "alice", Region: "CN",
		PurchasedAt: base.AddDate(0, 0, -20), ValidUntil: base.AddDate(0, 0, 100), Scope: scopeCNBattery(),
	})
	rec.checkErr("ledger.attach.proof", err)
	_, err = svc.AddExtension(warranty.ExtensionContract{
		ContractID: "EX-CASE-01-1", Serial: serialSum, Holder: "alice",
		StartsAt: base.AddDate(0, 0, -10), EndsAt: base.AddDate(0, 0, 200), Scope: scopeCNBattery(),
	})
	rec.checkErr("ledger.attach.ext1", err)
	_, err = svc.AddExtension(warranty.ExtensionContract{
		ContractID: "EX-CASE-01-2", Serial: serialSum, Holder: "alice",
		StartsAt: base.AddDate(0, 0, 120), EndsAt: base.AddDate(0, 0, 260), Scope: scopeCNBattery(),
	})
	rec.checkErr("ledger.attach.ext2", err)

	judgeAt := base.AddDate(0, 0, 150)
	svc.SetNow(judgeAt)
	affected, err := svc.Expire(judgeAt)
	rec.expect("ledger.expire.open-extensions-count-zero", err == nil && affected == 0,
		fmt.Sprintf("affected=%d err=%v", affected, err))

	covered, err := svc.Evaluate(serialSum, "alice", "FT-CASE-01-COVERED")
	rec.checkErr("ledger.evaluate.synthesis-covered", err)
	rec.expect("ledger.synthesis.state-covered", covered.State == warranty.DecisionStateCovered, covered.State)
	rec.expect("ledger.synthesis.start-is-proof-purchase", covered.CoveredFrom.Equal(base.AddDate(0, 0, -20)),
		covered.CoveredFrom.Format(time.RFC3339))
	rec.expect("ledger.synthesis.end-is-latest-contract", covered.CoveredUntil.Equal(base.AddDate(0, 0, 260)),
		covered.CoveredUntil.Format(time.RFC3339))
	rec.expect("ledger.synthesis.version-counts-evidence", covered.EvidenceVersion == 3,
		fmt.Sprintf("evidenceVersion=%d", covered.EvidenceVersion))

	svc.SetNow(base.AddDate(0, 0, 270))
	late, err := svc.Evaluate(serialSum, "alice", "FT-CASE-01-LATE")
	rec.checkErr("ledger.evaluate.synthesis-late-excluded", err)
	rec.expect("ledger.synthesis.late-excluded", late.State == warranty.DecisionStateExcluded, late.State)
	rec.expect("ledger.synthesis.late-end-retained", late.CoveredUntil.Equal(base.AddDate(0, 0, 260)),
		late.CoveredUntil.Format(time.RFC3339))

	// Case B: transfer invalidates the old holder conclusion; history survives.
	const serialXfer = "SN-CASE-02"
	_, err = svc.Register(serialXfer, "alice", base.AddDate(0, 0, -30))
	rec.checkErr("ledger.register.transfer", err)
	_, err = svc.AttachProof(warranty.PurchaseProof{
		ProofID: "PR-CASE-02", Serial: serialXfer, Holder: "alice", Region: "CN",
		PurchasedAt: base.AddDate(0, 0, -20), ValidUntil: base.AddDate(0, 0, 100), Scope: scopeCNBattery(),
	})
	rec.checkErr("ledger.attach.transfer-proof", err)
	_, err = svc.RecordRepair(serialXfer, "RP-CASE-02-1", "电池更换")
	rec.checkErr("ledger.repair.before-1", err)
	_, err = svc.RecordRepair(serialXfer, "RP-CASE-02-2", "接口清洁")
	rec.checkErr("ledger.repair.before-2", err)

	svc.SetNow(base.AddDate(0, 0, 5))
	beforeDecision, err := svc.Evaluate(serialXfer, "alice", "FT-CASE-02-BEFORE")
	rec.checkErr("ledger.evaluate.before-transfer", err)
	rec.expect("ledger.transfer.before-covered", beforeDecision.State == warranty.DecisionStateCovered, beforeDecision.State)
	beforeProfile, _ := svc.Profile(serialXfer)

	afterProfile, err := svc.TransferOwnership(serialXfer, "bob")
	rec.checkErr("ledger.transfer.ownership", err)
	rec.expect("ledger.transfer.profile-holder", afterProfile.Holder == "bob" && afterProfile.State == warranty.ProfileStateTransferred,
		fmt.Sprintf("holder=%s state=%s", afterProfile.Holder, afterProfile.State))

	storedBefore, ok := svc.Decision("FT-CASE-02-BEFORE")
	rec.expect("ledger.transfer.old-decision-invalidated", ok && storedBefore.State == warranty.DecisionStateInvalidated &&
		storedBefore.DecisionID == beforeDecision.DecisionID,
		fmt.Sprintf("ok=%v state=%s idMatch=%v", ok, storedBefore.State, storedBefore.DecisionID == beforeDecision.DecisionID))

	oldNew, err := svc.Evaluate(serialXfer, "alice", "FT-CASE-02-OLD")
	rec.checkErr("ledger.evaluate.old-holder-after", err)
	rec.expect("ledger.transfer.old-holder-excluded", oldNew.State == warranty.DecisionStateExcluded && len(oldNew.Reasons) > 0,
		fmt.Sprintf("state=%s reasons=%v", oldNew.State, oldNew.Reasons))

	newHolder, err := svc.Evaluate(serialXfer, "bob", "FT-CASE-02-NEW")
	rec.checkErr("ledger.evaluate.new-holder", err)
	rec.expect("ledger.transfer.new-holder-covered", newHolder.State == warranty.DecisionStateCovered,
		fmt.Sprintf("state=%s reasons=%v", newHolder.State, newHolder.Reasons))

	postRepair, err := svc.RecordRepair(serialXfer, "RP-CASE-02-3", "屏幕更换")
	rec.checkErr("ledger.repair.after-transfer", err)
	rec.expect("ledger.transfer.repair-attributed-new-holder", postRepair.Holder == "bob", postRepair.Holder)
	repairs := svc.Repairs(serialXfer)
	rec.expect("ledger.transfer.history-retained", len(repairs) == 3, fmt.Sprintf("repairCount=%d", len(repairs)))

	bundle.transfer = transferRecord{
		Serial:         serialXfer,
		BeforeProfile:  beforeProfile,
		AfterProfile:   afterProfile,
		BeforeDecision: beforeDecision,
		StoredAfter:    storedBefore,
		OldHolderNew:   oldNew,
		NewHolder:      newHolder,
		Repairs:        repairs,
	}

	// Case C: no proof -> manufacture date plus default warranty days.
	const serialFallback = "SN-CASE-03"
	_, err = svc.Register(serialFallback, "carol", base.AddDate(0, 0, -30))
	rec.checkErr("ledger.register.fallback", err)
	svc.SetNow(base.AddDate(0, 0, 10))
	fallback, err := svc.Evaluate(serialFallback, "carol", "FT-CASE-03-FALLBACK")
	rec.checkErr("ledger.evaluate.fallback", err)
	rec.expect("ledger.fallback.covered-by-default-days", fallback.State == warranty.DecisionStateCovered &&
		fallback.CoveredUntil.Equal(base.AddDate(0, 0, 335)),
		fmt.Sprintf("state=%s until=%s", fallback.State, fallback.CoveredUntil.Format(time.RFC3339)))

	// Case D: parallel import registered outside scope region -> review.
	const serialRegion = "SN-CASE-04"
	_, err = svc.Register(serialRegion, "dave", base.AddDate(0, 0, -30))
	rec.checkErr("ledger.register.region", err)
	_, err = svc.AttachProof(warranty.PurchaseProof{
		ProofID: "PR-CASE-04", Serial: serialRegion, Holder: "dave", Region: "US",
		PurchasedAt: base.AddDate(0, 0, -20), ValidUntil: base.AddDate(0, 0, 100),
		Scope: warranty.CoverageScope{Regions: []string{"CN"}, Components: []string{warranty.ComponentBattery}},
	})
	rec.checkErr("ledger.attach.parallel-proof", err)
	svc.SetNow(base.AddDate(0, 0, 10))
	regionDecision, err := svc.Evaluate(serialRegion, "dave", "FT-CASE-04-REGION")
	rec.checkErr("ledger.evaluate.parallel-review", err)
	rec.expect("ledger.region.parallel-routed-review", regionDecision.State == warranty.DecisionStateReview && len(regionDecision.Reasons) > 0,
		fmt.Sprintf("state=%s reasons=%v", regionDecision.State, regionDecision.Reasons))

	bundle.decisions = svc.DecisionLedger()
	rec.expect("ledger.ledger-count", len(bundle.decisions) == 7, fmt.Sprintf("decisionCount=%d", len(bundle.decisions)))
	return bundle
}

func writeLedgerReports(outDir string, bundle ledgerBundle) error {
	ledger := map[string]any{
		"generatedAt":  time.Now().UTC().Format(time.RFC3339),
		"businessBase": base.Format(time.RFC3339),
		"note":         "覆盖区间 = 凭证购买时间起，终点取凭证到期日与全部延保到期日的最晚值；不按合同条数相加。",
		"decisions":    bundle.decisions,
	}
	if err := writeJSON(filepath.Join(outDir, "warranty_ledger.json"), ledger); err != nil {
		return err
	}

	csvFile, err := os.Create(filepath.Join(outDir, "warranty_ledger.csv"))
	if err != nil {
		return err
	}
	defer csvFile.Close()
	writer := csv.NewWriter(csvFile)
	if err := writer.Write([]string{"fault_ticket", "decision_id", "serial", "holder", "state", "evidence_version", "covered_from", "covered_until", "reasons"}); err != nil {
		return err
	}
	for _, decision := range bundle.decisions {
		if err := writer.Write([]string{
			decision.FaultTicket, decision.DecisionID, decision.Serial, decision.Holder, decision.State,
			fmt.Sprintf("%d", decision.EvidenceVersion),
			decision.CoveredFrom.Format(time.RFC3339), decision.CoveredUntil.Format(time.RFC3339),
			joinReasons(decision.Reasons),
		}); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func writeTransferReport(outDir string, tr transferRecord) error {
	if err := writeJSON(filepath.Join(outDir, "transfer_before_after.json"), tr); err != nil {
		return err
	}
	bt := "`"
	md := fmt.Sprintf(`# 过户前后对照记录（%s）

业务基准时间：%s（UTC）

## 档案对照

| 字段 | 过户前（持有人 alice） | 过户后（持有人 bob） |
| --- | --- | --- |
| 序列号 | %s | %s |
| 当前持有人 | %s | %s |
| 档案状态 | %s | %s |
| 证据版本 | %d | %d |
| 过户时间 | - | %s |
| 凭证数 | %d | %d |
| 延保数 | %d | %d |
| 维修记录数 | %d | %d |

## 判定对照

- 过户前工单 %s%s%s：判定号 %s%s%s，状态 %s%s%s，证据版本 %d，覆盖区间 [%s, %s]。
- 过户后台账中该工单：状态 %s%s%s（判定号保持 %s%s%s，快照不篡改）。
- 原持有人 alice 过户后新工单 %s%s%s：状态 %s%s%s，原因：%s
- 新持有人 bob 新工单 %s%s%s：状态 %s%s%s，覆盖区间仍为合成结果 [%s, %s]。
- 维修历史共 %d 条，过户前记录归属 alice，过户后新增 %sRP-CASE-02-3%s 归属 bob，历史不随过户消失。

## 结论

过户立即让原持有人的既有覆盖结论转为 %sinvalidated%s，原持有人再次提工单得到 %scovered_out%s 并附带原因；
新持有人在同一台设备、同一组合成区间上可正常判定；维修链路连续可查。
`,
		tr.Serial, base.Format(time.RFC3339),
		tr.Serial, tr.Serial,
		tr.BeforeProfile.Holder, tr.AfterProfile.Holder,
		tr.BeforeProfile.State, tr.AfterProfile.State,
		tr.BeforeProfile.EvidenceVersion, tr.AfterProfile.EvidenceVersion,
		tr.AfterProfile.TransferredAt.Format(time.RFC3339),
		len(tr.BeforeProfile.Proofs), len(tr.AfterProfile.Proofs),
		len(tr.BeforeProfile.Extensions), len(tr.AfterProfile.Extensions),
		len(tr.BeforeProfile.Repairs), len(tr.AfterProfile.Repairs),
		bt, tr.BeforeDecision.FaultTicket, bt,
		bt, tr.BeforeDecision.DecisionID, bt,
		bt, tr.BeforeDecision.State, bt, tr.BeforeDecision.EvidenceVersion,
		tr.BeforeDecision.CoveredFrom.Format(time.RFC3339), tr.BeforeDecision.CoveredUntil.Format(time.RFC3339),
		bt, tr.StoredAfter.State, bt,
		bt, tr.StoredAfter.DecisionID, bt,
		bt, tr.OldHolderNew.FaultTicket, bt,
		bt, tr.OldHolderNew.State, bt, joinReasons(tr.OldHolderNew.Reasons),
		bt, tr.NewHolder.FaultTicket, bt,
		bt, tr.NewHolder.State, bt,
		tr.NewHolder.CoveredFrom.Format(time.RFC3339), tr.NewHolder.CoveredUntil.Format(time.RFC3339),
		len(tr.Repairs),
		bt, bt,
		bt, bt,
		bt, bt,
	)
	return os.WriteFile(filepath.Join(outDir, "transfer_before_after.md"), []byte(md), 0o644)
}

// ---------- Scenario 5: concurrency ----------

type concurrencyReport struct {
	Workers            int      `json:"same_ticket_workers"`
	SameTicketID       string   `json:"same_ticket_decision_id"`
	DistinctIDs        int      `json:"distinct_ids"`
	Rounds             int      `json:"conflict_stress_rounds"`
	EvaluatorsPerRound int      `json:"evaluators_per_round"`
	ConflictOutcomes   int      `json:"err_transfer_conflict_observed"`
	UnexpectedErrors   []string `json:"unexpected_errors"`
	AllSameID          bool     `json:"all_workers_same_id"`
	ChecksPassed       bool     `json:"checks_passed"`
}

func runConcurrencyScenario(rec *recorder) concurrencyReport {
	s := warranty.NewSupportWarrantyCoverage(warranty.WarrantyConfig{
		DefaultWarrantyDays: 365, MaxProofsPerSerial: 2, MaxExtensionsPerSerial: 2,
	})
	const quiet = "SN-CONC-REPRO"
	_, err := s.Register(quiet, "alice", base.AddDate(0, 0, -30))
	rec.checkErr("conc.register", err)
	_, err = s.AttachProof(warranty.PurchaseProof{
		ProofID: "PR-CONC", Serial: quiet, Holder: "alice", Region: "CN",
		PurchasedAt: base.AddDate(0, 0, -20), ValidUntil: base.AddDate(0, 0, 100), Scope: scopeCNBattery(),
	})
	rec.checkErr("conc.proof", err)
	s.SetNow(base.AddDate(0, 0, 10))

	const workers = 32
	start := make(chan struct{})
	ids := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			decision, evalErr := s.Evaluate(quiet, "alice", "FT-CONC-SAME")
			ids[i] = decision.DecisionID
			errs[i] = evalErr
		}(i)
	}
	close(start)
	wg.Wait()

	allNil := true
	for _, evalErr := range errs {
		if evalErr != nil {
			allNil = false
		}
	}
	allSame := ids[0] != ""
	distinct := map[string]struct{}{}
	for _, id := range ids {
		distinct[id] = struct{}{}
	}
	for _, id := range ids[1:] {
		if id != ids[0] {
			allSame = false
		}
	}
	rec.expect("concurrency.same-ticket-single-id", allNil && allSame,
		fmt.Sprintf("allNil=%v allSame=%v id=%s distinct=%d", allNil, allSame, ids[0], len(distinct)))

	const rounds = 48
	conflicts := 0
	var unexpected []string
	var mu sync.Mutex
	for round := 0; round < rounds; round++ {
		serial := fmt.Sprintf("SN-CONF-%03d", round)
		if _, regErr := s.Register(serial, "alice", base.AddDate(0, 0, -30)); regErr != nil {
			unexpected = append(unexpected, regErr.Error())
			continue
		}
		if _, proofErr := s.AttachProof(warranty.PurchaseProof{
			ProofID: fmt.Sprintf("PR-CONF-%03d", round), Serial: serial, Holder: "alice", Region: "CN",
			PurchasedAt: base.AddDate(0, 0, -20), ValidUntil: base.AddDate(0, 0, 100), Scope: scopeCNBattery(),
		}); proofErr != nil {
			unexpected = append(unexpected, proofErr.Error())
			continue
		}
		var roundWG sync.WaitGroup
		roundWG.Add(1 + 16)
		go func() {
			defer roundWG.Done()
			if _, transferErr := s.TransferOwnership(serial, fmt.Sprintf("buyer-%03d", round)); transferErr != nil {
				mu.Lock()
				unexpected = append(unexpected, fmt.Sprintf("transfer %s: %v", serial, transferErr))
				mu.Unlock()
			}
		}()
		for worker := 0; worker < 16; worker++ {
			go func(worker int) {
				defer roundWG.Done()
				_, evalErr := s.Evaluate(serial, "alice", fmt.Sprintf("FT-CONF-%03d-%02d", round, worker))
				if evalErr == nil {
					return
				}
				if errors.Is(evalErr, warranty.ErrTransferConflict) {
					mu.Lock()
					conflicts++
					mu.Unlock()
					return
				}
				mu.Lock()
				unexpected = append(unexpected, fmt.Sprintf("eval %s w%d: %v", serial, worker, evalErr))
				mu.Unlock()
			}(worker)
		}
		roundWG.Wait()
	}
	rec.expect("concurrency.transfer-conflict-classification", len(unexpected) == 0,
		fmt.Sprintf("conflictsObserved=%d unexpected=%d", conflicts, len(unexpected)))
	rec.expect("concurrency.conflict-branch-exercised", conflicts > 0,
		fmt.Sprintf("ErrTransferConflict outcomes observed=%d (deterministic gate test pins this too)", conflicts))

	return concurrencyReport{
		Workers: workers, SameTicketID: ids[0], DistinctIDs: len(distinct),
		Rounds: rounds, EvaluatorsPerRound: 16, ConflictOutcomes: conflicts,
		UnexpectedErrors: unexpected, AllSameID: allNil && allSame, ChecksPassed: allNil && allSame && len(unexpected) == 0,
	}
}

func writeConcurrencyReport(path string, report concurrencyReport) error {
	return writeJSON(path, map[string]any{
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"note":        "同一故障单 32 并发只产生一个判定号；48 轮过户/判定竞争中，重叠判定按硬约束返回 ErrTransferConflict，其余判定正常落账。",
		"result":      report,
	})
}

// ---------- Scenario 6: snapshot / restore / corruption ----------

type recoveryRecord struct {
	SnapshotBytes     int                       `json:"snapshot_bytes"`
	OriginalDecision  warranty.CoverageDecision `json:"original_decision"`
	RestoredDecision  warranty.CoverageDecision `json:"restored_decision"`
	RepairsAfter      int                       `json:"repairs_after_restore"`
	CorruptAttempts   []corruptAttempt          `json:"corrupt_attempts"`
	ReplayIDMatches   bool                      `json:"replay_id_matches"`
	AllAtomicRejected bool                      `json:"all_corrupt_rejected_atomically"`
}

type corruptAttempt struct {
	Label         string `json:"label"`
	PayloadHead   string `json:"payload_head"`
	Error         string `json:"error"`
	IsBadSnapshot bool   `json:"is_err_bad_snapshot"`
	StateKept     bool   `json:"state_unchanged"`
}

func runRecoveryScenario(rec *recorder, outDir string) recoveryRecord {
	s := warranty.NewSupportWarrantyCoverage(warranty.WarrantyConfig{
		DefaultWarrantyDays: 365, MaxProofsPerSerial: 3, MaxExtensionsPerSerial: 2,
	})
	const serial = "SN-RECOVER-01"
	_, err := s.Register(serial, "alice", base.AddDate(0, 0, -30))
	rec.checkErr("recovery.register", err)
	_, err = s.AttachProof(warranty.PurchaseProof{
		ProofID: "PR-RECOVER", Serial: serial, Holder: "alice", Region: "CN",
		PurchasedAt: base.AddDate(0, 0, -20), ValidUntil: base.AddDate(0, 0, 100), Scope: scopeCNBattery(),
	})
	rec.checkErr("recovery.proof", err)
	_, err = s.AddExtension(warranty.ExtensionContract{
		ContractID: "EX-RECOVER", Serial: serial, Holder: "alice",
		StartsAt: base.AddDate(0, 0, -10), EndsAt: base.AddDate(0, 0, 220), Scope: scopeCNBattery(),
	})
	rec.checkErr("recovery.ext", err)
	_, err = s.RecordRepair(serial, "RP-RECOVER-1", "重启恢复演练维修")
	rec.checkErr("recovery.repair", err)
	s.SetNow(base.AddDate(0, 0, 10))
	original, err := s.Evaluate(serial, "alice", "FT-RECOVER-01")
	rec.checkErr("recovery.decision", err)

	data, err := s.Snapshot()
	rec.checkErr("recovery.snapshot", err)
	if writeErr := os.WriteFile(filepath.Join(outDir, "warranty_snapshot.json"), data, 0o644); writeErr != nil {
		rec.expect("recovery.snapshot-file", false, writeErr.Error())
	} else {
		rec.expect("recovery.snapshot-file", true, fmt.Sprintf("%d bytes", len(data)))
	}

	restored := warranty.NewSupportWarrantyCoverage(warranty.WarrantyConfig{
		DefaultWarrantyDays: 365, MaxProofsPerSerial: 3, MaxExtensionsPerSerial: 2,
	})
	rec.expect("recovery.restore-valid", restored.Restore(data) == nil, "snapshot accepted")
	restoredDecision, ok := restored.Decision("FT-RECOVER-01")
	rec.expect("recovery.decision-preserved", ok && restoredDecision.DecisionID == original.DecisionID &&
		restoredDecision.EvidenceVersion == original.EvidenceVersion && restoredDecision.State == original.State,
		fmt.Sprintf("ok=%v idMatch=%v version=%d/%d", ok, restoredDecision.DecisionID == original.DecisionID,
			restoredDecision.EvidenceVersion, original.EvidenceVersion))
	repairs := restored.Repairs(serial)
	rec.expect("recovery.repairs-preserved", len(repairs) == 1 && repairs[0].RepairID == "RP-RECOVER-1",
		fmt.Sprintf("repairs=%+v", repairs))
	replay, err := restored.Evaluate(serial, "alice", "FT-RECOVER-01")
	rec.checkErr("recovery.replay-after-restore", err)
	rec.expect("recovery.replay-same-id", replay.DecisionID == original.DecisionID,
		fmt.Sprintf("replay=%s original=%s", replay.DecisionID, original.DecisionID))

	corrupts := []struct {
		label   string
		payload []byte
	}{
		{"empty", []byte("")},
		{"truncated-json", []byte(`{"profiles":[`)},
		{"plain-text", []byte("not-a-snapshot")},
		{"wrong-format", []byte(`{"format":"other","version":1}`)},
		{"future-version", []byte(`{"format":"gsb/batch55-go-app-support-05/warranty-coverage","version":99}`)},
		{"empty-serial", []byte(`{"format":"gsb/batch55-go-app-support-05/warranty-coverage","version":1,"profiles":[{"Serial":""}]}`)},
		{"empty-ticket", []byte(`{"format":"gsb/batch55-go-app-support-05/warranty-coverage","version":1,"decisions":[{"FaultTicket":""}]}`)},
	}
	attempts := make([]corruptAttempt, 0, len(corrupts))
	allRejected := true
	for _, corrupt := range corrupts {
		restoreErr := restored.Restore(corrupt.payload)
		isBad := errors.Is(restoreErr, warranty.ErrBadSnapshot)
		stateKept := false
		if stored, found := restored.Decision("FT-RECOVER-01"); found {
			stateKept = stored.DecisionID == original.DecisionID
		}
		if len(restored.Repairs(serial)) != 1 {
			stateKept = false
		}
		if !isBad || !stateKept {
			allRejected = false
		}
		head := string(corrupt.payload)
		if len(head) > 60 {
			head = head[:60] + "..."
		}
		errText := "<nil>"
		if restoreErr != nil {
			errText = restoreErr.Error()
		}
		attempts = append(attempts, corruptAttempt{
			Label: corrupt.label, PayloadHead: head, Error: errText,
			IsBadSnapshot: isBad, StateKept: stateKept,
		})
	}
	rec.expect("recovery.corrupt-all-atomic", allRejected,
		fmt.Sprintf("%d corrupt payloads rejected with ErrBadSnapshot and state kept", len(corrupts)))

	return recoveryRecord{
		SnapshotBytes: len(data), OriginalDecision: original, RestoredDecision: restoredDecision,
		RepairsAfter: len(repairs), CorruptAttempts: attempts,
		ReplayIDMatches: replay.DecisionID == original.DecisionID, AllAtomicRejected: allRejected,
	}
}

func writeRecoveryReport(outDir string, rec recoveryRecord) error {
	if err := writeJSON(filepath.Join(outDir, "snapshot_recovery_record.json"), rec); err != nil {
		return err
	}
	bt := "`"
	md := fmt.Sprintf(`# 快照与重启恢复记录

- 快照字节数：%d
- 原始判定：工单 %s%s%s，判定号 %s%s%s，状态 %s%s%s，证据版本 %d
- 恢复后判定：判定号 %s%s%s，状态 %s%s%s，证据版本 %d；重复判定返回同一判定号：%v
- 恢复后维修记录数：%d

## 损坏载荷（全部必须返回 ErrBadSnapshot 且现有内容不变）

| 载荷 | 结果错误 | ErrBadSnapshot | 原状态保留 |
| --- | --- | --- | --- |
`,
		rec.SnapshotBytes,
		bt, rec.OriginalDecision.FaultTicket, bt,
		bt, rec.OriginalDecision.DecisionID, bt,
		bt, rec.OriginalDecision.State, bt, rec.OriginalDecision.EvidenceVersion,
		bt, rec.RestoredDecision.DecisionID, bt,
		bt, rec.RestoredDecision.State, bt, rec.RestoredDecision.EvidenceVersion, rec.ReplayIDMatches,
		rec.RepairsAfter,
	)
	for _, attempt := range rec.CorruptAttempts {
		md += fmt.Sprintf("| %s（%s%s%s） | %s | %v | %v |\n",
			attempt.Label, bt, sanitizeCell(attempt.PayloadHead), bt,
			sanitizeCell(attempt.Error), attempt.IsBadSnapshot, attempt.StateKept)
	}
	md += fmt.Sprintf("\n全成或全不成：%v。快照文件另存为 %swarranty_snapshot.json%s。\n",
		rec.AllAtomicRejected, bt, bt)
	return os.WriteFile(filepath.Join(outDir, "snapshot_recovery_record.md"), []byte(md), 0o644)
}

func writeSummary(outDir string, rec *recorder, ledger ledgerBundle, conc concurrencyReport, recovery recoveryRecord) {
	failedNames := []string{}
	for _, item := range rec.checks {
		if !item.OK {
			failedNames = append(failedNames, item.Name)
		}
	}
	summary := map[string]any{
		"generatedAt":      time.Now().UTC().Format(time.RFC3339),
		"totalChecks":      len(rec.checks),
		"failedChecks":     rec.failed,
		"failedNames":      failedNames,
		"ledgerDecisions":  len(ledger.decisions),
		"concurrency":      conc,
		"recoveryAtomic":   recovery.AllAtomicRejected,
		"recoveryReplayOK": recovery.ReplayIDMatches,
		"checks":           rec.checks,
	}
	_ = writeJSON(filepath.Join(outDir, "REPRO_SUMMARY.json"), summary)

	bt := "`"
	md := fmt.Sprintf(`# 保修覆盖模块本地复跑报告

生成时间：%s（UTC）

## 复跑方式

    bash scripts/run_repro.sh
    # 或单独运行
    GOCACHE=/tmp/gocache-warranty-repro go run ./scripts/warranty_repro
    go test ./... -count=1
    go test ./... -race -count=1

## 结论摘要

- 检查项：%d 条，失败：%d 条。
- 覆盖判定台账：%d 条判定（含 covered_in / covered_out / review_required / invalidated 全状态），见 %swarranty_ledger.csv%s。
- 区间合成：两份延保与凭证合成终点取最晚合同日（base+260d），不是区间相加；见 %swarranty_ledger.json%s 中 FT-CASE-01-COVERED。
- 过户对照：原持有人判定转为 invalidated，原持有人新工单 covered_out，新持有人 covered_in，3 条维修历史连续；见 %stransfer_before_after.md%s。
- 并发：同一故障单 32 并发仅一个判定号 %s；48 轮竞争观察到 %d 次 ErrTransferConflict 分类结果，无意外错误；见 %sconcurrency_repro.json%s。
- 恢复：快照往返后判定号/证据版本/维修一致；%d 个损坏载荷全部 ErrBadSnapshot 且状态不变；见 %ssnapshot_recovery_record.md%s。

## 检查明细

| 检查 | 结果 | 说明 |
| --- | --- | --- |
`, time.Now().UTC().Format(time.RFC3339), len(rec.checks), rec.failed, len(ledger.decisions),
		bt, bt, bt, bt, bt, bt, conc.SameTicketID, conc.ConflictOutcomes, bt, bt, len(recovery.CorruptAttempts), bt, bt)
	for _, item := range rec.checks {
		result := "PASS"
		if !item.OK {
			result = "FAIL"
		}
		detail := item.Detail
		if len(detail) > 160 {
			detail = detail[:160] + "..."
		}
		md += fmt.Sprintf("| %s | %s | %s |\n", item.Name, result, sanitizeCell(detail))
	}
	_ = os.WriteFile(filepath.Join(outDir, "REPRO_REPORT.md"), []byte(md), 0o644)
}
