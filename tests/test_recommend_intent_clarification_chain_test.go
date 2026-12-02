package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-05"
)

func chainCandidate(intentID string, score float64, categories ...string) impl.IntentCandidate {
	return impl.IntentCandidate{IntentID: intentID, Score: score, Categories: categories}
}

func TestCompleteClarificationPinAndFallbackChain(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	speakerCandidates := []impl.IntentCandidate{
		chainCandidate("speaker-body", 0.90, "audio", "electronics"),
		chainCandidate("speaker-accessory", 0.87, "accessories"),
	}

	resolved, err := r.ResolveIntent("phone-1", "smart speaker", speakerCandidates, at)
	if err != nil {
		t.Fatalf("ResolveIntent initial: %v", err)
	}
	if resolved.Decision != impl.DecisionClarify {
		t.Fatalf("initial decision = %v, want clarification", resolved.Decision)
	}

	explanation, err := r.ExplainChoice(resolved.SessionID)
	if err != nil {
		t.Fatalf("ExplainChoice: %v", err)
	}
	if explanation.TopScore != 0.90 || explanation.SecondScore != 0.87 || explanation.Band != impl.AmbiguityBand {
		t.Fatalf("explanation = %+v, want scores 0.90/0.87 in band %v", explanation, impl.AmbiguityBand)
	}

	if err := r.ChooseIntent(resolved.SessionID, "speaker-body", at.Add(time.Minute)); err != nil {
		t.Fatalf("ChooseIntent: %v", err)
	}
	pinned, ok, err := r.PinnedIntent("phone-1", at.Add(2*time.Minute))
	if err != nil || !ok || pinned != "speaker-body" {
		t.Fatalf("pin = %q/%v, %v; want speaker-body/true", pinned, ok, err)
	}

	refresh, err := r.ResolveIntent("phone-1", "smart speaker", speakerCandidates, at.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent refresh: %v", err)
	}
	if refresh.IntentID != "speaker-body" || !refresh.Pinned {
		t.Fatalf("refresh = %+v, want pinned speaker-body", refresh)
	}

	newQuery := []impl.IntentCandidate{
		chainCandidate("new-speaker", 0.92, "audio"),
		chainCandidate("new-accessory", 0.90, "accessories"),
	}
	changed, err := r.ResolveIntent("phone-1", "speaker parts", newQuery, at.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent changed query: %v", err)
	}
	if changed.Decision != impl.DecisionClarify || changed.SessionID == resolved.SessionID {
		t.Fatalf("changed query resolution = %+v, want a new clarification session", changed)
	}
	if _, ok, err := r.PinnedIntent("phone-1", at.Add(3*time.Minute)); err != nil || ok {
		t.Fatalf("old pin after query change = %v, %v; want none", ok, err)
	}

	timeout, err := r.ResolveIntent("phone-1", "speaker parts", newQuery, at.Add(8*time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent timeout: %v", err)
	}
	if timeout.Decision != impl.DecisionBroadFallback || timeout.IntentID != impl.BroadIntentID {
		t.Fatalf("timeout resolution = %+v, want broad fallback", timeout)
	}
	if len(timeout.Candidates) != 0 {
		t.Fatalf("timeout returned %d candidates, want none", len(timeout.Candidates))
	}
}

func TestQueryChangeCancelsPendingSessionAndOtherDeviceIsIsolated(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	at := time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC)
	first := []impl.IntentCandidate{
		chainCandidate("intent-a", 0.90, "cat-a"),
		chainCandidate("intent-b", 0.87, "cat-b"),
	}
	second := []impl.IntentCandidate{
		chainCandidate("intent-c", 0.91, "cat-c"),
		chainCandidate("intent-d", 0.89, "cat-d"),
	}

	session, err := r.OpenClarification("device-1", "query-one", first, at)
	if err != nil {
		t.Fatalf("OpenClarification: %v", err)
	}
	changed, err := r.ResolveIntent("device-1", "query-two", second, at.Add(time.Minute))
	if err != nil {
		t.Fatalf("ResolveIntent query change: %v", err)
	}
	if changed.SessionID == session.ID {
		t.Fatalf("query change reused old session %s", session.ID)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationCancelled {
		t.Fatalf("old session state = %v, %v; want cancelled", state, err)
	}

	if err := r.ChooseIntent(changed.SessionID, "intent-c", at.Add(2*time.Minute)); err != nil {
		t.Fatalf("ChooseIntent: %v", err)
	}
	if pinned, ok, err := r.PinnedIntent("device-2", at.Add(3*time.Minute)); err != nil || ok || pinned != "" {
		t.Fatalf("device-2 pin = %q/%v, %v; want none", pinned, ok, err)
	}
}

func TestExpiredSessionRejectsChoiceAndWritesNoPin(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	at := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	candidates := []impl.IntentCandidate{
		chainCandidate("intent-a", 0.90, "cat-a"),
		chainCandidate("intent-b", 0.87, "cat-b"),
	}
	session, err := r.OpenClarification("device-1", "late choice", candidates, at)
	if err != nil {
		t.Fatalf("OpenClarification: %v", err)
	}
	if err := r.ChooseIntent(session.ID, "intent-b", at.Add(impl.ClarificationTTLMinutes*time.Minute)); !errors.Is(err, impl.ErrClarificationTimeout) {
		t.Fatalf("ChooseIntent at expiry error = %v, want ErrClarificationTimeout", err)
	}
	if state, err := r.SessionState(session.ID); err != nil || state != impl.ClarificationTimedOut {
		t.Fatalf("session state = %v, %v; want timed out", state, err)
	}
	if _, ok, err := r.PinnedIntent("device-1", at.Add(impl.ClarificationTTLMinutes*time.Minute)); err != nil || ok {
		t.Fatalf("pin after timeout = %v, %v; want none", ok, err)
	}
}

func TestConcurrentResolveIsIdempotent(t *testing.T) {
	r := impl.NewRecommendIntentClarification()
	at := time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC)
	candidates := []impl.IntentCandidate{
		chainCandidate("intent-a", 0.90, "cat-a"),
		chainCandidate("intent-b", 0.87, "cat-b"),
	}

	const callers = 24
	results := make(chan impl.IntentResult, callers)
	errors := make(chan error, callers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer wg.Done()
			<-start
			result, err := r.ResolveIntent("device-1", "concurrent query", candidates, at)
			if err != nil {
				errors <- err
				return
			}
			results <- result
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	close(errors)

	if err := <-errors; err != nil {
		t.Fatalf("concurrent ResolveIntent: %v", err)
	}
	sessionID := ""
	for result := range results {
		if result.Decision != impl.DecisionClarify {
			t.Fatalf("concurrent result = %+v, want clarification", result)
		}
		if sessionID == "" {
			sessionID = result.SessionID
		}
		if result.SessionID != sessionID {
			t.Fatalf("concurrent session IDs = %s and %s, want one session", sessionID, result.SessionID)
		}
	}
}
