package generational

import (
	"testing"

	"Reclaimer/internal/heap"
)

// TestStoringAYoungReferenceIntoAnOldObjectIsRemembered covers the store that a
// minor collection cannot discover on its own. Once an old object holds the only
// reference to a young one, the young object is reachable, but a young trace never
// visits the old object to find that out. The remembered set is the only thing
// standing between that object and a collector that frees it.
func TestStoringAYoungReferenceIntoAnOldObjectIsRemembered(t *testing.T) {
	h := build(t, 8)
	c := collector(t, h, 5)
	registry := alloc(t, h, "registry", 10, heap.Nil, heap.Nil)
	payload := alloc(t, h, "payload", 512)
	if err := c.Promote(registry); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if err := h.AddRoot("globals", registry); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	if err := c.Store(registry, 0, payload); err != nil {
		t.Fatalf("Store: %v", err)
	}

	remembered := c.Remembered()
	if len(remembered) != 1 || remembered[0] != registry {
		t.Fatalf("remembered = %v, want the old object that now holds a young reference", remembered)
	}
	if c.BarrierHits() != 1 {
		t.Errorf("barrier hits = %d, want 1 for an old to young store", c.BarrierHits())
	}
	if missing := c.MissingBarriers(); len(missing) != 0 {
		t.Fatalf("missing barriers = %v, want none after a barriered store", missing)
	}
}

// TestAYoungObjectStoredIntoAnOldOneSurvivesAMinorCollection is the consequence
// that matters: after the only direct root on the young object is dropped, a minor
// collection must still keep it, because the old object reaches it.
func TestAYoungObjectStoredIntoAnOldOneSurvivesAMinorCollection(t *testing.T) {
	h := build(t, 8)
	c := collector(t, h, 5)
	registry := alloc(t, h, "registry", 10, heap.Nil, heap.Nil)
	payload := alloc(t, h, "payload", 512)
	if err := c.Promote(registry); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if err := h.AddRoot("globals", registry); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	if err := h.AddRoot("local", payload); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	if err := c.Store(registry, 0, payload); err != nil {
		t.Fatalf("Store: %v", err)
	}
	// The program lets go of its own handle; the registry is the only path left.
	if err := h.DropRoot("local"); err != nil {
		t.Fatalf("DropRoot: %v", err)
	}

	result, err := c.Minor()
	if err != nil {
		t.Fatalf("Minor: %v", err)
	}

	if len(result.Collected) != 0 {
		t.Fatalf("collected %v; the payload is reachable through the old registry", result.Collected)
	}
	if !h.Occupied(payload) {
		t.Fatal("a young object held by an old one must survive a minor collection")
	}
	if got, _ := h.Load(registry, 0); got != payload {
		t.Fatalf("the registry now points at %d, want the payload at %d", got, payload)
	}
	if err := h.Validate(); err != nil {
		t.Fatalf("the heap must stay consistent: %v", err)
	}
	if err := c.Verify(result); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	// Once the registry releases it, the payload really is garbage.
	if err := c.Store(registry, 0, heap.Nil); err != nil {
		t.Fatalf("Store: %v", err)
	}
	second, err := c.Minor()
	if err != nil {
		t.Fatalf("Minor: %v", err)
	}
	if len(second.Collected) != 1 || second.Collected[0] != payload {
		t.Fatalf("collected %v, want the released payload", second.Collected)
	}
}

// TestPromotingAnObjectRemembersTheYoungReferencesItAlreadyHolds covers the other
// way an old-to-young edge appears: the reference was stored while the holder was
// still young, and promotion is what turns it into a cross-generation edge.
func TestPromotingAnObjectRemembersTheYoungReferencesItAlreadyHolds(t *testing.T) {
	h := build(t, 8)
	c := collector(t, h, 5)
	holder := alloc(t, h, "holder", 10, heap.Nil, heap.Nil)
	first := alloc(t, h, "first", 64)
	second := alloc(t, h, "second", 64)
	if err := c.Store(holder, 0, first); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if err := c.Store(holder, 1, second); err != nil {
		t.Fatalf("Store: %v", err)
	}
	if err := h.AddRoot("globals", holder); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	// While the holder is young, a minor trace finds its targets by itself and there
	// is nothing to remember.
	if remembered := c.Remembered(); len(remembered) != 0 {
		t.Fatalf("remembered = %v, want nothing while the holder is young", remembered)
	}

	if err := c.Promote(holder); err != nil {
		t.Fatalf("Promote: %v", err)
	}

	remembered := c.Remembered()
	if len(remembered) != 1 || remembered[0] != holder {
		t.Fatalf("remembered = %v, want the promoted holder", remembered)
	}
	result, err := c.Minor()
	if err != nil {
		t.Fatalf("Minor: %v", err)
	}
	if len(result.Collected) != 0 {
		t.Fatalf("collected %v; both targets are reachable through the promoted holder", result.Collected)
	}
	if !h.Occupied(first) || !h.Occupied(second) {
		t.Fatal("both young targets must survive")
	}
	if err := c.Verify(result); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

// TestOldToOldStoresAreNotRemembered is the guard on the other side: the remembered
// set exists for cross-generation edges only, so a store between two old objects
// must not enter it.
func TestOldToOldStoresAreNotRemembered(t *testing.T) {
	h := build(t, 8)
	c := collector(t, h, 5)
	holder := alloc(t, h, "holder", 10, heap.Nil)
	target := alloc(t, h, "target", 10)
	if err := c.Promote(holder); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if err := c.Promote(target); err != nil {
		t.Fatalf("Promote: %v", err)
	}

	if err := c.Store(holder, 0, target); err != nil {
		t.Fatalf("Store: %v", err)
	}

	if remembered := c.Remembered(); len(remembered) != 0 {
		t.Fatalf("remembered = %v; an old to old store needs no entry", remembered)
	}
	if c.BarrierHits() != 0 {
		t.Errorf("barrier hits = %d, want none for an old to old store", c.BarrierHits())
	}
	if missing := c.MissingBarriers(); len(missing) != 0 {
		t.Fatalf("missing barriers = %v, want none", missing)
	}
}
