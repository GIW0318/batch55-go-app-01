package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-04"
)

var expansionBase = time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC)

func newExpansionStore(t *testing.T) *impl.SuccessExpansionEligibility {
	t.Helper()
	return impl.NewSuccessExpansionEligibility()
}

func mustEvaluate(t *testing.T, s *impl.SuccessExpansionEligibility, accountID, productID string, usage, seats, adoption float64) impl.EligibilitySnapshot {
	t.Helper()
	snapshot, err := s.Evaluate(accountID, productID, usage, seats, adoption, expansionBase)
	if err != nil {
		t.Fatalf("Evaluate(%q, %q): %v", accountID, productID, err)
	}
	return snapshot
}

func mustCreateRecommendation(t *testing.T, s *impl.SuccessExpansionEligibility, accountID, productID string, quantity int) string {
	t.Helper()
	id, err := s.CreateRecommendation(accountID, productID, quantity, expansionBase)
	if err != nil {
		t.Fatalf("CreateRecommendation(%q, %q): %v", accountID, productID, err)
	}
	return id
}

func TestEvaluateAllThreePass(t *testing.T) {
	s := newExpansionStore(t)
	snapshot := mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	if snapshot.Level != impl.EligibilityEligible {
		t.Fatalf("level = %q, want %q", snapshot.Level, impl.EligibilityEligible)
	}
	if snapshot.Usage != 0.80 || snapshot.SeatUtilization != 0.90 || snapshot.FeatureAdoption != 0.70 {
		t.Fatalf("snapshot values = %+v, want 0.80 / 0.90 / 0.70", snapshot)
	}
	if !snapshot.FrozenAt.Equal(expansionBase) {
		t.Fatalf("frozen at = %v, want %v", snapshot.FrozenAt, expansionBase)
	}
	stored, err := s.EligibilityFor("A-1", "P-1")
	if err != nil {
		t.Fatalf("EligibilityFor: %v", err)
	}
	if stored.Usage != 0.80 || stored.Level != impl.EligibilityEligible {
		t.Fatalf("stored snapshot = %+v, want latest eligible evaluation", stored)
	}
}

func TestEvaluateTwoPassNotRecommendable(t *testing.T) {
	s := newExpansionStore(t)
	snapshot := mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.30)
	if snapshot.Level != impl.EligibilityIneligible {
		t.Fatalf("level = %q, want %q", snapshot.Level, impl.EligibilityIneligible)
	}
	if _, err := s.CreateRecommendation("A-1", "P-1", 10, expansionBase); !errors.Is(err, impl.ErrNotEligible) {
		t.Fatalf("CreateRecommendation err = %v, want ErrNotEligible", err)
	}
}

func TestCreateRequiresEvaluation(t *testing.T) {
	s := newExpansionStore(t)
	if _, err := s.CreateRecommendation("A-1", "P-1", 10, expansionBase); !errors.Is(err, impl.ErrNoEligibility) {
		t.Fatalf("CreateRecommendation without evaluation err = %v, want ErrNoEligibility", err)
	}
}

func TestCreateFreezesSnapshot(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	recommendationID := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	if _, err := s.Evaluate("A-1", "P-1", 0.61, 0.71, 0.51, expansionBase.Add(24*time.Hour)); err != nil {
		t.Fatalf("second Evaluate: %v", err)
	}
	basis, err := s.ExplainBasis(recommendationID)
	if err != nil {
		t.Fatalf("ExplainBasis: %v", err)
	}
	if basis.Usage != 0.80 || basis.SeatUtilization != 0.90 || basis.FeatureAdoption != 0.70 {
		t.Fatalf("basis = %+v, want frozen 0.80 / 0.90 / 0.70", basis)
	}
	if !basis.FrozenAt.Equal(expansionBase) {
		t.Fatalf("basis frozen at = %v, want %v", basis.FrozenAt, expansionBase)
	}
}

func TestCreateOnlyOneActivePerAccountProduct(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	first := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	if _, err := s.CreateRecommendation("A-1", "P-1", 20, expansionBase); !errors.Is(err, impl.ErrRecommendationExists) {
		t.Fatalf("second CreateRecommendation err = %v, want ErrRecommendationExists", err)
	}
	active, ok := s.ActiveRecommendation("A-1", "P-1")
	if !ok || active != first {
		t.Fatalf("active = %q, %v, want %q", active, ok, first)
	}
}

