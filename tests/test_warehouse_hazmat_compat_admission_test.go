package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-04"
)

var warehouseNow = time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

func newWarehouse() *impl.WarehouseHazmatCompatAdmission {
	w := impl.NewWarehouseHazmatCompatAdmission(impl.WarehouseConfig{MaxItemsPerLocation: 32})
	w.SetNow(warehouseNow)
	return w
}

func addWarehouseCategory(t *testing.T, w *impl.WarehouseHazmatCompatAdmission, code string) {
	t.Helper()
	if _, err := w.RegisterCategory(code, []string{code}); err != nil {
		t.Fatalf("RegisterCategory(%q) failed: %v", code, err)
	}
}

func addWarehouseLocation(t *testing.T, w *impl.WarehouseHazmatCompatAdmission, locationID string, allowed []string, maxVolume, maxWeight int) {
	t.Helper()
	if _, err := w.RegisterLocation(impl.LocationSpec{
		LocationID:        locationID,
		AllowedCategories: allowed,
		MaxVolume:         maxVolume,
		MaxWeight:         maxWeight,
	}); err != nil {
		t.Fatalf("RegisterLocation(%q) failed: %v", locationID, err)
	}
}

func placementRequest(requestID, locationID, itemID string, categories []string, volume, weight int) impl.PlacementRequest {
	return impl.PlacementRequest{
		RequestID:  requestID,
		LocationID: locationID,
		ItemID:     itemID,
		Categories: categories,
		Volume:     volume,
		Weight:     weight,
	}
}

func submitWarehousePlacement(t *testing.T, w *impl.WarehouseHazmatCompatAdmission, req impl.PlacementRequest) impl.PlacementDecision {
	t.Helper()
	decision, err := w.SubmitPlacement(req)
	if err != nil {
		t.Fatalf("SubmitPlacement(%q) failed: %v", req.RequestID, err)
	}
	return decision
}

func warehouseCapacity(t *testing.T, w *impl.WarehouseHazmatCompatAdmission, locationID string) impl.CapacityView {
	t.Helper()
	view, err := w.QueryCapacity(locationID)
	if err != nil {
		t.Fatalf("QueryCapacity(%q) failed: %v", locationID, err)
	}
	return view
}

func TestRegisterCategoryAndLocationValidation(t *testing.T) {
	w := newWarehouse()

	if _, err := w.RegisterCategory("  ", nil); !errors.Is(err, impl.ErrInvalidCategory) {
		t.Fatalf("blank category error = %v, want ErrInvalidCategory", err)
	}
	category, err := w.RegisterCategory("oxidizer", []string{"oxidizer", "inorganic"})
	if err != nil {
		t.Fatalf("RegisterCategory(oxidizer) failed: %v", err)
	}
	if category.Code != "oxidizer" || len(category.Labels) != 2 {
		t.Fatalf("registered category = %+v, want oxidizer with two labels", category)
	}
	if _, err := w.RegisterCategory("oxidizer", nil); !errors.Is(err, impl.ErrCategoryExists) {
		t.Fatalf("duplicate category error = %v, want ErrCategoryExists", err)
	}

	addWarehouseLocation(t, w, "loc-1", []string{"oxidizer"}, 10, 10)
	if _, err := w.RegisterLocation(impl.LocationSpec{LocationID: "  ", MaxVolume: 10, MaxWeight: 10}); !errors.Is(err, impl.ErrInvalidLocation) {
		t.Fatalf("blank location error = %v, want ErrInvalidLocation", err)
	}
	if _, err := w.RegisterLocation(impl.LocationSpec{LocationID: "loc-2", MaxVolume: 0, MaxWeight: 10}); !errors.Is(err, impl.ErrInvalidLocation) {
		t.Fatalf("zero volume capacity error = %v, want ErrInvalidLocation", err)
	}
	if _, err := w.RegisterLocation(impl.LocationSpec{LocationID: "loc-2", MaxVolume: 10, MaxWeight: 10, AllowedCategories: []string{"unknown"}}); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("unknown allowed category error = %v, want ErrCategoryNotFound", err)
	}
	if _, err := w.RegisterLocation(impl.LocationSpec{LocationID: "loc-1", MaxVolume: 10, MaxWeight: 10}); !errors.Is(err, impl.ErrLocationExists) {
		t.Fatalf("duplicate location error = %v, want ErrLocationExists", err)
	}
}

