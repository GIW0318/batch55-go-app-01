package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-warehouse-04"
)

func TestMultiCategoryUsesWholeSetAndRemovalRestoresCapacity(t *testing.T) {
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

	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 4, 4)); !decision.Admitted {
		t.Fatalf("oxidizer placement = %+v, want admitted", decision)
	}
	if decision := submitWarehousePlacement(t, w, placementRequest("req-2", "loc-1", "item-2", []string{"inert"}, 5, 5)); !decision.Admitted {
		t.Fatalf("inert placement = %+v, want admitted", decision)
	}

	decision := submitWarehousePlacement(t, w, placementRequest("req-3", "loc-1", "item-3", []string{"inert", "flammable"}, 3, 3))
	if decision.Admitted || decision.Code != impl.RejectIncompatible || decision.ConflictingCategory != "oxidizer" {
		t.Fatalf("multi-category decision = %+v, want incompatible with oxidizer", decision)
	}
	if decision.UsedVolume != 9 || decision.UsedWeight != 9 {
		t.Fatalf("rejected decision usage = %d/%d, want 9/9", decision.UsedVolume, decision.UsedWeight)
	}

	if _, err := w.RemoveItem("loc-1", "item-1"); err != nil {
		t.Fatalf("RemoveItem(item-1) failed: %v", err)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 5 || view.UsedWeight != 5 || len(view.Categories) != 1 || view.Categories[0] != "inert" {
		t.Fatalf("capacity after item-1 removal = %+v, want 5/5 and [inert]", view)
	}

	if decision := submitWarehousePlacement(t, w, placementRequest("req-4", "loc-1", "item-3", []string{"inert", "flammable"}, 3, 3)); !decision.Admitted {
		t.Fatalf("placement after conflict removal = %+v, want admitted", decision)
	}
	if _, err := w.RemoveItem("loc-1", "item-2"); err != nil {
		t.Fatalf("RemoveItem(item-2) failed: %v", err)
	}
	if _, err := w.RemoveItem("loc-1", "item-3"); err != nil {
		t.Fatalf("RemoveItem(item-3) failed: %v", err)
	}
	view = warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 0 || view.UsedWeight != 0 || len(view.Categories) != 0 {
		t.Fatalf("capacity after ordered removals = %+v, want empty", view)
	}
}

func TestIsolationPrecedesQualificationAndSurvivesRestore(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseCategory(t, w, "inert")
	addWarehouseLocation(t, w, "loc-1", []string{"oxidizer"}, 10, 10)
	if _, err := w.ReportMixedStorage(impl.MixedFinding{LocationID: "loc-1", Category: "inert"}); err != nil {
		t.Fatalf("ReportMixedStorage failed: %v", err)
	}
	if _, err := w.OpenRectification("loc-1", "mixed storage"); err != nil {
		t.Fatalf("OpenRectification failed: %v", err)
	}

	decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"inert"}, 1, 1))
	if decision.Admitted || decision.Code != impl.RejectIsolated {
		t.Fatalf("isolated unqualified decision = %+v, want isolated rejection first", decision)
	}

	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarehouse()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	decision = submitWarehousePlacement(t, restored, placementRequest("req-2", "loc-1", "item-2", []string{"oxidizer"}, 1, 1))
	if decision.Admitted || decision.Code != impl.RejectIsolated {
		t.Fatalf("restored isolated decision = %+v, want isolated rejection", decision)
	}
}

func TestRestoreRejectsSemanticallyCorruptCapacityWithoutMutation(t *testing.T) {
	w := newWarehouse()
	addWarehouseCategory(t, w, "oxidizer")
	addWarehouseLocation(t, w, "loc-1", nil, 10, 10)
	if decision := submitWarehousePlacement(t, w, placementRequest("req-1", "loc-1", "item-1", []string{"oxidizer"}, 2, 2)); !decision.Admitted {
		t.Fatalf("placement not admitted: %+v", decision)
	}

	corrupt := []byte(`{"version":1,"categories":[{"code":"oxidizer","labels":[]}],"rules":[],"cases":[],"next_case_seq":1,"locations":[{"location_id":"loc-1","state":"normal","max_volume":1,"max_weight":10,"used_volume":2,"used_weight":2,"categories":["oxidizer"],"allowed_categories":[],"items":[{"item_id":"item-1","categories":["oxidizer"],"volume":2,"weight":2}],"active_case_id":""}]}`)
	if err := w.Restore(corrupt); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("semantic corrupt Restore error = %v, want ErrBadSnapshot", err)
	}
	view := warehouseCapacity(t, w, "loc-1")
	if view.UsedVolume != 2 || view.UsedWeight != 2 {
		t.Fatalf("capacity after failed restore = %+v, want unchanged 2/2", view)
	}
}

func TestSubmitReviewUnknownCaseTakesPrecedence(t *testing.T) {
	w := newWarehouse()
	if _, err := w.SubmitReview("case-missing", "  "); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("unknown blank review error = %v, want ErrCaseNotFound", err)
	}
}
