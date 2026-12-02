package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-04"
)

var extraExpansionBase = time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC)

func TestExtraRecoveryRequiresNewSnapshot(t *testing.T) {
	s := impl.NewSuccessExpansionEligibility()

	firstSnapshot, err := s.Evaluate("A-1", "P-1", 0.80, 0.90, 0.70, extraExpansionBase)
	if err != nil {
		t.Fatalf("first Evaluate: %v", err)
	}
	firstID, err := s.CreateRecommendation("A-1", "P-1", 10, extraExpansionBase)
	if err != nil {
		t.Fatalf("first CreateRecommendation: %v", err)
	}

	dropAt := extraExpansionBase.Add(7 * 24 * time.Hour)
	withdrawn, err := s.ExpireEligibility("A-1", "P-1", 0.59, 0.69, 0.49, dropAt)
	if err != nil {
		t.Fatalf("ExpireEligibility drop: %v", err)
	}
	if len(withdrawn) != 1 || withdrawn[0] != firstID {
		t.Fatalf("withdrawn = %v, want [%s]", withdrawn, firstID)
	}

	latest, err := s.EligibilityFor("A-1", "P-1")
	if err != nil {
		t.Fatalf("EligibilityFor after drop: %v", err)
	}
	if latest.Level != impl.EligibilityMarginal {
		t.Fatalf("latest level = %q, want marginal", latest.Level)
	}
	if _, err := s.CreateRecommendation("A-1", "P-1", 10, dropAt.Add(time.Hour)); !errors.Is(err, impl.ErrNotEligible) {
		t.Fatalf("Create after drop err = %v, want ErrNotEligible", err)
	}

	recoveryAt := extraExpansionBase.Add(10 * 24 * time.Hour)
	recoverySnapshot, err := s.Evaluate("A-1", "P-1", 0.81, 0.91, 0.71, recoveryAt)
	if err != nil {
		t.Fatalf("recovery Evaluate: %v", err)
	}
	if recoverySnapshot.Level != impl.EligibilityEligible {
		t.Fatalf("recovery level = %q, want eligible", recoverySnapshot.Level)
	}

	secondID, err := s.CreateRecommendation("A-1", "P-1", 12, recoveryAt)
	if err != nil {
		t.Fatalf("recovery CreateRecommendation: %v", err)
	}
	if secondID == firstID {
		t.Fatalf("recovery reused recommendation ID %q", firstID)
	}

	firstBasis, err := s.ExplainBasis(firstID)
	if err != nil {
		t.Fatalf("ExplainBasis first: %v", err)
	}
	if firstBasis != firstSnapshot {
		t.Fatalf("frozen first basis = %+v, want %+v", firstBasis, firstSnapshot)
	}
	secondBasis, err := s.ExplainBasis(secondID)
	if err != nil {
		t.Fatalf("ExplainBasis second: %v", err)
	}
	if secondBasis.Usage != 0.81 || secondBasis.SeatUtilization != 0.91 || secondBasis.FeatureAdoption != 0.71 {
		t.Fatalf("second basis = %+v, want recovery values", secondBasis)
	}
	if !secondBasis.FrozenAt.Equal(recoveryAt) {
		t.Fatalf("second basis FrozenAt = %v, want %v", secondBasis.FrozenAt, recoveryAt)
	}

	if activeID, ok := s.ActiveRecommendation("A-1", "P-1"); !ok || activeID != secondID {
		t.Fatalf("active = %q, %v, want %q", activeID, ok, secondID)
	}
	firstStatus, err := s.RecommendationStatus(firstID)
	if err != nil {
		t.Fatalf("first status: %v", err)
	}
	if firstStatus != impl.RecommendationWithdrawn {
		t.Fatalf("first status = %q, want withdrawn", firstStatus)
	}
}

