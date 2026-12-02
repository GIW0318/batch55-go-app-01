// Command finance-demo 生成 batch55-go-app-finance-02 的交付样例：
//  1. 端到端账期账单链路（创建→计算→复核→激活→发送冻结→贷项→调整版本→快照恢复）；
//  2. 并发激活记录（多版本同账期竞争、同一版本并发激活、发送×激活竞态）；
//  3. 账期明细导出样例（JSON + CSV）。
//
// 运行：GOCACHE=/tmp/gocache-fin go run ./cmd/finance-demo -out artifacts
package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	fin "gsb/batch55-go-app-finance-02"
)

type recorder struct {
	problems []string
}

func (r *recorder) check(ok bool, format string, args ...any) {
	if !ok {
		r.problems = append(r.problems, fmt.Sprintf(format, args...))
	}
}

func billLines() []fin.BillLine {
	return []fin.BillLine{
		{LineID: "line-1", Description: "subscription", Amount: 1000},
		{LineID: "line-2", Description: "usage", Amount: 250},
	}
}

func writeJSON(path string, value any) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func main() {
	outDir := flag.String("out", "artifacts", "directory for generated deliverable artifacts")
	flag.Parse()

	if err := run(*outDir); err != nil {
		fmt.Fprintln(os.Stderr, "finance-demo failed:", err)
		os.Exit(1)
	}
	fmt.Printf("finance-demo OK; artifacts written to %s\n", *outDir)
}

func run(outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	rec := &recorder{}

	sample := buildPeriodSample(rec)
	concurrency := buildConcurrencyRecord(rec)

	if len(rec.problems) > 0 {
		return fmt.Errorf("invariant checks failed:\n  - %s", strings.Join(rec.problems, "\n  - "))
	}

	if err := writeJSON(filepath.Join(outDir, "period_detail_export_sample.json"), sample); err != nil {
		return err
	}
	if err := writePeriodCSV(filepath.Join(outDir, "period_detail_export_sample.csv"), sample); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(outDir, "concurrent_activation_record.json"), concurrency); err != nil {
		return err
	}
	if err := writeConcurrencyMarkdown(filepath.Join(outDir, "concurrent_activation_record.md"), concurrency); err != nil {
		return err
	}

	fmt.Printf("period sample: period=%s sent=%s net=%d current=%s\n",
		sample.Period, sample.Downstream.VersionID, sample.Downstream.NetTotal, sample.currentVersionID())
	fmt.Printf("concurrency: activation rounds=%d calls=%d allSingleCurrent=%v; send×activate rounds=%d sendFirst=%d conflict=%d violations=%d\n",
		concurrency.ActivationStress.Rounds, concurrency.ActivationStress.TotalCalls,
		concurrency.ActivationStress.AllRoundsSingleCurrent,
		concurrency.SendActivateRace.Rounds, concurrency.SendActivateRace.MarkFirstCount,
		concurrency.SendActivateRace.ActivateFirstConflictCount, concurrency.SendActivateRace.InvariantViolations)
	return nil
}

// ---------- 账期明细导出样例 ----------

type DownstreamExport struct {
	VersionID   string                 `json:"version_id"`
	Status      string                 `json:"status"`
	Period      string                 `json:"period"`
	Lines       []fin.BillLine         `json:"lines"`
	GrossTotal  int64                  `json:"gross_total"`
	Credits     []fin.CreditAdjustment `json:"credits"`
	CreditTotal int64                  `json:"credit_total_magnitude"`
	NetTotal    int64                  `json:"net_total"`
}

type VersionDetail struct {
	ID                   string                 `json:"id"`
	BatchID              string                 `json:"batch_id"`
	Period               string                 `json:"period"`
	Number               int                    `json:"number"`
	Status               string                 `json:"status"`
	BasedOn              string                 `json:"based_on,omitempty"`
	Lines                []fin.BillLine         `json:"lines"`
	GrossTotal           int64                  `json:"gross_total"`
	Credits              []fin.CreditAdjustment `json:"credits"`
	CreditTotalMagnitude int64                  `json:"credit_total_magnitude"`
	Trace                []string               `json:"trace"`
	DownstreamExportable bool                   `json:"downstream_exportable"`
}

type ExportMatrixRow struct {
	Case      string `json:"case"`
	VersionID string `json:"version_id"`
	WantError string `json:"want_error"`
	GotError  string `json:"got_error"`
	Matched   bool   `json:"matched"`
}

type PeriodSample struct {
	Title              string             `json:"title"`
	Module             string             `json:"module"`
	GeneratedAt        string             `json:"generated_at"`
	Period             string             `json:"period"`
	Batches            []fin.BillingBatch `json:"batches"`
	Downstream         DownstreamExport   `json:"downstream_export_sent_bill"`
	Versions           []VersionDetail    `json:"versions"`
	ExportMatrix       []ExportMatrixRow  `json:"export_error_matrix"`
	EventLog           []string           `json:"event_log"`
	InvariantsVerified []string           `json:"invariants_verified"`
	currentID          string             `json:"-"`
}

func (s *PeriodSample) currentVersionID() string { return s.currentID }

func sumLines(lines []fin.BillLine) int64 {
	var total int64
	for _, line := range lines {
		total += line.Amount
	}
	return total
}

func creditMagnitude(amount int64) int64 {
	if amount < 0 {
		return -amount
	}
	return amount
}