func TestLocationCapacityViewInitial(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", []string{"oxidizer"}, 10, 20)

	location, ok := w.QueryLocation("loc-1")
	if !ok {
		t.Fatal("QueryLocation(loc-1) not found")
	}
	if location.State != impl.LocationNormal || location.MaxVolume != 10 || location.MaxWeight != 20 {
		t.Fatalf("location = %+v, want normal with 10 volume and 20 weight", location)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 0 || view.UsedWeight != 0 || view.FreeVolume != 10 || view.FreeWeight != 20 {
		t.Fatalf("initial capacity = %+v, want full free capacity", view)
	}
	if len(view.Categories) != 0 {
		t.Fatalf("initial categories = %v, want empty", view.Categories)
	}
	if _, err := w.QueryCapacity("loc-missing"); !errors.Is(err, impl.ErrLocationNotFound) {
		t.Fatalf("unknown location capacity error = %v, want ErrLocationNotFound", err)
	}
	if _, ok := w.QueryLocation("loc-missing"); ok {
		t.Fatal("QueryLocation(loc-missing) unexpectedly found")
	}
}

func TestCompatMatrixSymmetricAndDefault(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "inert")
	addWarehouseCategory(t, w, "flammable")

	if !w.IsCompatible("oxidizer", "oxidizer") {
		t.Fatal("same category must be compatible")
	}
	if w.IsCompatible("oxidizer", "flammable") {
		t.Fatal("unregistered different categories must default to incompatible")
	}
	if err := w.SetCompatRule("oxidizer", "flammable", false); err != nil {
		t.Fatalf("SetCompatRule failed: %v", err)
	}
	if w.IsCompatible("oxidizer", "flammable") || w.IsCompatible("flammable", "oxidizer") {
		t.Fatal("explicit incompatible rule must hold in both directions")
	}
	if err := w.SetCompatRule("inert", "flammable", true); err != nil {
		t.Fatalf("SetCompatRule(inert, flammable) failed: %v", err)
	}
	if !w.IsCompatible("inert", "flammable") || !w.IsCompatible("flammable", "inert") {
		t.Fatal("explicit compatible rule must hold in both directions")
	}
	if err := w.SetCompatRule("  ", "inert", true); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("blank rule error = %v, want ErrInvalidRule", err)
	}
	if err := w.SetCompatRule("inert", "inert", true); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("self rule error = %v, want ErrInvalidRule", err)
	}
}

func TestAdmitCompatibleIntoEmptyLocation(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)

	decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 4, 3))
	if !decision.Admitted || decision.Code != impl.AdmissionAccepted {
		t.Fatalf("admission decision = %+v, want admitted", decision)
	}
	if decision.UsedVolume != 4 || decision.UsedWeight != 3 {
		t.Fatalf("decision usage = %d/%d, want 4/3", decision.UsedVolume, decision.UsedWeight)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 4 || view.UsedWeight != 3 || view.FreeVolume != 6 || view.FreeWeight != 7 {
		t.Fatalf("capacity after admission = %+v, want 4/3 used and 6/7 free", view)
	}
	if len(view.Categories) != 1 || view.Categories[0] != "oxidizer" {
		t.Fatalf("categories after admission = %v, want [oxidizer]", view.Categories)
	}

	if _, err := w.SubmitPlacement(placementRequest("req-1", "loc-1", "item-2", []string{"oxidizer"}, 1, 1)); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate placement request error = %v, want ErrRequestExists", err)
	}
}

func TestRejectIncompatibleAgainstExisting(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "flammable")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)
	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 2, 2)); !decision.Admitted {
		t.Fatalf("first placement not admitted: %+v", decision)
	}

	decision := submitWarehousePlacement(t, w, placementRequest("req-2", "loc-1", "item-2", []string{"flammable"}, 2, 2))
	if decision.Admitted || decision.Code != impl.RejectIncompatible {
		t.Fatalf("incompatible decision = %+v, want rejected as incompatible", decision)
	}
	if decision.ConflictingCategory != "oxidizer" {
		t.Fatalf("conflicting category = %q, want oxidizer", decision.ConflictingCategory)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 2 || view.UsedWeight != 2 {
		t.Fatalf("capacity after rejection = %+v, want unchanged 2/2", view)
	}
}

