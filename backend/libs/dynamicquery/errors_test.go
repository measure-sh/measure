package dynamicquery

import (
	"slices"
	"testing"
)

func TestErrorTypesHaveOnePredicateEach(t *testing.T) {
	if len(ErrorTypePredicates) != len(ErrorTypes) {
		t.Fatalf("want one predicate per listed error type, got %d for %d", len(ErrorTypePredicates), len(ErrorTypes))
	}
	for _, errorType := range ErrorTypes {
		if ErrorTypePredicates[errorType] == "" {
			t.Errorf("want a predicate for %q", errorType)
		}
	}
	if want := []string{"Crash", "ANR", "Handled Error", "Unhandled Error", "App Hang"}; !slices.Equal(ErrorTypes, want) {
		t.Errorf("want %v in display order, got %v", want, ErrorTypes)
	}
}
