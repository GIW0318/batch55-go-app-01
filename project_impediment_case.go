package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// 阻塞案按严重级别设定的处理窗口，单位秒。
const (
	SeverityOneWindowSeconds   int64 = 4 * 60 * 60
	SeverityTwoWindowSeconds   int64 = 8 * 60 * 60
	SeverityThreeWindowSeconds int64 = 24 * 60 * 60
	MaxSeverity                      = 3
	MaxEscalations                   = 2
)

var (
	ErrNotImplemented    = errors.New("project_impediment_case: not implemented")
	ErrInvalidArgument   = errors.New("project_impediment_case: invalid argument")
	ErrCaseNotFound      = errors.New("project_impediment_case: case not found")
	ErrInvalidTransition = errors.New("project_impediment_case: invalid state transition")
	ErrEvidenceRequired  = errors.New("project_impediment_case: verification evidence required")
)

// CaseState 描述阻塞案的生命周期状态。
type CaseState int

const (
	CaseRegistered CaseState = iota // 已登记
	CaseGraded                      // 已定级
	CaseInProgress                  // 处理中
	CaseResolved                    // 已解决
	CaseVerified                    // 已验证
	CaseClosed                      // 已关闭
)

// CaseView 是阻塞案的只读视图。
type CaseView struct {
	CaseID      string
	TaskID      string
	Reason      string
	Severity    int
	State       CaseState
	Deadline    int64
	Owner       string
	Evidence    string
	Escalations int
	OpenedAt    int64
}

// TaskBlockStatus 汇总任务当前的阻塞状态。
type TaskBlockStatus struct {
	TaskID              string
	Blocked             bool
	ActiveCases         int
	PendingVerification int
	VerifiedCases       int
	ClosedCases         int
	Reasons             []string
}

// Escalation 记录一次超时升级。
type Escalation struct {
	CaseID       string
	TaskID       string
	FromSeverity int
	ToSeverity   int
	NewDeadline  int64
	At           int64
}

// CaseEvent 是阻塞案时钟线上的一条审计记录。
type CaseEvent struct {
	Type         string `json:"type"`
	At           int64  `json:"at"`
	FromSeverity int    `json:"fromSeverity,omitempty"`
	ToSeverity   int    `json:"toSeverity,omitempty"`
	Deadline     int64  `json:"deadline,omitempty"`
	Owner        string `json:"owner,omitempty"`
	Evidence     string `json:"evidence,omitempty"`
}

type caseRecord struct {
	Seq                uint64
	CaseID             string
	TaskID             string
	Reason             string
	Severity           int
	State              CaseState
	Deadline           int64
	Owner              string
	Evidence           string
	Escalations        int
	OpenedAt           int64
	Timeline           []CaseEvent
	HasEscalationAt    bool
	LastEscalationAt   int64
	MaxOvertimeTraced  bool
	MaxOvertimeTraceAt int64
}

func (r *caseRecord) view() CaseView {
	return CaseView{
		CaseID:      r.CaseID,
		TaskID:      r.TaskID,
		Reason:      r.Reason,
		Severity:    r.Severity,
		State:       r.State,
		Deadline:    r.Deadline,
		Owner:       r.Owner,
		Evidence:    r.Evidence,
		Escalations: r.Escalations,
		OpenedAt:    r.OpenedAt,
	}
}

func (r *caseRecord) addEvent(event CaseEvent) {
	r.Timeline = append(r.Timeline, event)
}

// ProjectImpedimentCase 管理任务的阻塞案、升级时钟与解除验证。
type ProjectImpedimentCase struct {
	mu         sync.RWMutex
	cases      map[string]*caseRecord
	nextCaseID uint64
}

func NewProjectImpedimentCase() *ProjectImpedimentCase {
	return &ProjectImpedimentCase{cases: make(map[string]*caseRecord)}
}

func severityWindow(severity int) (int64, bool) {
	switch severity {
	case 1:
		return SeverityOneWindowSeconds, true
	case 2:
		return SeverityTwoWindowSeconds, true
	case 3:
		return SeverityThreeWindowSeconds, true
	default:
		return 0, false
	}
}