func TestRejectByFullCategorySetNotLatest(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "inert")
	addWarehouseCategory(t, w, "flammable")
	if err := w.SetCompatRule("oxidizer", "inert", true); err != nil {
		t.Fatalf("SetCompatRule(oxidizer, inert) failed: %v", err)
	}
	if err := w.SetCompatRule("inert", "flammable", true); err != nil {
		t.Fatalf("SetCompatRule(inert, flammable) failed: %v", err)
	}
	if err := w.SetCompatRule("oxidizer", "flammable", false); err != nil {
		t.Fatalf("SetCompatRule(oxidizer, flammable) failed: %v", err)
	}
	addWarehouseLocation(t, w, "loc-1", nil, 20, 20)

	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 2, 2)); !decision.Admitted {
		t.Fatalf("oxidizer placement not admitted: %+v", decision)
	}
	if decision := submitWarehousePlacement(t, w, placementRequest("req-2", "loc-1", "item-2", []string{"inert"}, 2, 2)); !decision.Admitted {
		t.Fatalf("inert placement not admitted: %+v", decision)
	}

	decision := submitWarehousePlacement(t, w, placementRequest("req-3", "loc-1", "item-3", []string{"flammable"}, 2, 2))
	if decision.Admitted || decision.Code != impl.RejectIncompatible {
		t.Fatalf("flammable decision = %+v, want rejected despite latest inert", decision)
	}
	if decision.ConflictingCategory != "oxidizer" {
		t.Fatalf("conflicting category = %q, want oxidizer from the full category set", decision.ConflictingCategory)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 4 || view.UsedWeight != 4 {
		t.Fatalf("capacity after rejection = %+v, want unchanged 4/4", view)
	}
}

func TestRejectWeightInsufficient(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 5)

	decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 4, 6))
	if decision.Admitted || decision.Code != impl.RejectWeight {
		t.Fatalf("over weight decision = %+v, want rejected by weight", decision)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 0 || view.UsedWeight != 0 {
		t.Fatalf("capacity after weight rejection = %+v, want zero usage", view)
	}
}

func TestRejectVolumeInsufficient(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 5, 10)

	decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 6, 4))
	if decision.Admitted || decision.Code != impl.RejectVolume {
		t.Fatalf("over volume decision = %+v, want rejected by volume", decision)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 0 || view.UsedWeight != 0 {
		t.Fatalf("capacity after volume rejection = %+v, want zero usage", view)
	}
}

func TestRejectUnqualifiedCategory(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "inert")
	addWarehouseLocation(t, w, "loc-1", []string{"oxidizer"}, 10, 10)

	decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"inert"}, 2, 2))
	if decision.Admitted || decision.Code != impl.RejectQualification {
		t.Fatalf("unqualified decision = %+v, want rejected by qualification", decision)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 0 || view.UsedWeight != 0 {
		t.Fatalf("capacity after qualification rejection = %+v, want zero usage", view)
	}
}