func TestExtraQuoteChainSurvivesEligibilityDropAndWithdrawRejection(t *testing.T) {
	s := impl.NewSuccessExpansionEligibility()
	if _, err := s.Evaluate("A-1", "P-1", 0.80, 0.90, 0.70, extraExpansionBase); err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	recommendationID, err := s.CreateRecommendation("A-1", "P-1", 7, extraExpansionBase)
	if err != nil {
		t.Fatalf("CreateRecommendation: %v", err)
	}

	acceptAt := extraExpansionBase.Add(2 * time.Hour)
	quote, err := s.Accept(recommendationID, acceptAt)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}

	info, err := s.RecommendationInfo(recommendationID)
	if err != nil {
		t.Fatalf("RecommendationInfo: %v", err)
	}
	if info.ID != recommendationID || info.QuoteID != quote.ID || info.Status != impl.RecommendationAccepted {
		t.Fatalf("info = %+v, want accepted recommendation with quote %q", info, quote.ID)
	}
	storedQuote, ok := s.QuoteFor(recommendationID)
	if !ok || storedQuote != quote {
		t.Fatalf("QuoteFor = %+v, %v, want %+v", storedQuote, ok, quote)
	}
	if quote.RecommendationID != recommendationID || quote.AccountID != "A-1" || quote.ProductID != "P-1" || quote.Quantity != 7 {
		t.Fatalf("quote links = %+v", quote)
	}
	basis, err := s.ExplainBasis(recommendationID)
	if err != nil {
		t.Fatalf("ExplainBasis: %v", err)
	}
	if basis.Usage != 0.80 || basis.SeatUtilization != 0.90 || basis.FeatureAdoption != 0.70 {
		t.Fatalf("quote chain basis = %+v, want original frozen values", basis)
	}

	dropped, err := s.ExpireEligibility("A-1", "P-1", 0.01, 0.01, 0.01, acceptAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("ExpireEligibility after acceptance: %v", err)
	}
	if len(dropped) != 0 {
		t.Fatalf("ExpireEligibility withdrew accepted chain: %v", dropped)
	}
	if storedQuote, ok := s.QuoteFor(recommendationID); !ok || storedQuote.ID != quote.ID {
		t.Fatalf("quote changed after eligibility drop: %+v, %v", storedQuote, ok)
	}
	if err := s.Withdraw(recommendationID, acceptAt.Add(2*time.Hour)); !errors.Is(err, impl.ErrAlreadyAccepted) {
		t.Fatalf("Withdraw accepted err = %v, want ErrAlreadyAccepted", err)
	}
	status, err := s.RecommendationStatus(recommendationID)
	if err != nil {
		t.Fatalf("status after rejected withdraw: %v", err)
	}
	if status != impl.RecommendationAccepted {
		t.Fatalf("status = %q, want accepted", status)
	}
}

func TestExtraExpireDueProcessesOnlyDueUnaccepted(t *testing.T) {
	s := impl.NewSuccessExpansionEligibility()

	if _, err := s.Evaluate("A-1", "P-1", 0.80, 0.90, 0.70, extraExpansionBase); err != nil {
		t.Fatalf("Evaluate P-1: %v", err)
	}
	acceptedID, err := s.CreateRecommendation("A-1", "P-1", 1, extraExpansionBase)
	if err != nil {
		t.Fatalf("Create P-1: %v", err)
	}
	if _, err := s.Accept(acceptedID, extraExpansionBase.Add(time.Hour)); err != nil {
		t.Fatalf("Accept P-1: %v", err)
	}

	if _, err := s.Evaluate("A-1", "P-2", 0.80, 0.90, 0.70, extraExpansionBase); err != nil {
		t.Fatalf("Evaluate P-2: %v", err)
	}
	dueID, err := s.CreateRecommendation("A-1", "P-2", 2, extraExpansionBase)
	if err != nil {
		t.Fatalf("Create P-2: %v", err)
	}

	now := extraExpansionBase.Add(15 * 24 * time.Hour)
	expired, err := s.ExpireDue(now)
	if err != nil {
		t.Fatalf("ExpireDue: %v", err)
	}
	if len(expired) != 1 || expired[0] != dueID {
		t.Fatalf("expired = %v, want [%s]", expired, dueID)
	}

	dueStatus, err := s.RecommendationStatus(dueID)
	if err != nil {
		t.Fatalf("due status: %v", err)
	}
	if dueStatus != impl.RecommendationExpired {
		t.Fatalf("due status = %q, want expired", dueStatus)
	}
	acceptedStatus, err := s.RecommendationStatus(acceptedID)
	if err != nil {
		t.Fatalf("accepted status: %v", err)
	}
	if acceptedStatus != impl.RecommendationAccepted {
		t.Fatalf("accepted status = %q, want accepted", acceptedStatus)
	}
	if _, ok := s.QuoteFor(acceptedID); !ok {
		t.Fatal("accepted quote missing after ExpireDue")
	}

	secondRun, err := s.ExpireDue(now.Add(time.Hour))
	if err != nil {
		t.Fatalf("second ExpireDue: %v", err)
	}
	if len(secondRun) != 0 {
		t.Fatalf("second ExpireDue returned %v, want none", secondRun)
	}
}

