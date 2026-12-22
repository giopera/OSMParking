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

func TestVehiclesAndChecks(t *testing.T) {
	for _, c := range []struct {
		name    string
		tags    map[string]string
		vehicle Vehicle
		flags   Flag
		checks  Check
	}{
		{"surface", map[string]string{"amenity": "parking"}, Car, 0, CheckArea},
		{"underground, paid", map[string]string{"amenity": "parking", "parking": "underground", "fee": "yes"}, Car, 0, CheckEntrance | CheckPayment},
		{"paid at some hours", map[string]string{"amenity": "parking", "parking": "multi-storey", "fee": "Mo-Sa 08:00-20:00"}, Car, 0, CheckEntrance | CheckPayment},
		{"free", map[string]string{"amenity": "parking", "parking": "lane", "fee": "no"}, Car, 0, CheckArea},
		{"free with a price", map[string]string{"amenity": "parking", "fee": "no", "charge": "1 EUR/hour"}, Car, FeeConflict, CheckArea},
		{"free, no cards", map[string]string{"amenity": "parking", "fee": "no", "payment:cards": "no"}, Car, 0, CheckArea},
		{"wrong type", map[string]string{"amenity": "parking", "parking": "yes"}, Car, ParkingValue, 0},
		{"wrong capacity", map[string]string{"amenity": "parking", "capacity": "20-25"}, Car, CapacityValue, CheckArea},
		{"zero capacity", map[string]string{"amenity": "parking", "capacity": "0"}, Car, CapacityValue, CheckArea},
		{"more disabled than total", map[string]string{"amenity": "parking", "capacity": "2", "capacity:disabled": "3"}, Car, CapacityTypes, CheckArea},
		{"charging", map[string]string{"amenity": "parking", "capacity:charging": "2"}, Car, 0, CheckArea | CheckCharging},
		{"description", map[string]string{"amenity": "parking", "name": "parcheggio Pubblico"}, Car, GenericName, CheckArea},
		{"name", map[string]string{"amenity": "parking", "name": "Parcheggio Stazione"}, Car, 0, CheckArea},
		{"bicycles", map[string]string{"amenity": "bicycle_parking", "bicycle_parking": "stands", "fee": "yes", "capacity": "10"}, Bicycle, 0, 0},
		{"motorcycles", map[string]string{"amenity": "motorcycle_parking", "capacity": "no"}, Motorcycle, CapacityValue, 0},
		{"scooters", map[string]string{"amenity": "small_electric_vehicle_parking"}, Scooter, 0, 0},
		{"charging space", map[string]string{"amenity": "parking_space", "parking_space": "charging"}, Car, 0, CheckCharging},
	} {
		got, ok := Classify(c.tags)
		if !ok || got.Vehicle != c.vehicle || got.Flags != c.flags || got.Checks != c.checks {
			t.Errorf("%s: got %v flags %b checks %b ok=%v", c.name, got.Vehicle, got.Flags, got.Checks, ok)
		}
	}
	for want, tags := range map[Facility]map[string]string{
		Entrance | Barrier: {"amenity": "parking_entrance", "barrier": "lift_gate"},
		TicketMachine:      {"amenity": "vending_machine", "vending": "parking_tickets"},
		ChargingStation:    {"amenity": "charging_station"},
		0:                  {"barrier": "bollard"},
	} {
		if got := FacilityOf(tags); got != want {
			t.Errorf("%v: got %b, want %b", tags, got, want)
		}
	}
}