func TestCreateDifferentProductAllowed(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	first := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	mustEvaluate(t, s, "A-1", "P-2", 0.75, 0.85, 0.65)
	second := mustCreateRecommendation(t, s, "A-1", "P-2", 15)
	if first == second {
		t.Fatalf("recommendation ids for different products are equal: %q", first)
	}
	if id, ok := s.ActiveRecommendation("A-1", "P-2"); !ok || id != second {
		t.Fatalf("P-2 active = %q, %v, want %q", id, ok, second)
	}
}

func TestInvalidEligibilityInputs(t *testing.T) {
	s := newExpansionStore(t)
	if _, err := s.Evaluate("", "P-1", 0.8, 0.8, 0.8, expansionBase); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty account err = %v, want ErrInvalidArgument", err)
	}
	if _, err := s.Evaluate("A-1", "P-1", -0.01, 0.8, 0.8, expansionBase); !errors.Is(err, impl.ErrInvalidEligibilityInput) {
		t.Fatalf("negative usage err = %v, want ErrInvalidEligibilityInput", err)
	}
	if _, err := s.Evaluate("A-1", "P-1", 0.8, 1.01, 0.8, expansionBase); !errors.Is(err, impl.ErrInvalidEligibilityInput) {
		t.Fatalf("seat utilization above one err = %v, want ErrInvalidEligibilityInput", err)
	}
	if _, err := s.Evaluate("A-1", "P-1", 0.8, 0.8, 1.5, expansionBase); !errors.Is(err, impl.ErrInvalidEligibilityInput) {
		t.Fatalf("feature adoption above one err = %v, want ErrInvalidEligibilityInput", err)
	}
}

func TestAcceptCreatesQuote(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	recommendationID := mustCreateRecommendation(t, s, "A-1", "P-1", 25)
	acceptAt := expansionBase.Add(48 * time.Hour)
	quote, err := s.Accept(recommendationID, acceptAt)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if quote.ID == "" || quote.RecommendationID != recommendationID {
		t.Fatalf("quote = %+v, want id and recommendation %q", quote, recommendationID)
	}
	if quote.AccountID != "A-1" || quote.ProductID != "P-1" || quote.Quantity != 25 {
		t.Fatalf("quote = %+v, want account A-1 product P-1 qty 25", quote)
	}
	status, err := s.RecommendationStatus(recommendationID)
	if err != nil {
		t.Fatalf("RecommendationStatus: %v", err)
	}
	if status != impl.RecommendationAccepted {
		t.Fatalf("status = %q, want %q", status, impl.RecommendationAccepted)
	}
	if stored, ok := s.QuoteFor(recommendationID); !ok || stored.ID != quote.ID {
		t.Fatalf("QuoteFor = %+v, %v, want quote %q", stored, ok, quote.ID)
	}
	if _, ok := s.ActiveRecommendation("A-1", "P-1"); ok {
		t.Fatalf("accepted recommendation must not remain active")
	}
}

func TestAcceptUnknownRecommendation(t *testing.T) {
	s := newExpansionStore(t)
	if _, err := s.Accept("REC-missing", expansionBase); !errors.Is(err, impl.ErrRecommendationNotFound) {
		t.Fatalf("Accept unknown err = %v, want ErrRecommendationNotFound", err)
	}
}

func TestWithdrawUnacceptedOnly(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	recommendationID := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	if err := s.Withdraw(recommendationID, expansionBase.Add(time.Hour)); err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	status, err := s.RecommendationStatus(recommendationID)
	if err != nil {
		t.Fatalf("RecommendationStatus: %v", err)
	}
	if status != impl.RecommendationWithdrawn {
		t.Fatalf("status = %q, want %q", status, impl.RecommendationWithdrawn)
	}
	if _, ok := s.ActiveRecommendation("A-1", "P-1"); ok {
		t.Fatalf("withdrawn recommendation must not remain active")
	}
	if err := s.Withdraw(recommendationID, expansionBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrInvalidStatus) {
		t.Fatalf("second Withdraw err = %v, want ErrInvalidStatus", err)
	}
}