func (p *ProjectImpedimentCase) Register(taskID, reason string, severity int, now int64) (CaseView, error) {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(reason) == "" {
		return CaseView{}, ErrInvalidArgument
	}
	window, ok := severityWindow(severity)
	if !ok {
		return CaseView{}, ErrInvalidArgument
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.ensureCasesLocked()

	// 已关闭的案不再占用该任务/原因的活跃名额；已登记到已验证的案则返回原案。
	for _, existing := range p.cases {
		if existing.TaskID == taskID && existing.Reason == reason && existing.State != CaseClosed {
			return existing.view(), nil
		}
	}

	p.nextCaseID++
	id := fmt.Sprintf("case-%d", p.nextCaseID)
	record := &caseRecord{
		Seq:      p.nextCaseID,
		CaseID:   id,
		TaskID:   taskID,
		Reason:   reason,
		Severity: severity,
		State:    CaseRegistered,
		Deadline: now + window,
		OpenedAt: now,
	}
	record.addEvent(CaseEvent{
		Type:         "registered",
		At:           now,
		FromSeverity: severity,
		ToSeverity:   severity,
		Deadline:     record.Deadline,
	})
	p.cases[id] = record
	return record.view(), nil
}

func (p *ProjectImpedimentCase) Grade(caseID string, severity int, now int64) (CaseView, error) {
	if _, ok := severityWindow(severity); !ok {
		return CaseView{}, ErrInvalidArgument
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}
	if record.State != CaseRegistered {
		return CaseView{}, ErrInvalidTransition
	}

	window, _ := severityWindow(severity)
	fromSeverity := record.Severity
	record.Severity = severity
	record.Deadline = now + window
	record.State = CaseGraded
	record.addEvent(CaseEvent{
		Type:         "graded",
		At:           now,
		FromSeverity: fromSeverity,
		ToSeverity:   severity,
		Deadline:     record.Deadline,
	})
	return record.view(), nil
}

func (p *ProjectImpedimentCase) Claim(caseID, owner string, now int64) (CaseView, error) {
	if strings.TrimSpace(owner) == "" {
		return CaseView{}, ErrInvalidArgument
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}
	if record.State != CaseGraded {
		return CaseView{}, ErrInvalidTransition
	}

	record.Owner = owner
	record.State = CaseInProgress
	record.addEvent(CaseEvent{Type: "claimed", At: now, Owner: owner, Deadline: record.Deadline})
	return record.view(), nil
}

func (p *ProjectImpedimentCase) MarkResolved(caseID string, now int64) (CaseView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}
	if record.State != CaseInProgress {
		return CaseView{}, ErrInvalidTransition
	}

	record.State = CaseResolved
	record.addEvent(CaseEvent{Type: "resolved", At: now, Owner: record.Owner, Deadline: record.Deadline})
	return record.view(), nil
}

func (p *ProjectImpedimentCase) SubmitVerification(caseID, evidence string, now int64) (CaseView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}

	evidence = strings.TrimSpace(evidence)
	if evidence == "" {
		return CaseView{}, ErrEvidenceRequired
	}

	// 同一证据的验证是幂等的；已关闭案也不会因重复提交而重新打开。
	if record.State == CaseVerified || record.State == CaseClosed {
		if record.Evidence == evidence {
			return record.view(), nil
		}
		return CaseView{}, ErrInvalidTransition
	}
	if record.State != CaseResolved {
		return CaseView{}, ErrInvalidTransition
	}

	record.Evidence = evidence
	record.State = CaseVerified
	record.addEvent(CaseEvent{Type: "verified", At: now, Evidence: evidence, Deadline: record.Deadline})
	return record.view(), nil
}

func (p *ProjectImpedimentCase) Close(caseID string, now int64) (CaseView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}
	if record.State == CaseClosed {
		return record.view(), nil
	}
	if record.State != CaseVerified {
		return CaseView{}, ErrInvalidTransition
	}

	record.State = CaseClosed
	record.addEvent(CaseEvent{Type: "closed", At: now, Evidence: record.Evidence, Deadline: record.Deadline})
	return record.view(), nil
}

func (p *ProjectImpedimentCase) Case(caseID string) (CaseView, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}
	return record.view(), nil
}

func (p *ProjectImpedimentCase) Timeline(caseID string) ([]CaseEvent, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return nil, err
	}
	return append([]CaseEvent(nil), record.Timeline...), nil
}

func (p *ProjectImpedimentCase) ActiveCases(taskID string) []CaseView {
	p.mu.RLock()
	defer p.mu.RUnlock()

	records := make([]*caseRecord, 0)
	for _, record := range p.cases {
		// 活跃案是尚未关闭的案；已验证案仍在列表中，直到 Close 后退出。
		if record.TaskID == taskID && record.State != CaseClosed {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Seq < records[j].Seq })

	views := make([]CaseView, 0, len(records))
	for _, record := range records {
		views = append(views, record.view())
	}
	return views
}

