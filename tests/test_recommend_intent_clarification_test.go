package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-05"
)

var intentBase = time.Date(2026, 5, 4, 10, 0, 0, 0, time.UTC)

func intentCandidate(intentID string, score float64, categories ...string) impl.IntentCandidate {
	return impl.IntentCandidate{IntentID: intentID, Score: score, Categories: categories}
}

func openIntentSession(t *testing.T, r *impl.RecommendIntentClarification, query string, candidates []impl.IntentCandidate) impl.ClarificationSession {
	t.Helper()
	session, err := r.OpenClarification("dev-1", query, candidates, intentBase)
	if err != nil {
		t.Fatalf("OpenClarification(%q): %v", query, err)
	}
	return session
}

func TestShouldClarifyWhenBandAndCategoriesDiffer(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	if !r.ShouldClarify(candidates) {
		t.Fatalf("ShouldClarify with scores 0.90/0.87 and different categories = false, want true")
	}
	session, err := r.OpenClarification("dev-1", "smart speaker", candidates, intentBase)
	if err != nil {
		t.Fatalf("OpenClarification for in-band candidates: %v", err)
	}
	if len(session.Candidates) != 2 {
		t.Fatalf("clarification options = %d, want 2", len(session.Candidates))
	}
	if session.Candidates[0].IntentID != "intent-a" || session.Candidates[0].Score != 0.90 {
		t.Fatalf("first option = %+v, want intent-a at score 0.90", session.Candidates[0])
	}
	if session.Candidates[1].IntentID != "intent-b" || session.Candidates[1].Score != 0.87 {
		t.Fatalf("second option = %+v, want intent-b at score 0.87", session.Candidates[1])
	}
	if session.State != impl.ClarificationPending {
		t.Fatalf("session state = %v, want ClarificationPending", session.State)
	}
}

func TestNoClarifyWhenScoresAreApart(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.80, "appliances"),
	}
	if r.ShouldClarify(candidates) {
		t.Fatalf("ShouldClarify with scores 0.90/0.80 = true, want false because the gap exceeds the ambiguity band")
	}
	result, err := r.ResolveIntent("dev-1", "noise cancelling headphones", candidates, intentBase)
	if err != nil {
		t.Fatalf("ResolveIntent: %v", err)
	}
	if result.Decision != impl.DecisionDirect || result.IntentID != "intent-a" {
		t.Fatalf("decision = %v/%s, want direct intent-a when the score gap is wide", result.Decision, result.IntentID)
	}
}

func TestNoClarifyWhenCategorySetsMatch(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "home", "kitchen"),
		intentCandidate("intent-b", 0.88, "kitchen", "home"),
	}
	if r.ShouldClarify(candidates) {
		t.Fatalf("ShouldClarify with identical category sets = true, want false")
	}
	result, err := r.ResolveIntent("dev-1", "coffee grinder", candidates, intentBase)
	if err != nil {
		t.Fatalf("ResolveIntent: %v", err)
	}
	if result.Decision != impl.DecisionDirect || result.IntentID != "intent-a" {
		t.Fatalf("decision = %v/%s, want direct intent-a when categories match", result.Decision, result.IntentID)
	}
}

func TestOpenClarificationKeepsBoundedOptions(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-e", 0.99, "cat-e"),
		intentCandidate("intent-d", 0.90, "cat-d"),
		intentCandidate("intent-c", 0.85, "cat-c"),
		intentCandidate("intent-b", 0.80, "cat-b"),
		intentCandidate("intent-a", 0.70, "cat-a"),
	}
	session := openIntentSession(t, r, "wireless mouse", candidates)
	if len(session.Candidates) != impl.MaxClarifyCandidates {
		t.Fatalf("option count = %d, want %d", len(session.Candidates), impl.MaxClarifyCandidates)
	}
	if session.Candidates[0].IntentID != "intent-e" || session.Candidates[3].IntentID != "intent-b" {
		t.Fatalf("options = %+v, want top four by score ending at intent-b", session.Candidates)
	}
	if session.State != impl.ClarificationPending {
		t.Fatalf("session state = %v, want ClarificationPending", session.State)
	}
	if _, err := r.OpenClarification("dev-1", "empty", nil, intentBase); !errors.Is(err, impl.ErrNoCandidates) {
		t.Fatalf("OpenClarification without candidates error = %v, want ErrNoCandidates", err)
	}
}

