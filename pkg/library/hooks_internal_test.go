package library

import (
	"reflect"
	"testing"
)

// No epub declares a field of its own, so an ingest cannot reach these.
func TestChangedFields(t *testing.T) {
	from := map[string][]string{"kept": {"a", "b"}, "changed": {"1"}, "removed": {"x"}}
	to := map[string][]string{"kept": {"a", "b"}, "changed": {"2"}, "added": {"y"}}

	want := map[string][]string{"changed": {"2"}, "removed": nil, "added": {"y"}}
	if got := changedFields(from, to); !reflect.DeepEqual(got, want) {
		t.Errorf("changedFields = %v, want %v", got, want)
	}
}