func buildPeriodSample(rec *recorder) *PeriodSample {
	const period = "2026-01"
	const batchID = "B-2026-01"
	f := fin.NewFinanceBillingRun()
	sample := &PeriodSample{
		Title:       "账期明细导出样例（batch55-go-app-finance-02）",
		Module:      "gsb/batch55-go-app-finance-02",
		GeneratedAt: time.Now().Format(time.RFC3339),
		Period:      period,
		EventLog:    []string{},
		InvariantsVerified: []string{
			"同一账期至多一个 current 未发送版本；sent_readonly 不占当前名额",
			"已发送行快照在重跑/新版本/贷项/快照恢复后保持不变",
			"贷项只追加在已发送版本上且不改写原始行；累计超限整笔拒绝",
			"草稿/作废/不存在版本导出分别返回 ErrVersionNotDraft/ErrVersionVoided/ErrVersionNotFound",
		},
	}
	logf := func(format string, args ...any) {
		sample.EventLog = append(sample.EventLog, fmt.Sprintf(format, args...))
	}

	batch, err := f.CreateBatch(batchID, period)
	rec.check(err == nil, "CreateBatch: %v", err)
	logf("CreateBatch(%s, %s) -> status=%s", batchID, period, batch.Status)

	// 非法行被拒绝。
	if _, err := f.Calculate(batchID, []fin.BillLine{{LineID: "bad", Amount: -1}}); !errors.Is(err, fin.ErrInvalidLine) {
		rec.check(false, "negative line should return ErrInvalidLine, got %v", err)
	}
	if _, err := f.Calculate(batchID, nil); !errors.Is(err, fin.ErrInvalidLine) {
		rec.check(false, "empty lines should return ErrInvalidLine, got %v", err)
	}
	logf("非法行（空行/负金额）均返回 ErrInvalidLine，未产生版本")

	v1, err := f.Calculate(batchID, billLines())
	rec.check(err == nil, "Calculate v1: %v", err)
	logf("Calculate -> draft %s number=%d lines=%d gross=%d", v1.ID, v1.Number, len(v1.Lines), sumLines(v1.Lines))

	if _, err := f.ActivateVersion(batchID, v1.ID); !errors.Is(err, fin.ErrReviewRequired) {
		rec.check(false, "activate draft before review should ErrReviewRequired, got %v", err)
	}
	logf("未复核直接 Activate(%s) -> ErrReviewRequired", v1.ID)

	rec.check(f.SubmitReview(batchID) == nil, "SubmitReview v1")
	result1, err := f.ActivateVersion(batchID, v1.ID)
	rec.check(err == nil && result1.CurrentVersionID == v1.ID, "Activate v1: %+v err=%v", result1, err)
	logf("SubmitReview + Activate -> %s 成为当前版本", v1.ID)

	sent1, err := f.MarkSent(batchID, v1.ID)
	rec.check(err == nil && sent1.Status == fin.VersionSent, "MarkSent v1: %+v err=%v", sent1, err)
	current, ok, err := f.CurrentVersion(period)
	rec.check(err == nil && !ok, "CurrentVersion after send should be empty, got %+v ok=%v err=%v", current, ok, err)
	logf("MarkSent(%s) -> sent_readonly，行快照冻结 gross=%d，当前槽位清空", v1.ID, sumLines(sent1.Lines))

	credit1 := fin.CreditAdjustment{ID: "C-202601-01", Amount: -50, Reason: "月末服务折让"}
	sentWithCredit, err := f.AppendCredit(v1.ID, credit1)
	rec.check(err == nil && len(sentWithCredit.Credits) == 1, "AppendCredit c1: %v", err)
	logf("AppendCredit(%s, %d, %q) -> 贷项账追加，原始行仍为 %d", credit1.ID, credit1.Amount, credit1.Reason, sumLines(sent1.Lines))

	_, capErr := f.AppendCredit(v1.ID, fin.CreditAdjustment{ID: "C-202601-02", Amount: -2000, Reason: "超额贷项尝试"})
	rec.check(errors.Is(capErr, fin.ErrCreditExceedsLimit), "over-cap credit should ErrCreditExceedsLimit, got %v", capErr)
	creditsAfterReject, _ := f.GetCredits(v1.ID)
	rec.check(len(creditsAfterReject) == 1, "rejected credit must not be appended, got %d", len(creditsAfterReject))
	logf("追加 -2000 贷项超过可调金额 1250 -> %v；整笔拒绝，贷项仍为 1 条", capErr)

	dupSent, dupErr := f.MarkSent(batchID, v1.ID)
	rec.check(dupErr == nil && reflectDeepEqualLines(dupSent.Lines, billLines()), "duplicate MarkSent idempotent: %v", dupErr)
	logf("重复 MarkSent(%s) -> 幂等返回第一次发送结果（行快照不变）", v1.ID)

	// 确需重开部分行：新建调整版本，原已发送版本留痕且不改写。
	adjusted := []fin.BillLine{
		{LineID: "line-1", Description: "subscription", Amount: 1000},
		{LineID: "line-2", Description: "usage corrected", Amount: 300},
		{LineID: "line-3", Description: "late fee", Amount: 50},
	}
	v2, err := f.Calculate(batchID, adjusted)
	rec.check(err == nil, "adjustment Calculate: %v", err)
	traceV1, _ := f.GetTrace(v1.ID)
	rec.check(containsAny(traceV1, v2.ID), "sent v1 trace should mention adjustment %s: %v", v2.ID, traceV1)
	logf("新建调整版本 %s（更正 usage 250->300，新增 late fee 50，gross=%d）；原版本 %s 留痕 %d 条",
		v2.ID, sumLines(adjusted), v1.ID, len(traceV1))

	rec.check(f.SubmitReview(batchID) == nil, "SubmitReview v2")
	result2, err := f.ActivateVersion(batchID, v2.ID)
	rec.check(err == nil && result2.CurrentVersionID == v2.ID && result2.VoidedVersionID == "",
		"activate adjustment v2: %+v err=%v", result2, err)
	logf("Activate 调整版本 %s -> 当前；已发送旧版 %s 保持只读（VoidedVersionID 为空）", v2.ID, v1.ID)

	// 快照 -> 制造新状态 -> 恢复，验证回到快照时刻。
	snapshot, err := f.Snapshot()
	rec.check(err == nil, "Snapshot: %v", err)
	if _, err := f.MarkSent(batchID, v2.ID); err != nil {
		rec.check(false, "mutate after snapshot MarkSent v2: %v", err)
	}
	if _, err := f.AppendCredit(v1.ID, fin.CreditAdjustment{ID: "C-AFTER-SNAP", Amount: -5, Reason: "快照后追加"}); err != nil {
		rec.check(false, "mutate after snapshot credit: %v", err)
	}
	rec.check(f.Restore(snapshot) == nil, "Restore snapshot")
	logf("Snapshot 后制造 v2 发送/新贷项，Restore 后回到快照时刻：v2=current，v1 贷项仅 %s", credit1.ID)

	// 组装样例。
	sample.Batches = []fin.BillingBatch{mustGetBatch(rec, f, batchID)}
	sample.currentID = v2.ID

	exportedV1, err := f.ExportBill(v1.ID)
	rec.check(err == nil && reflectDeepEqualLines(exportedV1, billLines()), "ExportBill(v1) after restore: %+v %v", exportedV1, err)
	creditsV1, err := f.GetCredits(v1.ID)
	rec.check(err == nil && len(creditsV1) == 1 && creditsV1[0] == credit1, "v1 credits after restore: %+v %v", creditsV1, err)
	creditTotal := int64(0)
	for _, c := range creditsV1 {
		creditTotal += creditMagnitude(c.Amount)
	}
	sample.Downstream = DownstreamExport{
		VersionID:   v1.ID,
		Status:      fin.VersionSent,
		Period:      period,
		Lines:       exportedV1,
		GrossTotal:  sumLines(exportedV1),
		Credits:     creditsV1,
		CreditTotal: creditTotal,
		NetTotal:    sumLines(exportedV1) - creditTotal,
	}

	for _, v := range f.ListPeriodVersions(period) {
		credits, _ := f.GetCredits(v.ID)
		trace, _ := f.GetTrace(v.ID)
		ct := int64(0)
		for _, c := range credits {
			ct += creditMagnitude(c.Amount)
		}
		sample.Versions = append(sample.Versions, VersionDetail{
			ID:                   v.ID,
			BatchID:              v.BatchID,
			Period:               v.Period,
			Number:               v.Number,
			Status:               v.Status,
			Lines:                v.Lines,
			GrossTotal:           sumLines(v.Lines),
			Credits:              credits,
			CreditTotalMagnitude: ct,
			Trace:                trace,
			DownstreamExportable: v.Status == fin.VersionCurrent || v.Status == fin.VersionSent,
		})
	}
	sample.ExportMatrix = buildExportMatrix(rec)
	return sample
}