func (p *ProjectImpedimentCase) TaskStatus(taskID string) (TaskBlockStatus, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	records := make([]*caseRecord, 0)
	for _, record := range p.cases {
		if record.TaskID == taskID {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Seq < records[j].Seq })

	status := TaskBlockStatus{TaskID: taskID}
	for _, record := range records {
		switch record.State {
		case CaseRegistered, CaseGraded, CaseInProgress:
			status.ActiveCases++
			status.Blocked = true
			status.Reasons = append(status.Reasons, record.Reason)
		case CaseResolved:
			status.ActiveCases++
			status.PendingVerification++
			status.Blocked = true
			status.Reasons = append(status.Reasons, record.Reason)
		case CaseVerified:
			status.ActiveCases++
			status.VerifiedCases++
		case CaseClosed:
			status.ClosedCases++
		}
	}
	return status, nil
}

func (p *ProjectImpedimentCase) ScanDue(now int64) ([]Escalation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	records := make([]*caseRecord, 0)
	for _, record := range p.cases {
		if record.State == CaseRegistered || record.State == CaseGraded || record.State == CaseInProgress {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Seq < records[j].Seq })

	escalations := make([]Escalation, 0)
	for _, record := range records {
		if record.Deadline > now {
			continue
		}
		// 已解决待验证、已验证和已关闭的案不参与超时升级。
		if record.State == CaseResolved || record.State == CaseVerified || record.State == CaseClosed {
			continue
		}
		if record.Severity >= MaxSeverity {
			// 最高级别后只留一次超时痕迹，不再提高级别或延长截止。
			if !record.MaxOvertimeTraced {
				record.MaxOvertimeTraced = true
				record.MaxOvertimeTraceAt = now
				record.addEvent(CaseEvent{
					Type:         "max_severity_overtime",
					At:           now,
					FromSeverity: MaxSeverity,
					ToSeverity:   MaxSeverity,
					Deadline:     record.Deadline,
				})
			}
			continue
		}
		// 同一个扫描时刻对该案最多升级一级。这样即便 now 已远超新截止，
		// 并发或重试的同一时刻扫描也不会继续把级别和截止往前推。
		if record.HasEscalationAt && record.LastEscalationAt == now {
			continue
		}

		fromSeverity := record.Severity
		toSeverity := fromSeverity + 1
		window, _ := severityWindow(toSeverity)
		// 以原截止为基准推进，而不是以扫描时刻为基准；同一级只重算一次。
		record.Deadline += window
		record.Severity = toSeverity
		record.Escalations++
		record.HasEscalationAt = true
		record.LastEscalationAt = now
		record.MaxOvertimeTraced = false
		record.MaxOvertimeTraceAt = 0
		record.addEvent(CaseEvent{
			Type:         "escalated",
			At:           now,
			FromSeverity: fromSeverity,
			ToSeverity:   toSeverity,
			Deadline:     record.Deadline,
		})
		escalations = append(escalations, Escalation{
			CaseID:       record.CaseID,
			TaskID:       record.TaskID,
			FromSeverity: fromSeverity,
			ToSeverity:   toSeverity,
			NewDeadline:  record.Deadline,
			At:           now,
		})
	}
	return escalations, nil
}

func (p *ProjectImpedimentCase) Reopen(caseID, evidence string, now int64) (CaseView, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	record, err := p.caseLocked(caseID)
	if err != nil {
		return CaseView{}, err
	}
	if record.State != CaseVerified {
		return CaseView{}, ErrInvalidTransition
	}

	evidence = strings.TrimSpace(evidence)
	if evidence == "" {
		evidence = record.Evidence
	}
	window, ok := severityWindow(record.Severity)
	if !ok {
		return CaseView{}, ErrInvalidArgument
	}

	oldEvidence := record.Evidence
	record.State = CaseInProgress
	record.Deadline = now + window
	record.Evidence = ""
	record.HasEscalationAt = false
	record.LastEscalationAt = 0
	record.MaxOvertimeTraced = false
	record.MaxOvertimeTraceAt = 0
	record.addEvent(CaseEvent{
		Type:     "reopened",
		At:       now,
		Evidence: oldEvidence,
		Deadline: record.Deadline,
		Owner:    record.Owner,
	})
	if evidence != "" && evidence != oldEvidence {
		record.addEvent(CaseEvent{Type: "reopen_evidence", At: now, Evidence: evidence})
	}
	return record.view(), nil
}

const snapshotVersion = 1

