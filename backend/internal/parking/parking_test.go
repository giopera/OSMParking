package parking

import (
	"maps"
	"testing"
)

func TestClassify(t *testing.T) {
	lot := func(kv ...string) map[string]string {
		m := map[string]string{"amenity": "parking"}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	space := func(v string) map[string]string {
		return map[string]string{"amenity": "parking_space", "parking_space": v}
	}
	for _, c := range []struct {
		name     string
		tags     map[string]string
		kind     Kind
		reserved Reserved
		capacity int32 // -1: none
	}{
		{"nothing", lot(), KindNone, 0, -1},
		{"total", lot("capacity", "120"), KindCapacity, 0, 120},
		{"total, not a number", lot("capacity", "~50"), KindCapacity, 0, -1},
		{"negative", lot("capacity", "-3"), KindCapacity, 0, -1},
		{"too large", lot("capacity", "99999999999"), KindCapacity, 0, -1},
		{"total and types", lot("capacity", "10", "capacity:disabled", "2", "capacity:charging", "yes"), KindCapacity, Disabled | Charging, 10},
		{"only types", lot("capacity:women", "4", "capacity:baby", "1"), KindPartial, Woman | Parent, -1},
		{"no disabled spaces", lot("capacity:disabled", "0"), KindPartial, 0, -1},
		{"other type", lot("capacity:hgv", "3"), KindPartial, Other, -1},
		{"conditional only", lot("capacity:disabled:conditional", "2 @ Mo-Fr"), KindNone, 0, -1},
		{"space", space("disabled"), KindSpace, Disabled, -1},
	} {
		before := maps.Clone(c.tags)
		got, ok := Classify(c.tags)
		capacity := int32(-1)
		if got.Capacity != nil {
			capacity = *got.Capacity
		}
		if !ok || got.Kind != c.kind || got.Reserved != c.reserved || capacity != c.capacity {
			t.Errorf("%s: got %v %b %d ok=%v", c.name, got.Kind, got.Reserved, capacity, ok)
		}
		if !maps.Equal(before, c.tags) {
			t.Errorf("%s: tags changed", c.name)
		}
	}
	for _, tags := range []map[string]string{space("normal"), {"parking_space": "disabled"}, {"amenity": "bench"}} {
		if _, ok := Classify(tags); ok {
			t.Errorf("%v should not be shown", tags)
		}
	}
}