func mustGetBatch(rec *recorder, f *fin.FinanceBillingRun, id string) fin.BillingBatch {
	b, err := f.GetBatch(id)
	rec.check(err == nil, "GetBatch %s: %v", id, err)
	return b
}

func buildExportMatrix(rec *recorder) []ExportMatrixRow {
	m := fin.NewFinanceBillingRun()
	const batchID, period = "B-MATRIX", "2026-99"
	if _, err := m.CreateBatch(batchID, period); err != nil {
		rec.check(false, "matrix CreateBatch: %v", err)
	}
	draft, err := m.Calculate(batchID, billLines())
	rec.check(err == nil, "matrix Calculate: %v", err)

	reviewed, err := m.Calculate(batchID, billLines())
	rec.check(err == nil, "matrix Calculate #2: %v", err)
	rec.check(m.SubmitReview(batchID) == nil, "matrix SubmitReview")
	if _, err := m.ActivateVersion(batchID, reviewed.ID); err != nil {
		rec.check(false, "matrix activate reviewed: %v", err)
	}
	if _, err := m.MarkSent(batchID, reviewed.ID); err != nil {
		rec.check(false, "matrix mark sent: %v", err)
	}
	v2, err := m.Rerun(batchID)
	rec.check(err == nil, "matrix rerun v2: %v", err)
	rec.check(m.SubmitReview(batchID) == nil, "matrix review v2")
	if _, err := m.ActivateVersion(batchID, v2.ID); err != nil {
		rec.check(false, "matrix activate v2: %v", err)
	}
	v3, err := m.Rerun(batchID)
	rec.check(err == nil, "matrix rerun v3: %v", err)
	rec.check(m.SubmitReview(batchID) == nil, "matrix review v3")
	if _, err := m.ActivateVersion(batchID, v3.ID); err != nil {
		rec.check(false, "matrix activate v3: %v", err)
	}
	voided := v2.ID
	current := v3.ID
	_ = current

	rows := []ExportMatrixRow{
		matrixRow("draft 导出被拒", draft.ID, "ErrVersionNotDraft", func() error {
			_, e := m.ExportBill(draft.ID)
			return e
		}, fin.ErrVersionNotDraft),
		matrixRow("不存在版本导出被拒", "VB-DOES-NOT-EXIST", "ErrVersionNotFound", func() error {
			_, e := m.ExportBill("VB-DOES-NOT-EXIST")
			return e
		}, fin.ErrVersionNotFound),
		matrixRow("作废版本导出被拒", voided, "ErrVersionVoided", func() error {
			_, e := m.ExportBill(voided)
			return e
		}, fin.ErrVersionVoided),
		matrixRow("已发送版本可导出", reviewed.ID, "nil", func() error {
			_, e := m.ExportBill(reviewed.ID)
			return e
		}, nil),
		matrixRow("当前版本可导出", v3.ID, "nil", func() error {
			_, e := m.ExportBill(v3.ID)
			return e
		}, nil),
	}
	for _, row := range rows {
		if !row.Matched {
			rec.check(false, "export matrix %s: want %s got %s", row.Case, row.WantError, row.GotError)
		}
	}
	return rows
}