func TestExtraValidityWindowAndQuantityValidation(t *testing.T) {
	s := impl.NewSuccessExpansionEligibility()
	if _, err := s.Evaluate("A-1", "P-1", 0.80, 0.90, 0.70, extraExpansionBase); err != nil {
		t.Fatalf("Evaluate P-1: %v", err)
	}
	withinID, err := s.CreateRecommendation("A-1", "P-1", 3, extraExpansionBase)
	if err != nil {
		t.Fatalf("Create P-1: %v", err)
	}
	beforeExpiry := extraExpansionBase.Add(14*24*time.Hour - time.Second)
	if _, err := s.Accept(withinID, beforeExpiry); err != nil {
		t.Fatalf("Accept one second before expiry: %v", err)
	}

	if _, err := s.Evaluate("A-1", "P-2", 0.80, 0.90, 0.70, extraExpansionBase); err != nil {
		t.Fatalf("Evaluate P-2: %v", err)
	}
	lateID, err := s.CreateRecommendation("A-1", "P-2", 3, extraExpansionBase)
	if err != nil {
		t.Fatalf("Create P-2: %v", err)
	}
	afterExpiry := extraExpansionBase.Add(14*24*time.Hour + time.Second)
	if _, err := s.Accept(lateID, afterExpiry); !errors.Is(err, impl.ErrRecommendationExpired) {
		t.Fatalf("Accept after expiry err = %v, want ErrRecommendationExpired", err)
	}
	status, err := s.RecommendationStatus(lateID)
	if err != nil {
		t.Fatalf("late status: %v", err)
	}
	if status != impl.RecommendationExpired {
		t.Fatalf("late status = %q, want expired", status)
	}

	for _, quantity := range []int{0, -1} {
		if _, err := s.CreateRecommendation("A-1", "P-3", quantity, extraExpansionBase); !errors.Is(err, impl.ErrInvalidQuantity) {
			t.Fatalf("Create quantity %d err = %v, want ErrInvalidQuantity", quantity, err)
		}
	}
}

func TestExtraEvaluateReturnsIndependentSnapshotValue(t *testing.T) {
	s := impl.NewSuccessExpansionEligibility()
	snapshot, err := s.Evaluate("A-1", "P-1", 0.80, 0.90, 0.70, extraExpansionBase)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}
	snapshot.Usage = 0.01
	snapshot.Level = impl.EligibilityIneligible

	stored, err := s.EligibilityFor("A-1", "P-1")
	if err != nil {
		t.Fatalf("EligibilityFor: %v", err)
	}
	if stored.Usage != 0.80 || stored.Level != impl.EligibilityEligible {
		t.Fatalf("stored snapshot mutated through return value: %+v", stored)
	}
}