func TestWithdrawAcceptedRejected(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	recommendationID := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	quote, err := s.Accept(recommendationID, expansionBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if err := s.Withdraw(recommendationID, expansionBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrAlreadyAccepted) {
		t.Fatalf("Withdraw accepted err = %v, want ErrAlreadyAccepted", err)
	}
	status, err := s.RecommendationStatus(recommendationID)
	if err != nil {
		t.Fatalf("RecommendationStatus: %v", err)
	}
	if status != impl.RecommendationAccepted {
		t.Fatalf("status = %q, want accepted retained", status)
	}
	if _, ok := s.QuoteFor(recommendationID); !ok {
		t.Fatalf("quote for %q disappeared after rejected withdrawal", quote.ID)
	}
}

func TestAcceptAfterValidityRejected(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	recommendationID := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	afterExpiry := expansionBase.Add(15 * 24 * time.Hour)
	if _, err := s.Accept(recommendationID, afterExpiry); !errors.Is(err, impl.ErrRecommendationExpired) {
		t.Fatalf("Accept after validity err = %v, want ErrRecommendationExpired", err)
	}
	status, err := s.RecommendationStatus(recommendationID)
	if err != nil {
		t.Fatalf("RecommendationStatus: %v", err)
	}
	if status != impl.RecommendationExpired {
		t.Fatalf("status = %q, want expired", status)
	}
	if _, ok := s.ActiveRecommendation("A-1", "P-1"); ok {
		t.Fatalf("expired recommendation must not remain active")
	}
}

func TestExpireDueMarksRecommendations(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	first := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	mustEvaluate(t, s, "A-1", "P-2", 0.80, 0.90, 0.70)
	second := mustCreateRecommendation(t, s, "A-1", "P-2", 20)
	expired, err := s.ExpireDue(expansionBase.Add(15 * 24 * time.Hour))
	if err != nil {
		t.Fatalf("ExpireDue: %v", err)
	}
	sort.Strings(expired)
	want := []string{first, second}
	sort.Strings(want)
	if len(expired) != 2 || expired[0] != want[0] || expired[1] != want[1] {
		t.Fatalf("expired = %v, want %v", expired, want)
	}
	for _, id := range expired {
		status, err := s.RecommendationStatus(id)
		if err != nil {
			t.Fatalf("RecommendationStatus(%q): %v", id, err)
		}
		if status != impl.RecommendationExpired {
			t.Fatalf("status for %q = %q, want expired", id, status)
		}
	}
	if _, ok := s.ActiveRecommendation("A-1", "P-1"); ok {
		t.Fatalf("P-1 recommendation must not be active after expiry")
	}
	if _, ok := s.ActiveRecommendation("A-1", "P-2"); ok {
		t.Fatalf("P-2 recommendation must not be active after expiry")
	}
}

func TestPerRecommendationWithdrawalNotAccountWide(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	first := mustCreateRecommendation(t, s, "A-1", "P-1", 10)
	mustEvaluate(t, s, "A-1", "P-2", 0.80, 0.90, 0.70)
	second := mustCreateRecommendation(t, s, "A-1", "P-2", 20)
	if err := s.Withdraw(first, expansionBase.Add(time.Hour)); err != nil {
		t.Fatalf("Withdraw first: %v", err)
	}
	firstStatus, err := s.RecommendationStatus(first)
	if err != nil {
		t.Fatalf("first status: %v", err)
	}
	if firstStatus != impl.RecommendationWithdrawn {
		t.Fatalf("first status = %q, want withdrawn", firstStatus)
	}
	secondStatus, err := s.RecommendationStatus(second)
	if err != nil {
		t.Fatalf("second status: %v", err)
	}
	if secondStatus != impl.RecommendationRecommendable {
		t.Fatalf("second status = %q, want recommendable", secondStatus)
	}
	if id, ok := s.ActiveRecommendation("A-1", "P-2"); !ok || id != second {
		t.Fatalf("P-2 active = %q, %v, want %q", id, ok, second)
	}
	acceptedQuote, err := s.Accept(second, expansionBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Accept second: %v", err)
	}
	if acceptedQuote.RecommendationID != second || acceptedQuote.ID == "" {
		t.Fatalf("quote = %+v, want quote for %q", acceptedQuote, second)
	}
	mustEvaluate(t, s, "A-1", "P-keep", 0.80, 0.90, 0.70)
	kept := mustCreateRecommendation(t, s, "A-1", "P-keep", 5)
	noopWithdrawn, err := s.ExpireEligibility("A-1", "P-keep", 0.80, 0.90, 0.70, expansionBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ExpireEligibility with intact floors: %v", err)
	}
	if len(noopWithdrawn) != 0 {
		t.Fatalf("ExpireEligibility with intact floors withdrew %v, want none", noopWithdrawn)
	}
	keptStatus, err := s.RecommendationStatus(kept)
	if err != nil {
		t.Fatalf("kept status after intact ExpireEligibility: %v", err)
	}
	if keptStatus != impl.RecommendationRecommendable {
		t.Fatalf("kept status after intact ExpireEligibility = %q, want %q", keptStatus, impl.RecommendationRecommendable)
	}
	if id, ok := s.ActiveRecommendation("A-1", "P-keep"); !ok || id != kept {
		t.Fatalf("P-keep active after intact ExpireEligibility = %q, %v, want %q", id, ok, kept)
	}
	dropCases := []struct {
		name     string
		usage    float64
		seats    float64
		adoption float64
	}{
		{"usage below floor", 0.59, 0.90, 0.90},
		{"seat utilization below floor", 0.90, 0.69, 0.90},
		{"feature adoption below floor", 0.90, 0.90, 0.49},
	}
	for i, tc := range dropCases {
		productID := fmt.Sprintf("P-drop-%d", i+1)
		mustEvaluate(t, s, "A-1", productID, 0.80, 0.90, 0.70)
		unacceptedID := mustCreateRecommendation(t, s, "A-1", productID, 20)
		withdrawn, err := s.ExpireEligibility("A-1", productID, tc.usage, tc.seats, tc.adoption, expansionBase.Add(3*time.Hour))
		if err != nil {
			t.Fatalf("%s: ExpireEligibility: %v", tc.name, err)
		}
		if len(withdrawn) != 1 || withdrawn[0] != unacceptedID {
			t.Fatalf("%s: withdrawn = %v, want [%s]", tc.name, withdrawn, unacceptedID)
		}
		status, err := s.RecommendationStatus(unacceptedID)
		if err != nil {
			t.Fatalf("%s: unaccepted status: %v", tc.name, err)
		}
		if status != impl.RecommendationWithdrawn {
			t.Fatalf("%s: unaccepted status = %q, want %q", tc.name, status, impl.RecommendationWithdrawn)
		}
		if _, ok := s.ActiveRecommendation("A-1", productID); ok {
			t.Fatalf("%s: withdrawn recommendation must not remain active", tc.name)
		}
	}
	status, err := s.RecommendationStatus(kept)
	if err != nil {
		t.Fatalf("kept status: %v", err)
	}
	if status != impl.RecommendationRecommendable {
		t.Fatalf("kept status = %q, want untouched recommendable", status)
	}
	if id, ok := s.ActiveRecommendation("A-1", "P-keep"); !ok || id != kept {
		t.Fatalf("P-keep active = %q, %v, want %q", id, ok, kept)
	}
	if storedQuote, ok := s.QuoteFor(second); !ok || storedQuote.ID != acceptedQuote.ID {
		t.Fatalf("P-2 accepted quote = %+v, %v, want %q retained", storedQuote, ok, acceptedQuote.ID)
	}
}

func TestConcurrentCreateSingleWinner(t *testing.T) {
	s := newExpansionStore(t)
	mustEvaluate(t, s, "A-1", "P-1", 0.80, 0.90, 0.70)
	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	var successes []string
	failures := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := s.CreateRecommendation("A-1", "P-1", 10, expansionBase)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes = append(successes, id)
				return
			}
			if errors.Is(err, impl.ErrRecommendationExists) {
				failures++
				return
			}
			t.Errorf("unexpected CreateRecommendation error: %v", err)
		}()
	}
	wg.Wait()
	if len(successes) != 1 || failures != workers-1 {
		t.Fatalf("successes = %v, duplicate failures = %d, want 1 and %d", successes, failures, workers-1)
	}
	if id, ok := s.ActiveRecommendation("A-1", "P-1"); !ok || id != successes[0] {
		t.Fatalf("active = %q, %v, want %q", id, ok, successes[0])
	}
}