func matrixRow(caseName, versionID, want string, call func() error, wantErr error) ExportMatrixRow {
	err := call()
	got := "<nil>"
	if err != nil {
		got = err.Error()
	}
	matched := true
	if wantErr == nil {
		matched = err == nil
	} else {
		matched = errors.Is(err, wantErr)
	}
	return ExportMatrixRow{Case: caseName, VersionID: versionID, WantError: want, GotError: got, Matched: matched}
}

func writePeriodCSV(path string, sample *PeriodSample) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{"period", "version_id", "status", "line_id", "description", "amount"}); err != nil {
		return err
	}
	for _, v := range sample.Versions {
		if !v.DownstreamExportable {
			continue
		}
		for _, line := range v.Lines {
			if err := writer.Write([]string{
				v.Period, v.ID, v.Status, line.LineID, line.Description,
				fmt.Sprintf("%d", line.Amount),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- 并发激活记录 ----------

type ActivationOutcome struct {
	Index           int    `json:"index"`
	VersionID       string `json:"version_id"`
	BatchID         string `json:"batch_id"`
	OK              bool   `json:"ok"`
	Error           string `json:"error,omitempty"`
	ResultCurrentID string `json:"result_current_id,omitempty"`
	VoidedVersionID string `json:"voided_version_id,omitempty"`
	CompletionOrder int    `json:"completion_order"`
}

type ActivationRound struct {
	Round              int                 `json:"round"`
	Period             string              `json:"period"`
	VersionCount       int                 `json:"version_count"`
	AllCallsSucceeded  bool                `json:"all_calls_succeeded"`
	CurrentCount       int                 `json:"current_count"`
	VoidedCount        int                 `json:"voided_count"`
	DraftCount         int                 `json:"draft_count"`
	SlotCurrentID      string              `json:"slot_current_id"`
	CurrentMatchesSlot bool                `json:"current_matches_slot"`
	Outcomes           []ActivationOutcome `json:"outcomes"`
	CompletionOrderIDs []string            `json:"completion_order_ids"`
}

type ActivationStressRecord struct {
	Rounds                 int               `json:"rounds"`
	VersionsPerRound       int               `json:"versions_per_round"`
	BatchesPerRound        int               `json:"batches_per_round"`
	TotalCalls             int               `json:"total_calls"`
	SuccessfulCalls        int               `json:"successful_calls"`
	FailedCalls            int               `json:"failed_calls"`
	AllRoundsSingleCurrent bool              `json:"all_rounds_single_current"`
	RoundResults           []ActivationRound `json:"round_results"`
}

type SameTargetRaceRecord struct {
	Goroutines      int    `json:"goroutines"`
	SuccessfulCalls int    `json:"successful_calls"`
	FailedCalls     int    `json:"failed_calls"`
	FinalStatus     string `json:"final_status"`
	CurrentCount    int    `json:"current_count"`
	SlotCurrentID   string `json:"slot_current_id"`
	Passed          bool   `json:"passed"`
}

type SendActivateExample struct {
	Round       int    `json:"round"`
	Class       string `json:"class"`
	MarkSentErr string `json:"mark_sent_error"`
	ActivateErr string `json:"activate_error"`
	V1Status    string `json:"v1_status"`
	V2Status    string `json:"v2_status"`
}

type SendActivateRaceRecord struct {
	Rounds                     int                   `json:"rounds"`
	MarkFirstCount             int                   `json:"mark_sent_first"`
	ActivateFirstConflictCount int                   `json:"activate_first_conflict"`
	OtherCount                 int                   `json:"other"`
	InvariantViolations        int                   `json:"invariant_violations"`
	Examples                   []SendActivateExample `json:"examples"`
}

type RaceLinearization struct {
	Order          string `json:"order"`
	Setup          string `json:"setup"`
	MarkSentErr    string `json:"mark_sent_error"`
	ActivateErr    string `json:"activate_error"`
	V1Status       string `json:"v1_status"`
	V2Status       string `json:"v2_status"`
	CurrentID      string `json:"current_id"`
	SlotCurrentID  string `json:"slot_current_id"`
	InvariantOK    bool   `json:"invariant_ok"`
	Interpretation string `json:"interpretation"`
}

type ConcurrencyRecord struct {
	GeneratedAt        string                 `json:"generated_at"`
	GoVersion          string                 `json:"go_version"`
	Platform           string                 `json:"platform"`
	CriticalSection    string                 `json:"critical_section"`
	ActivationStress   ActivationStressRecord `json:"activation_stress"`
	SameTargetRace     SameTargetRaceRecord   `json:"same_target_race"`
	SendActivateRace   SendActivateRaceRecord `json:"send_activate_race"`
	RaceLinearizations []RaceLinearization    `json:"race_linearizations_deterministic"`
	InvariantChecklist []string               `json:"invariant_checklist"`
}

func runActivationStress(rec *recorder, rounds, perRound int) ActivationStressRecord {
	out := ActivationStressRecord{
		Rounds:           rounds,
		VersionsPerRound: perRound,
		BatchesPerRound:  2,
	}
	perBatch := perRound / 2
	for round := 0; round < rounds; round++ {
		f := fin.NewFinanceBillingRun()
		period := fmt.Sprintf("2026-CR-%02d", round)
		batchIDs := []string{fmt.Sprintf("CR-R%d-A", round), fmt.Sprintf("CR-R%d-B", round)}
		for _, batchID := range batchIDs {
			if _, err := f.CreateBatch(batchID, period); err != nil {
				rec.check(false, "stress create batch: %v", err)
			}
			for i := 0; i < perBatch; i++ {
				v, err := f.Calculate(batchID, billLines())
				if err != nil {
					rec.check(false, "stress calculate: %v", err)
					continue
				}
				if err := f.SubmitReview(batchID); err != nil {
					rec.check(false, "stress review: %v", err)
				}
				_ = v
			}
		}
		versions := f.ListPeriodVersions(period)
		owner := make(map[string]string, len(versions))
		for _, v := range versions {
			owner[v.ID] = v.BatchID
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		outcomes := make([]ActivationOutcome, len(versions))
		var orderMu sync.Mutex
		completionOrder := make([]int, 0, len(versions))
		wg.Add(len(versions))
		for i, v := range versions {
			go func(i int, v fin.BillVersion) {
				defer wg.Done()
				<-start
				result, err := f.ActivateVersion(owner[v.ID], v.ID)
				outcome := ActivationOutcome{Index: i, VersionID: v.ID, BatchID: owner[v.ID]}
				if err != nil {
					outcome.OK = false
					outcome.Error = err.Error()
				} else {
					outcome.OK = true
					outcome.ResultCurrentID = result.CurrentVersionID
					outcome.VoidedVersionID = result.VoidedVersionID
				}
				orderMu.Lock()
				completionOrder = append(completionOrder, i)
				outcome.CompletionOrder = len(completionOrder)
				orderMu.Unlock()
				outcomes[i] = outcome
			}(i, v)
		}
		close(start)
		wg.Wait()

		roundResult := ActivationRound{Round: round, Period: period, VersionCount: len(versions), Outcomes: outcomes}
		allOK := true
		for _, o := range outcomes {
			if !o.OK {
				allOK = false
			}
			out.TotalCalls++
			if o.OK {
				out.SuccessfulCalls++
			} else {
				out.FailedCalls++
			}
		}
		roundResult.AllCallsSucceeded = allOK

		for _, v := range f.ListPeriodVersions(period) {
			switch v.Status {
			case fin.VersionCurrent:
				roundResult.CurrentCount++
			case fin.VersionVoided:
				roundResult.VoidedCount++
			case fin.VersionDraft:
				roundResult.DraftCount++
			}
		}
		current, ok, err := f.CurrentVersion(period)
		if err == nil && ok {
			roundResult.SlotCurrentID = current.ID
		}
		roundResult.CurrentMatchesSlot = roundResult.CurrentCount == 1 && ok && current.ID == roundResult.SlotCurrentID
		for _, idx := range completionOrder {
			roundResult.CompletionOrderIDs = append(roundResult.CompletionOrderIDs, versions[idx].ID)
		}
		if !(roundResult.CurrentCount == 1 && roundResult.CurrentMatchesSlot) {
			rec.check(false, "activation round %d invariant broken: current=%d slot=%q", round, roundResult.CurrentCount, roundResult.SlotCurrentID)
		}
		if !allOK {
			rec.check(false, "activation round %d has failed calls", round)
		}
		out.RoundResults = append(out.RoundResults, roundResult)
	}
	out.AllRoundsSingleCurrent = true
	for _, r := range out.RoundResults {
		if r.CurrentCount != 1 || !r.CurrentMatchesSlot {
			out.AllRoundsSingleCurrent = false
		}
	}
	return out
}

func runSameTargetRace(rec *recorder, goroutines int) SameTargetRaceRecord {
	f := fin.NewFinanceBillingRun()
	const batchID, period = "B-SAME-TARGET", "2026-CR-SAME"
	if _, err := f.CreateBatch(batchID, period); err != nil {
		rec.check(false, "same-target create: %v", err)
	}
	v, err := f.Calculate(batchID, billLines())
	rec.check(err == nil, "same-target calculate: %v", err)
	rec.check(f.SubmitReview(batchID) == nil, "same-target review")

	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, failed := 0, 0
	errs := make([]error, goroutines)
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			_, errs[i] = f.ActivateVersion(batchID, v.ID)
			mu.Lock()
			if errs[i] == nil {
				success++
			} else {
				failed++
			}
			mu.Unlock()
		}(i)
	}
	close(start)
	wg.Wait()

	record := SameTargetRaceRecord{Goroutines: goroutines, SuccessfulCalls: success, FailedCalls: failed}
	status, err := f.VersionStatus(v.ID)
	rec.check(err == nil, "same-target status: %v", err)
	record.FinalStatus = status
	versions := f.ListPeriodVersions(period)
	for _, candidate := range versions {
		if candidate.Status == fin.VersionCurrent {
			record.CurrentCount++
		}
	}
	current, ok, _ := f.CurrentVersion(period)
	if ok {
		record.SlotCurrentID = current.ID
	}
	record.Passed = status == fin.VersionCurrent && record.CurrentCount == 1 && record.SlotCurrentID == v.ID && failed == 0
	rec.check(record.Passed, "same-target race failed: %+v errs=%v", record, errs)
	return record
}

func runSendActivateRace(rec *recorder, rounds int) SendActivateRaceRecord {
	record := SendActivateRaceRecord{Rounds: rounds}
	for round := 0; round < rounds; round++ {
		f := fin.NewFinanceBillingRun()
		batchID := fmt.Sprintf("B-RACE9-%03d", round)
		period := fmt.Sprintf("2026-RACE9-%03d", round)
		if _, err := f.CreateBatch(batchID, period); err != nil {
			rec.check(false, "race9 create: %v", err)
		}
		v1, err := f.Calculate(batchID, billLines())
		rec.check(err == nil, "race9 v1 calc: %v", err)
		rec.check(f.SubmitReview(batchID) == nil, "race9 review v1")
		if _, err := f.ActivateVersion(batchID, v1.ID); err != nil {
			rec.check(false, "race9 activate v1: %v", err)
		}
		v2, err := f.Rerun(batchID)
		rec.check(err == nil, "race9 rerun v2: %v", err)
		rec.check(f.SubmitReview(batchID) == nil, "race9 review v2")

		start := make(chan struct{})
		var wg sync.WaitGroup
		var markErr, actErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, markErr = f.MarkSent(batchID, v1.ID)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, actErr = f.ActivateVersion(batchID, v2.ID)
		}()
		close(start)
		wg.Wait()

		v1Status, _ := f.VersionStatus(v1.ID)
		v2Status, _ := f.VersionStatus(v2.ID)
		current, ok, _ := f.CurrentVersion(period)
		currentCount := 0
		for _, v := range f.ListPeriodVersions(period) {
			if v.Status == fin.VersionCurrent {
				currentCount++
			}
		}
		violation := actErr != nil || v2Status != fin.VersionCurrent || !ok || current.ID != v2.ID || currentCount != 1
		class := "unknown"
		if markErr == nil && v1Status == fin.VersionSent {
			class = "mark_sent_first"
			record.MarkFirstCount++
		} else if errors.Is(markErr, fin.ErrVersionNotCurrent) && v1Status == fin.VersionVoided {
			class = "activate_first_conflict"
			record.ActivateFirstConflictCount++
		} else {
			class = "other"
			record.OtherCount++
			violation = true
		}
		if violation {
			record.InvariantViolations++
			rec.check(false, "race9 round %d violation: markErr=%v actErr=%v v1=%s v2=%s currentCount=%d",
				round, markErr, actErr, v1Status, v2Status, currentCount)
		}
		if len(record.Examples) < 6 {
			record.Examples = append(record.Examples, SendActivateExample{
				Round: round, Class: class,
				MarkSentErr: errString(markErr), ActivateErr: errString(actErr),
				V1Status: v1Status, V2Status: v2Status,
			})
		}
	}
	return record
}

func buildConcurrencyRecord(rec *recorder) *ConcurrencyRecord {
	return &ConcurrencyRecord{
		GeneratedAt: time.Now().Format(time.RFC3339),
		GoVersion:   runtime.Version(),
		Platform:    runtime.GOOS + "/" + runtime.GOARCH,
		CriticalSection: "single sync.Mutex serializes Create/Calculate/SubmitReview/Activate/MarkSent/AppendCredit/Cancel/Snapshot/Restore; " +
			"periodCurrent[period] is the unique current slot; all returned slices are defensive copies",
		ActivationStress:   runActivationStress(rec, 8, 16),
		SameTargetRace:     runSameTargetRace(rec, 32),
		SendActivateRace:   runSendActivateRace(rec, 120),
		RaceLinearizations: buildRaceLinearizations(rec),
		InvariantChecklist: []string{
			"同一账期任意时刻至多一个 status=current 的版本，且与 periodCurrent 槽位一致",
			"并发激活串行化后只有一个版本成为当前；被替换的未发送旧当前转为 voided",
			"已发送版本不占当前名额，重跑/激活/贷项均不改写其行快照、金额与发送时刻",
			"MarkSent 与 Activate 竞态只有两种完整结局：发送先提交( v1=sent, 槽清空后 v2=current )，或激活先提交( v1=voided, MarkSent 返回 ErrVersionNotCurrent )",
			"Snapshot/Restore 在同一临界区语义下整体换入换出，恢复后当前版本、已发送行金额与贷项回到快照时刻",
		},
	}
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

// buildRaceLinearizations 以串行方式精确演示 MarkSent×Activate 竞态允许的两种完整线性化结局。
func buildRaceLinearizations(rec *recorder) []RaceLinearization {
	setup := func(period, batchID string) (*fin.FinanceBillingRun, fin.BillVersion, fin.BillVersion) {
		f := fin.NewFinanceBillingRun()
		if _, err := f.CreateBatch(batchID, period); err != nil {
			rec.check(false, "linearization create: %v", err)
		}
		v1, err := f.Calculate(batchID, billLines())
		rec.check(err == nil, "linearization v1: %v", err)
		rec.check(f.SubmitReview(batchID) == nil, "linearization review v1")
		if _, err := f.ActivateVersion(batchID, v1.ID); err != nil {
			rec.check(false, "linearization activate v1: %v", err)
		}
		v2, err := f.Rerun(batchID)
		rec.check(err == nil, "linearization rerun v2: %v", err)
		rec.check(f.SubmitReview(batchID) == nil, "linearization review v2")
		return f, v1, v2
	}

	fA, v1A, v2A := setup("2026-LIN-A", "B-LIN-A")
	sentA, errMarkA := fA.MarkSent("B-LIN-A", v1A.ID)
	_, errActA := fA.ActivateVersion("B-LIN-A", v2A.ID)
	statusA1, _ := fA.VersionStatus(v1A.ID)
	statusA2, _ := fA.VersionStatus(v2A.ID)
	curA, okA, _ := fA.CurrentVersion("2026-LIN-A")
	linA := RaceLinearization{
		Order: "mark_sent_then_activate", Setup: "v1=current 未发送；v2=已复核草稿",
		MarkSentErr: errString(errMarkA), ActivateErr: errString(errActA),
		V1Status: statusA1, V2Status: statusA2,
		CurrentID: curA.ID, SlotCurrentID: curA.ID,
		InvariantOK: errMarkA == nil && errActA == nil && sentA.Status == fin.VersionSent &&
			statusA1 == fin.VersionSent && statusA2 == fin.VersionCurrent && okA && curA.ID == v2A.ID,
		Interpretation: "发送先冻结 v1 并清空当前槽；随后 v2 激活为当前；v1 只读账单保留，无矛盾",
	}
	rec.check(linA.InvariantOK, "linearization A invariant failed: %+v", linA)

	fB, v1B, v2B := setup("2026-LIN-B", "B-LIN-B")
	actResultB, errActB := fB.ActivateVersion("B-LIN-B", v2B.ID)
	_, errMarkB := fB.MarkSent("B-LIN-B", v1B.ID)
	statusB1, _ := fB.VersionStatus(v1B.ID)
	statusB2, _ := fB.VersionStatus(v2B.ID)
	curB, okB, _ := fB.CurrentVersion("2026-LIN-B")
	linB := RaceLinearization{
		Order: "activate_then_mark_sent", Setup: "v1=current 未发送；v2=已复核草稿",
		MarkSentErr: errString(errMarkB), ActivateErr: errString(errActB),
		V1Status: statusB1, V2Status: statusB2,
		CurrentID: curB.ID, SlotCurrentID: curB.ID,
		InvariantOK: errActB == nil && actResultB.VoidedVersionID == v1B.ID &&
			errors.Is(errMarkB, fin.ErrVersionNotCurrent) && statusB1 == fin.VersionVoided &&
			statusB2 == fin.VersionCurrent && okB && curB.ID == v2B.ID,
		Interpretation: "激活先把未发送旧当前 v1 作废、v2 成为当前；迟到的发送目标已非当前，返回 ErrVersionNotCurrent 冲突",
	}
	rec.check(linB.InvariantOK, "linearization B invariant failed: %+v", linB)

	return []RaceLinearization{linA, linB}
}

func reflectDeepEqualLines(a, b []fin.BillLine) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func containsAny(haystack []string, needle string) bool {
	for _, item := range haystack {
		if strings.Contains(item, needle) {
			return true
		}
	}
	return false
}

func writeConcurrencyMarkdown(path string, record *ConcurrencyRecord) error {
	var b strings.Builder
	b.WriteString("# 并发激活记录（batch55-go-app-finance-02）\n\n")
	b.WriteString(fmt.Sprintf("- 生成时间：%s\n", record.GeneratedAt))
	b.WriteString(fmt.Sprintf("- 运行环境：%s / %s\n", record.GoVersion, record.Platform))
	b.WriteString(fmt.Sprintf("- 临界区模型：%s\n\n", record.CriticalSection))

	stress := record.ActivationStress
	b.WriteString("## 1. 同账期多版本并发激活压测\n\n")
	b.WriteString(fmt.Sprintf("每轮 %d 个已复核草稿（%d 个批次、同一账期），%d 轮；goroutine 以 barrier 同时释放。\n\n",
		stress.VersionsPerRound, stress.BatchesPerRound, stress.Rounds))
	b.WriteString(fmt.Sprintf("- 调用总数：%d，成功：%d，失败：%d\n", stress.TotalCalls, stress.SuccessfulCalls, stress.FailedCalls))
	b.WriteString(fmt.Sprintf("- 每轮最终 current 恰好 1 个且与账期槽位一致：**%v**\n\n", stress.AllRoundsSingleCurrent))
	b.WriteString("| 轮次 | 账期 | 版本数 | 全部调用成功 | current | voided | draft | 槽位当前版本 | 槽位一致 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range stress.RoundResults {
		b.WriteString(fmt.Sprintf("| %d | %s | %d | %v | %d | %d | %d | `%s` | %v |\n",
			r.Round, r.Period, r.VersionCount, r.AllCallsSucceeded, r.CurrentCount, r.VoidedCount,
			r.DraftCount, r.SlotCurrentID, r.CurrentMatchesSlot))
	}

	b.WriteString("\n### 第 0 轮逐 goroutine 记录（按提交完成顺序）\n\n")
	if len(stress.RoundResults) > 0 {
		r0 := stress.RoundResults[0]
		b.WriteString("| 完成序 | 调用下标 | 版本 ID | 批次 | 结果 | 成为当前 | 作废旧版 | 错误 |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
		// Outcomes 自身带 CompletionOrder；按完成序排序输出。
		ordered := make([]ActivationOutcome, len(r0.Outcomes))
		copy(ordered, r0.Outcomes)
		for i := 0; i < len(ordered); i++ {
			for j := i + 1; j < len(ordered); j++ {
				if ordered[j].CompletionOrder < ordered[i].CompletionOrder {
					ordered[i], ordered[j] = ordered[j], ordered[i]
				}
			}
		}
		for _, o := range ordered {
			result := "success"
			if !o.OK {
				result = "FAILED"
			}
			errMsg := o.Error
			if errMsg == "" {
				errMsg = "-"
			}
			voided := o.VoidedVersionID
			if voided == "" {
				voided = "-"
			}
			b.WriteString(fmt.Sprintf("| %d | %d | `%s` | `%s` | %s | `%s` | `%s` | %s |\n",
				o.CompletionOrder, o.Index, o.VersionID, o.BatchID, result, o.ResultCurrentID, voided, errMsg))
		}
		b.WriteString(fmt.Sprintf("\n提交完成顺序链：%s\n", strings.Join(r0.CompletionOrderIDs, " → ")))
	}

	same := record.SameTargetRace
	b.WriteString("\n## 2. 同一草稿版本被并发激活\n\n")
	b.WriteString(fmt.Sprintf("- goroutine 数：%d；成功调用：%d；失败：%d\n", same.Goroutines, same.SuccessfulCalls, same.FailedCalls))
	b.WriteString(fmt.Sprintf("- 最终状态：`%s`；current 计数：%d；槽位：`%s`；结论：**%v**（首次激活后其余调用幂等返回同一当前版本）\n\n",
		same.FinalStatus, same.CurrentCount, same.SlotCurrentID, same.Passed))

	race := record.SendActivateRace
	b.WriteString("## 3. MarkSent × ActivateVersion 竞态（" + fmt.Sprintf("%d", race.Rounds) + " 轮）\n\n")
	b.WriteString("场景：v1 已激活为当前未发送版本，v2 为已复核新草稿；两 goroutine 以 barrier 同时发起 `MarkSent(B, v1)` 与 `ActivateVersion(B, v2)`。\n\n")
	b.WriteString(fmt.Sprintf("- 发送先提交（v1→sent_readonly、当前槽清空，随后 v2 激活为当前）：**%d** 轮\n", race.MarkFirstCount))
	b.WriteString(fmt.Sprintf("- 激活先提交（v1→voided、v2→current，MarkSent 对非当前目标返回 `ErrVersionNotCurrent` 冲突）：**%d** 轮\n", race.ActivateFirstConflictCount))
	b.WriteString(fmt.Sprintf("- 其他/异常：%d 轮；不变量违例：**%d**\n\n", race.OtherCount, race.InvariantViolations))
	b.WriteString("| 轮次 | 结局分类 | MarkSent 结果 | Activate 结果 | v1 状态 | v2 状态 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
	for _, e := range race.Examples {
		b.WriteString(fmt.Sprintf("| %d | %s | %s | %s | `%s` | `%s` |\n",
			e.Round, e.Class, e.MarkSentErr, e.ActivateErr, e.V1Status, e.V2Status))
	}

	b.WriteString("\n### 3.1 两种合法线性化的确定性复现\n\n")
	b.WriteString("并行压测证明无不变量违例；下面两组串行调用精确给出竞态临界区允许的两个完整结局（与并行调度顺序一一对应）。\n\n")
	b.WriteString("| 顺序 | MarkSent 结果 | Activate 结果 | v1 状态 | v2 状态 | 当前版本 | 不变量 | 解释 |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, lin := range record.RaceLinearizations {
		b.WriteString(fmt.Sprintf("| `%s` | %s | %s | `%s` | `%s` | `%s` | %v | %s |\n",
			lin.Order, lin.MarkSentErr, lin.ActivateErr, lin.V1Status, lin.V2Status,
			lin.CurrentID, lin.InvariantOK, lin.Interpretation))
	}

	b.WriteString("\n## 4. 不变量核对清单\n\n")
	for _, item := range record.InvariantChecklist {
		b.WriteString(fmt.Sprintf("- [x] %s\n", item))
	}
	b.WriteString("\n## 5. 复现方式\n\n")
	b.WriteString("```bash\n")
	b.WriteString("export GOCACHE=/tmp/gocache-fin GOPATH=/tmp/gopath-fin\n")
	b.WriteString("go test ./... -count=1 -race\n")
	b.WriteString("go run ./cmd/finance-demo -out artifacts\n")
	b.WriteString("bash scripts/verify.sh   # 一键：gofmt + vet + 全量测试 + race + 重新生成本记录与样例\n")
	b.WriteString("```\n")

	return os.WriteFile(path, []byte(b.String()), 0o644)
}