func TestRectificationFlowRestoresLocation(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "flammable")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)
	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 2, 2)); !decision.Admitted {
		t.Fatalf("initial placement not admitted: %+v", decision)
	}

	warned, err := w.ReportMixedStorage(impl.MixedFinding{LocationID: "loc-1", Category: "flammable", Note: "shared shelf"})
	if err != nil {
		t.Fatalf("ReportMixedStorage failed: %v", err)
	}
	if warned.State != impl.LocationMixedWarning {
		t.Fatalf("location after finding = %q, want mixed warning", warned.State)
	}

	opened, err := w.OpenRectification("loc-1", "oxidizer beside flammable")
	if err != nil {
		t.Fatalf("OpenRectification failed: %v", err)
	}
	if opened.State != impl.CaseOpened || opened.LocationID != "loc-1" {
		t.Fatalf("opened case = %+v, want opened case for loc-1", opened)
	}
	if location, _ := w.QueryLocation("loc-1"); location.State != impl.LocationIsolated {
		t.Fatalf("location after case = %q, want isolated", location.State)
	}

	if caseState, err := w.StartRectification(opened.CaseID); err != nil || caseState.State != impl.CaseRectifying {
		t.Fatalf("StartRectification = %+v, %v; want rectifying", caseState, err)
	}
	if _, err := w.SubmitReview(opened.CaseID, "   "); !errors.Is(err, impl.ErrInvalidConclusion) {
		t.Fatalf("blank review conclusion error = %v, want ErrInvalidConclusion", err)
	}
	reviewed, err := w.SubmitReview(opened.CaseID, "goods segregated and re-labeled")
	if err != nil {
		t.Fatalf("SubmitReview failed: %v", err)
	}
	if reviewed.State != impl.CaseReviewed || reviewed.ReviewConclusion != "goods segregated and re-labeled" {
		t.Fatalf("reviewed case = %+v, want reviewed with conclusion", reviewed)
	}
	closed, err := w.CloseRectification(opened.CaseID)
	if err != nil {
		t.Fatalf("CloseRectification failed: %v", err)
	}
	if closed.State != impl.CaseClosed {
		t.Fatalf("closed case state = %q, want closed", closed.State)
	}
	location, err := w.ReleaseIsolation(opened.CaseID)
	if err != nil {
		t.Fatalf("ReleaseIsolation failed: %v", err)
	}
	if location.State != impl.LocationNormal || location.ActiveCaseID != "" {
		t.Fatalf("released location = %+v, want normal without active case", location)
	}

	decision := submitWarehousePlacement(t, w, placementRequest("req-2", "loc-1", "item-2", []string{"oxidizer"}, 1, 1))
	if !decision.Admitted {
		t.Fatalf("placement after release = %+v, want admitted", decision)
	}
}

func TestIsolatedRejectsPlacement(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)
	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 2, 2)); !decision.Admitted {
		t.Fatalf("initial placement not admitted: %+v", decision)
	}
	if _, err := w.ReportMixedStorage(impl.MixedFinding{LocationID: "loc-1", Category: "oxidizer", Note: "mixed labels"}); err != nil {
		t.Fatalf("ReportMixedStorage failed: %v", err)
	}
	if _, err := w.OpenRectification("loc-1", "mixed labels"); err != nil {
		t.Fatalf("OpenRectification failed: %v", err)
	}

	decision := submitWarehousePlacement(t, w, placementRequest("req-2", "loc-1", "item-2", []string{"oxidizer"}, 1, 1))
	if decision.Admitted || decision.Code != impl.RejectIsolated {
		t.Fatalf("isolated placement decision = %+v, want rejected as isolated", decision)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 2 || view.UsedWeight != 2 {
		t.Fatalf("capacity after isolated rejection = %+v, want unchanged 2/2", view)
	}
}

func TestRectificationOrderingErrors(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)

	if _, err := w.OpenRectification("loc-1", "no finding"); !errors.Is(err, impl.ErrNotMixedWarning) {
		t.Fatalf("open without warning error = %v, want ErrNotMixedWarning", err)
	}
	if _, err := w.ReportMixedStorage(impl.MixedFinding{LocationID: "loc-1", Category: "oxidizer"}); err != nil {
		t.Fatalf("ReportMixedStorage failed: %v", err)
	}
	opened, err := w.OpenRectification("loc-1", "first finding")
	if err != nil {
		t.Fatalf("OpenRectification failed: %v", err)
	}
	if _, err := w.OpenRectification("loc-1", "second finding"); !errors.Is(err, impl.ErrCaseExists) {
		t.Fatalf("second open error = %v, want ErrCaseExists", err)
	}
	if _, err := w.StartRectification("case-missing"); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("unknown case error = %v, want ErrCaseNotFound", err)
	}
	if _, err := w.CloseRectification(opened.CaseID); !errors.Is(err, impl.ErrReviewRequired) {
		t.Fatalf("close before review error = %v, want ErrReviewRequired", err)
	}
	if _, err := w.ReleaseIsolation(opened.CaseID); !errors.Is(err, impl.ErrCaseState) {
		t.Fatalf("release before close error = %v, want ErrCaseState", err)
	}
	if _, err := w.StartRectification(opened.CaseID); err != nil {
		t.Fatalf("StartRectification failed: %v", err)
	}
	if _, err := w.SubmitReview(opened.CaseID, "reviewed"); err != nil {
		t.Fatalf("SubmitReview failed: %v", err)
	}
	if _, err := w.CloseRectification(opened.CaseID); err != nil {
		t.Fatalf("CloseRectification failed: %v", err)
	}
	if _, err := w.ReleaseIsolation(opened.CaseID); err != nil {
		t.Fatalf("ReleaseIsolation failed: %v", err)
	}
	if _, err := w.ReleaseIsolation(opened.CaseID); !errors.Is(err, impl.ErrCaseState) {
		t.Fatalf("second release error = %v, want ErrCaseState", err)
	}
}