type caseSnapshot struct {
	Seq                uint64      `json:"seq"`
	CaseID             string      `json:"caseId"`
	TaskID             string      `json:"taskId"`
	Reason             string      `json:"reason"`
	Severity           int         `json:"severity"`
	State              CaseState   `json:"state"`
	Deadline           int64       `json:"deadline"`
	Owner              string      `json:"owner"`
	Evidence           string      `json:"evidence"`
	Escalations        int         `json:"escalations"`
	OpenedAt           int64       `json:"openedAt"`
	Timeline           []CaseEvent `json:"timeline"`
	HasEscalationAt    bool        `json:"hasEscalationAt"`
	LastEscalationAt   int64       `json:"lastEscalationAt"`
	MaxOvertimeTraced  bool        `json:"maxOvertimeTraced"`
	MaxOvertimeTraceAt int64       `json:"maxOvertimeTraceAt"`
}

type stateSnapshot struct {
	Version    int            `json:"version"`
	NextCaseID uint64         `json:"nextCaseId"`
	Cases      []caseSnapshot `json:"cases"`
}

func (p *ProjectImpedimentCase) Snapshot() ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	records := make([]*caseRecord, 0, len(p.cases))
	for _, record := range p.cases {
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Seq < records[j].Seq })

	data := stateSnapshot{
		Version:    snapshotVersion,
		NextCaseID: p.nextCaseID,
		Cases:      make([]caseSnapshot, 0, len(records)),
	}
	for _, record := range records {
		data.Cases = append(data.Cases, caseSnapshot{
			Seq:                record.Seq,
			CaseID:             record.CaseID,
			TaskID:             record.TaskID,
			Reason:             record.Reason,
			Severity:           record.Severity,
			State:              record.State,
			Deadline:           record.Deadline,
			Owner:              record.Owner,
			Evidence:           record.Evidence,
			Escalations:        record.Escalations,
			OpenedAt:           record.OpenedAt,
			Timeline:           append([]CaseEvent(nil), record.Timeline...),
			HasEscalationAt:    record.HasEscalationAt,
			LastEscalationAt:   record.LastEscalationAt,
			MaxOvertimeTraced:  record.MaxOvertimeTraced,
			MaxOvertimeTraceAt: record.MaxOvertimeTraceAt,
		})
	}
	return json.Marshal(data)
}

func (p *ProjectImpedimentCase) Restore(data []byte) error {
	var restored stateSnapshot
	if err := json.Unmarshal(data, &restored); err != nil {
		return ErrInvalidArgument
	}
	if restored.Version != snapshotVersion {
		return ErrInvalidArgument
	}

	records := make(map[string]*caseRecord, len(restored.Cases))
	var maxSeq uint64
	for _, saved := range restored.Cases {
		if saved.CaseID == "" || saved.TaskID == "" || saved.Reason == "" {
			return ErrInvalidArgument
		}
		if _, ok := severityWindow(saved.Severity); !ok {
			return ErrInvalidArgument
		}
		if saved.State < CaseRegistered || saved.State > CaseClosed {
			return ErrInvalidArgument
		}
		if _, exists := records[saved.CaseID]; exists {
			return ErrInvalidArgument
		}
		seq := saved.Seq
		if seq == 0 {
			maxSeq++
			seq = maxSeq
		}
		if seq > maxSeq {
			maxSeq = seq
		}
		records[saved.CaseID] = &caseRecord{
			Seq:                seq,
			CaseID:             saved.CaseID,
			TaskID:             saved.TaskID,
			Reason:             saved.Reason,
			Severity:           saved.Severity,
			State:              saved.State,
			Deadline:           saved.Deadline,
			Owner:              saved.Owner,
			Evidence:           saved.Evidence,
			Escalations:        saved.Escalations,
			OpenedAt:           saved.OpenedAt,
			Timeline:           append([]CaseEvent(nil), saved.Timeline...),
			HasEscalationAt:    saved.HasEscalationAt,
			LastEscalationAt:   saved.LastEscalationAt,
			MaxOvertimeTraced:  saved.MaxOvertimeTraced,
			MaxOvertimeTraceAt: saved.MaxOvertimeTraceAt,
		}
	}

	nextCaseID := restored.NextCaseID
	if nextCaseID < maxSeq {
		nextCaseID = maxSeq
	}

	p.mu.Lock()
	p.cases = records
	p.nextCaseID = nextCaseID
	p.mu.Unlock()
	return nil
}

func (p *ProjectImpedimentCase) ensureCasesLocked() {
	if p.cases == nil {
		p.cases = make(map[string]*caseRecord)
	}
}

func (p *ProjectImpedimentCase) caseLocked(caseID string) (*caseRecord, error) {
	if p.cases == nil {
		return nil, ErrCaseNotFound
	}
	record, ok := p.cases[caseID]
	if !ok {
		return nil, ErrCaseNotFound
	}
	return record, nil
}
