package main

import (
	"fmt"
	"strings"
	"time"

	task "gsb/batch55-go-app-recommend-06"
)

func candidateIDs(candidates []task.Candidate) string {
	ids := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		ids = append(ids, candidate.ObjectID)
	}
	return "[" + strings.Join(ids, " ") + "]"
}

func main() {
	base := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	scope := task.NewRecommendNegativeFeedbackScope()

	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	must(scope.RegisterObject("obj-hidden", "brand-1", "cat-1"))
	must(scope.RegisterObject("obj-visible", "brand-2", "cat-2"))
	must(scope.RegisterObject("obj-late", "brand-3", "cat-3"))

	if _, err := scope.SuppressItem("user-1", "obj-hidden", base); err != nil {
		panic(err)
	}

	// One request, one sealed snapshot shared by both recall sources.
	snap, err := scope.SnapshotForRequest("user-1", "", base.Add(time.Minute))
	if err != nil {
		panic(err)
	}

	// Registered AFTER the snapshot was sealed: must not leak into this request.
	if _, err := scope.SuppressItem("user-1", "obj-late", base.Add(2*time.Minute)); err != nil {
		panic(err)
	}

	sourceA := []task.Candidate{
		{ObjectID: "obj-hidden", BrandID: "brand-1", CategoryID: "cat-1"},
		{ObjectID: "obj-visible", BrandID: "brand-2", CategoryID: "cat-2"},
		{ObjectID: "obj-late", BrandID: "brand-3", CategoryID: "cat-3"},
	}
	sourceB := []task.Candidate{
		{ObjectID: "obj-late", BrandID: "brand-3", CategoryID: "cat-3"},
		{ObjectID: "obj-visible", BrandID: "brand-2", CategoryID: "cat-2"},
		{ObjectID: "obj-hidden", BrandID: "brand-1", CategoryID: "cat-1"},
	}

	keptA, err := scope.FilterWithSnapshot(snap, sourceA)
	if err != nil {
		panic(err)
	}
	keptB, err := scope.FilterWithSnapshot(snap, sourceB)
	if err != nil {
		panic(err)
	}

	fmt.Printf("snapshot: id=%s version=%d state=%s sealed_at=%s\n", snap.ID, snap.Version, snap.State, snap.SealedAt.Format(time.RFC3339))
	fmt.Printf("%-12s | %-42s | %-42s\n", "", "recall source A", "recall source B")
	fmt.Printf("%-12s | %-42s | %-42s\n", "candidates", candidateIDs(sourceA), candidateIDs(sourceB))
	fmt.Printf("%-12s | %-42s | %-42s\n", "filtered", candidateIDs(keptA), candidateIDs(keptB))

	// A freshly sealed snapshot DOES include the late suppression.
	newSnap, err := scope.SnapshotForRequest("user-1", "", base.Add(3*time.Minute))
	if err != nil {
		panic(err)
	}
	keptNew, err := scope.FilterWithSnapshot(newSnap, sourceA)
	if err != nil {
		panic(err)
	}
	fmt.Printf("re-sealed snapshot version=%d filtered source A -> %s\n", newSnap.Version, candidateIDs(keptNew))
}