func TestChooseIntentPinsTheSession(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if err := r.ChooseIntent(session.ID, "intent-b", intentBase.Add(time.Minute)); err != nil {
		t.Fatalf("ChooseIntent: %v", err)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationChosen {
		t.Fatalf("session state after choose = %v, %v; want ClarificationChosen", state, err)
	}
	pinned, ok, err := r.PinnedIntent("dev-1", intentBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("PinnedIntent: %v", err)
	}
	if !ok || pinned != "intent-b" {
		t.Fatalf("pin = %q, %v; want intent-b, true", pinned, ok)
	}
	result, err := r.ResolveIntent("dev-1", "smart speaker", candidates, intentBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent with pin: %v", err)
	}
	if result.Decision != impl.DecisionDirect || result.IntentID != "intent-b" || !result.Pinned {
		t.Fatalf("pinned resolution = %+v, want direct intent-b with Pinned true", result)
	}
}

func TestPinnedIntentOutranksFreshScores(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if err := r.ChooseIntent(session.ID, "intent-b", intentBase); err != nil {
		t.Fatalf("ChooseIntent: %v", err)
	}

	fresh := []impl.IntentCandidate{
		intentCandidate("intent-c", 0.97, "outdoor"),
		intentCandidate("intent-d", 0.92, "kitchen"),
	}
	result, err := r.ResolveIntent("dev-1", "smart speaker", fresh, intentBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent with active pin: %v", err)
	}
	if result.Decision != impl.DecisionDirect || result.IntentID != "intent-b" || !result.Pinned {
		t.Fatalf("pinned resolution = %+v, want direct intent-b with Pinned true", result)
	}
	pinned, ok, err := r.PinnedIntent("dev-1", intentBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("PinnedIntent: %v", err)
	}
	if !ok || pinned != "intent-b" {
		t.Fatalf("pin with fresh scores = %q, %v; want intent-b, true", pinned, ok)
	}
}

func TestPinExpiresAfterThirtyMinutes(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if err := r.ChooseIntent(session.ID, "intent-b", intentBase); err != nil {
		t.Fatalf("ChooseIntent: %v", err)
	}
	if _, ok, err := r.PinnedIntent("dev-1", intentBase.Add(31*time.Minute)); err != nil || ok {
		t.Fatalf("pin after 31 minutes = %v, %v; want expired", ok, err)
	}
	clear := []impl.IntentCandidate{
		intentCandidate("intent-c", 0.95, "outdoor"),
		intentCandidate("intent-d", 0.40, "kitchen"),
	}
	result, err := r.ResolveIntent("dev-1", "smart speaker", clear, intentBase.Add(31*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent after pin expiry: %v", err)
	}
	if result.Pinned || result.IntentID != "intent-c" {
		t.Fatalf("resolution after pin expiry = %+v, want fresh intent-c without pin", result)
	}
}

func TestChooseRejectsUnknownIntent(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if err := r.ChooseIntent(session.ID, "intent-z", intentBase); !errors.Is(err, impl.ErrIntentNotCandidate) {
		t.Fatalf("ChooseIntent with unknown intent error = %v, want ErrIntentNotCandidate", err)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationPending {
		t.Fatalf("session state after rejected choice = %v, %v; want ClarificationPending", state, err)
	}
	if _, ok, err := r.PinnedIntent("dev-1", intentBase); err != nil || ok {
		t.Fatalf("pin after rejected choice = %v, %v; want none", ok, err)
	}
}

func TestDuplicateCandidatesAreCollapsed(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-a", 0.85, "electronics"),
		intentCandidate("intent-b", 0.80, "appliances"),
		intentCandidate("intent-c", 0.70, "outdoor"),
	}
	session := openIntentSession(t, r, "tablet", candidates)
	if len(session.Candidates) != 3 {
		t.Fatalf("deduplicated option count = %d, want 3", len(session.Candidates))
	}
	seen := make(map[string]int)
	for _, candidate := range session.Candidates {
		seen[candidate.IntentID]++
	}
	if seen["intent-a"] != 1 {
		t.Fatalf("intent-a appears %d times, want exactly once", seen["intent-a"])
	}
	if session.Candidates[0].IntentID != "intent-a" || session.Candidates[0].Score != 0.90 {
		t.Fatalf("first deduplicated option = %+v, want intent-a at its highest score", session.Candidates[0])
	}
}

func TestSecondClarificationForSameQueryIsRejected(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if _, err := r.OpenClarification("dev-1", "smart speaker", candidates, intentBase.Add(time.Minute)); !errors.Is(err, impl.ErrClarificationExists) {
		t.Fatalf("second OpenClarification error = %v, want ErrClarificationExists", err)
	}
	result, err := r.ResolveIntent("dev-1", "smart speaker", candidates, intentBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent while pending: %v", err)
	}
	if result.Decision != impl.DecisionClarify || result.SessionID != session.ID {
		t.Fatalf("pending resolution = %+v, want the existing session %s", result, session.ID)
	}
}

func TestTimeoutFallsBackToBroadIntent(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	result, err := r.ResolveIntent("dev-1", "smart speaker", candidates, intentBase.Add(6*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent after timeout: %v", err)
	}
	if result.Decision != impl.DecisionBroadFallback {
		t.Fatalf("decision after timeout = %v, want DecisionBroadFallback", result.Decision)
	}
	if result.IntentID != impl.BroadIntentID {
		t.Fatalf("fallback intent = %s, want %s", result.IntentID, impl.BroadIntentID)
	}
	if result.SessionID != session.ID {
		t.Fatalf("fallback session = %s, want %s", result.SessionID, session.ID)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationTimedOut {
		t.Fatalf("session state after timeout = %v, %v; want ClarificationTimedOut", state, err)
	}
}

func TestChooseAfterCompletionIsRejected(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if err := r.ChooseIntent(session.ID, "intent-b", intentBase); err != nil {
		t.Fatalf("first ChooseIntent: %v", err)
	}
	if err := r.ChooseIntent(session.ID, "intent-a", intentBase.Add(time.Minute)); !errors.Is(err, impl.ErrClarificationClosed) {
		t.Fatalf("ChooseIntent after completion error = %v, want ErrClarificationClosed", err)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationChosen {
		t.Fatalf("session state after rejected choice = %v, %v; want ClarificationChosen", state, err)
	}
	pinned, ok, err := r.PinnedIntent("dev-1", intentBase.Add(time.Minute))
	if err != nil {
		t.Fatalf("PinnedIntent: %v", err)
	}
	if !ok || pinned != "intent-b" {
		t.Fatalf("pin after rejected choice = %q, %v; want intent-b, true", pinned, ok)
	}
}

func TestCancelledClarificationLeavesNoPin(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	if err := r.CancelClarification(session.ID); err != nil {
		t.Fatalf("CancelClarification: %v", err)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationCancelled {
		t.Fatalf("session state after cancel = %v, %v; want ClarificationCancelled", state, err)
	}
	if err := r.ChooseIntent(session.ID, "intent-b", intentBase.Add(time.Minute)); !errors.Is(err, impl.ErrClarificationClosed) {
		t.Fatalf("ChooseIntent after cancel error = %v, want ErrClarificationClosed", err)
	}
	if _, ok, err := r.PinnedIntent("dev-1", intentBase.Add(time.Minute)); err != nil || ok {
		t.Fatalf("pin after cancel = %v, %v; want none", ok, err)
	}
}

func TestExplainChoiceReportsScoreAndCategoryDifference(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.90, "electronics", "audio"),
		intentCandidate("intent-b", 0.87, "appliances"),
	}
	session := openIntentSession(t, r, "smart speaker", candidates)
	explanation, err := r.ExplainChoice(session.ID)
	if err != nil {
		t.Fatalf("ExplainChoice: %v", err)
	}
	if explanation.TopIntent != "intent-a" || explanation.SecondIntent != "intent-b" {
		t.Fatalf("explained intents = %s/%s, want intent-a/intent-b", explanation.TopIntent, explanation.SecondIntent)
	}
	if explanation.TopScore != 0.90 || explanation.SecondScore != 0.87 {
		t.Fatalf("explained scores = %v/%v, want 0.90/0.87", explanation.TopScore, explanation.SecondScore)
	}
	if explanation.Band != impl.AmbiguityBand {
		t.Fatalf("explained band = %v, want %v", explanation.Band, impl.AmbiguityBand)
	}
	if len(explanation.TopCategories) != 2 || explanation.TopCategories[0] != "electronics" || explanation.TopCategories[1] != "audio" {
		t.Fatalf("top categories = %v, want [electronics audio]", explanation.TopCategories)
	}
	if len(explanation.SecondCategories) != 1 || explanation.SecondCategories[0] != "appliances" {
		t.Fatalf("second categories = %v, want [appliances]", explanation.SecondCategories)
	}
}

func TestClearWinnerResolvesDirectly(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	candidates := []impl.IntentCandidate{
		intentCandidate("intent-a", 0.95, "electronics"),
		intentCandidate("intent-b", 0.40, "appliances"),
	}
	result, err := r.ResolveIntent("dev-1", "wireless mouse", candidates, intentBase)
	if err != nil {
		t.Fatalf("ResolveIntent: %v", err)
	}
	if result.Decision != impl.DecisionDirect {
		t.Fatalf("decision = %v, want DecisionDirect", result.Decision)
	}
	if result.IntentID != "intent-a" {
		t.Fatalf("resolved intent = %s, want intent-a", result.IntentID)
	}
	if result.SessionID != "" {
		t.Fatalf("direct resolution opened session %q, want none", result.SessionID)
	}
	if result.Pinned {
		t.Fatalf("direct resolution marked pinned, want false")
	}
}
