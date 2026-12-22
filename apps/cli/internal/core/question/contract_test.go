package question

import (
	"reflect"
	"testing"
)

func TestRequestNormalizedItems(t *testing.T) {
	t.Run("prefers questions slice when non-empty", func(t *testing.T) {
		items := []QuestionItem{{Question: "q1"}, {Question: "q2"}}
		req := Request{Question: "ignored", Questions: items}
		if got := req.NormalizedItems(); !reflect.DeepEqual(got, items) {
			t.Fatalf("NormalizedItems() = %#v, want %#v", got, items)
		}
	})

	t.Run("wraps single question when questions slice is empty", func(t *testing.T) {
		req := Request{
			Question:    "Which target?",
			Options:     []string{"a", "b"},
			Multiple:    true,
			Recommended: "a",
		}
		want := []QuestionItem{{
			Question:    "Which target?",
			Options:     []string{"a", "b"},
			Multiple:    true,
			Recommended: "a",
		}}
		if got := req.NormalizedItems(); !reflect.DeepEqual(got, want) {
			t.Fatalf("NormalizedItems() = %#v, want %#v", got, want)
		}
	})

	t.Run("returns nil for empty or whitespace question", func(t *testing.T) {
		if got := (Request{Question: "   "}).NormalizedItems(); got != nil {
			t.Fatalf("NormalizedItems() = %#v, want nil", got)
		}
	})
}