func TestConcurrentPlacementsAtomic(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)

	decisions := make([]impl.PlacementDecision, 2)
	errs := make([]error, 2)
	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for i, requestID := range []string{"req-a", "req-b"} {
		wg.Add(1)
		go func(index int, id string) {
			defer wg.Done()
			<-startGate
			decisions[index], errs[index] = w.SubmitPlacement(placementRequest(id, "loc-1", "item-"+id, []string{"oxidizer"}, 6, 6))
		}(i, requestID)
	}
	close(startGate)
	wg.Wait()

	admitted := 0
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent placement %d error = %v", i, err)
		}
		if decisions[i].Admitted {
			admitted++
		}
	}
	if admitted != 1 {
		t.Fatalf("concurrent admitted placements = %d, want exactly 1", admitted)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 6 || view.UsedWeight != 6 {
		t.Fatalf("capacity after concurrent placements = %+v, want 6/6 used", view)
	}
}

func TestCapacityAfterAdmission(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "inert")
	if err := w.SetCompatRule("oxidizer", "inert", true); err != nil {
		t.Fatalf("SetCompatRule failed: %v", err)
	}
	addWarehouseLocation(t, w, "loc-1", nil, 15, 15)

	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 4, 3)); !decision.Admitted {
		t.Fatalf("first placement not admitted: %+v", decision)
	}
	if decision := submitWarehousePlacement(t, w, placementRequest("req-2", "loc-1", "item-2", []string{"inert"}, 5, 2)); !decision.Admitted {
		t.Fatalf("second placement not admitted: %+v", decision)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 9 || view.UsedWeight != 5 || view.FreeVolume != 6 || view.FreeWeight != 10 {
		t.Fatalf("capacity = %+v, want 9/5 used and 6/10 free", view)
	}
	if len(view.Categories) != 2 || view.Categories[0] != "inert" || view.Categories[1] != "oxidizer" {
		t.Fatalf("categories = %v, want [inert oxidizer]", view.Categories)
	}
}

func TestSnapshotRestoreKeepsIsolationAndRules(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "inert")
	if err := w.SetCompatRule("oxidizer", "inert", true); err != nil {
		t.Fatalf("SetCompatRule failed: %v", err)
	}
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)
	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 2, 2)); !decision.Admitted {
		t.Fatalf("placement not admitted: %+v", decision)
	}
	if _, err := w.ReportMixedStorage(impl.MixedFinding{LocationID: "loc-1", Category: "inert"}); err != nil {
		t.Fatalf("ReportMixedStorage failed: %v", err)
	}
	opened, err := w.OpenRectification("loc-1", "mixed storage")
	if err != nil {
		t.Fatalf("OpenRectification failed: %v", err)
	}
	if _, err := w.StartRectification(opened.CaseID); err != nil {
		t.Fatalf("StartRectification failed: %v", err)
	}

	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarehouse()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	location, ok := restored.QueryLocation("loc-1")
	if !ok || location.State != impl.LocationIsolated || location.ActiveCaseID != opened.CaseID {
		t.Fatalf("restored location = %+v, %v; want isolated with case %q", location, ok, opened.CaseID)
	}
	restoredCase, ok := restored.QueryRectification(opened.CaseID)
	if !ok || restoredCase.State != impl.CaseRectifying {
		t.Fatalf("restored case = %+v, %v; want rectifying", restoredCase, ok)
	}
	if !restored.IsCompatible("inert", "oxidizer") {
		t.Fatal("restored compatibility rule is not symmetric")
	}

	if err := restored.Restore([]byte(`{"locations":[{"location_id":"loc-1"`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if location, _ := restored.QueryLocation("loc-1"); location.State != impl.LocationIsolated {
		t.Fatalf("location after malformed restore = %q, want isolated", location.State)
	}
}
