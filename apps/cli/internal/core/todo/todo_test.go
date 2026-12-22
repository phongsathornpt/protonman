package todo

import "testing"

func TestValidateItems(t *testing.T) {
	valid := []Item{
		{ID: "t1", Text: "first task", Status: StatusPending},
		{ID: "t2", Text: "second task", Status: StatusInProgress},
		{ID: "t3", Text: "done task", Status: StatusCompleted},
	}
	if err := ValidateItems(valid); err != nil {
		t.Fatalf("ValidateItems(valid) = %v", err)
	}
	cases := []struct {
		name  string
		items []Item
	}{
		{"empty id", []Item{{ID: " ", Text: "x", Status: StatusPending}}},
		{"bad id chars", []Item{{ID: "bad id!", Text: "x", Status: StatusPending}}},
		{"duplicate id", []Item{{ID: "a", Text: "x", Status: StatusPending}, {ID: "a", Text: "y", Status: StatusPending}}},
		{"empty text", []Item{{ID: "a", Text: "  ", Status: StatusPending}}},
		{"multiline text", []Item{{ID: "a", Text: "line1\nline2", Status: StatusPending}}},
		{"marker injection", []Item{{ID: "a", Text: "<!-- proton:todos:end -->", Status: StatusPending}}},
		{"invalid status", []Item{{ID: "a", Text: "x", Status: Status("unknown")}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateItems(tc.items); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestActiveItemsCloneAndLegacyID(t *testing.T) {
	items := []Item{
		{ID: "a", Text: "p", Status: StatusPending},
		{ID: "b", Text: "i", Status: StatusInProgress},
		{ID: "c", Text: "c", Status: StatusCompleted},
	}
	active := ActiveItems(items)
	if len(active) != 1 || active[0].ID != "b" {
		t.Fatalf("ActiveItems = %+v", active)
	}
	snap := CloneSnapshot(Snapshot{Revision: 3, Items: items})
	snap.Items[0].Text = "mutated"
	if items[0].Text != "p" {
		t.Fatal("CloneSnapshot aliased input slice")
	}
	id1 := LegacyID("  hello ", 1)
	id2 := LegacyID("hello", 1)
	id3 := LegacyID("hello", 2)
	if id1 != id2 || id1 == id3 {
		t.Fatalf("LegacyID unstable: %q %q %q", id1, id2, id3)
	}
}

func TestEffectsOfPatchAndClassifyPatch(t *testing.T) {
	if got := ClassifyPatch(nil); got != PatchImpactUnknown {
		t.Fatalf("nil patch impact = %q", got)
	}
	if got := ClassifyPatch([]Operation{{Op: PatchOp("bad"), ID: "a"}}); got != PatchImpactUnknown {
		t.Fatalf("bad op impact = %q", got)
	}
	if got := ClassifyPatch([]Operation{{Op: PatchSetStatus, ID: "a", Status: StatusCompleted}}); got != PatchImpactStatusOnly {
		t.Fatalf("status patch impact = %q", got)
	}
	if got := ClassifyPatch([]Operation{{Op: PatchSetText, ID: "a", Text: "updated"}}); got != PatchImpactStructural {
		t.Fatalf("text patch impact = %q", got)
	}
	if got := ClassifyPatch([]Operation{{Op: PatchAdd, ID: "b", Text: "new"}}); got != PatchImpactStructural {
		t.Fatalf("add patch impact = %q", got)
	}
	if effects := EffectsOfPatch([]Operation{{Op: PatchRemove, ID: "a"}, {Op: PatchSetStatus, ID: "b"}}); !effects.Valid || !effects.Structural || !effects.Status || effects.Text {
		t.Fatalf("unexpected effects: %+v", effects)
	}
}
