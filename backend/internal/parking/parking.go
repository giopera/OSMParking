// Package parking turns the tags of an OSM object into what the map shows: the
// vehicle it is for, its kind (is the capacity tagged?), the reserved spaces it
// has and the problems of its tags.
package parking

import (
	"strconv"
	"strings"
)

// Vehicle is what can be parked. Stored in the database, like Kind.
type Vehicle int16

const (
	Car         Vehicle = iota // amenity=parking, and the single spaces
	Bicycle                    // amenity=bicycle_parking
	Motorcycle                 // amenity=motorcycle_parking
	Scooter                    // amenity=kick-scooter_parking, small_electric_vehicle_parking
	numVehicles = iota
)

// Vehicles are the API names, in the order of the constants.
var Vehicles = [numVehicles]string{"car", "bicycle", "motorcycle", "scooter"}

func (v Vehicle) String() string { return Vehicles[v] }

var lots = map[string]Vehicle{
	"parking": Car, "bicycle_parking": Bicycle, "motorcycle_parking": Motorcycle,
	"kick-scooter_parking": Scooter, "small_electric_vehicle_parking": Scooter,
}

// Kind says what the object is and how complete its capacity is. Stored in
// the database: do not renumber without bumping ModelVersion.
type Kind int16

const (
	KindCapacity Kind = iota // a parking with capacity=*
	KindPartial              // a parking with only capacity:<type>=*
	KindNone                 // a parking without any capacity
	KindSpace                // a single reserved space: amenity=parking_space + parking_space=*
	numKinds
)

// Kinds are the API names, in the order of the constants.
var Kinds = [numKinds]string{"capacity", "partial", "none", "space"}

func (k Kind) String() string { return Kinds[k] }

// Reserved is a bit mask of the types of reserved spaces.
type Reserved int16

const (
	Disabled Reserved = 1 << iota
	Parent
	Charging
	Woman
	Man
	Emergency
	Other       // any other capacity:<type>
	numReserved = iota
)

// ReservedNames are the API names, in the order of the bits.
var ReservedNames = [numReserved]string{"disabled", "parent", "charging", "woman", "man", "emergency", "other"}

// ModelVersion changes when the same tags give a different result, so that the
// worker classifies everything again.
const ModelVersion = 2

// Suffixes of capacity:<type> and values of parking_space=*, with the spelling
// variants in use.
var types = map[string]Reserved{
	"disabled": Disabled,
	"parent":   Parent, "parents": Parent, "baby": Parent,
	"charging": Charging,
	"woman":    Woman, "women": Woman,
	"man": Man, "men": Man,
	"emergency": Emergency,
}

// Filters are the tag filters of the OSM feed. Entrances, barriers, ticket
// machines and charging stations are not shown: the checks look for them.
var Filters = []string{
	"nwr/amenity=parking,bicycle_parking,motorcycle_parking,kick-scooter_parking,small_electric_vehicle_parking",
	"nwr/parking_space=disabled,parent,parents,baby,charging,woman,women,man,men,emergency",
	"nwr/amenity=parking_entrance,charging_station",
	"nwr/barrier=lift_gate,swing_gate,sliding_beam,toll_booth",
	"nwr/vending=parking_tickets",
}

// Info is the classification of one object.
type Info struct {
	Vehicle  Vehicle
	Kind     Kind
	Reserved Reserved
	Capacity *int32
	Disabled *int32 // the number in capacity:disabled=* (0 for "no")
	Level    Level
	Flags    Flag  // problems the tags alone show
	Checks   Check // what to look for around the object
}

// Classify reads the tags of an object. ok is false for objects the site does
// not show (parking_space=* on something that is not a parking space).
func Classify(tags map[string]string) (info Info, ok bool) {
	if tags["amenity"] == "parking_space" {
		info = Info{Kind: KindSpace, Reserved: types[tags["parking_space"]], Capacity: number(tags["capacity"])}
		if info.Reserved&Charging != 0 {
			info.Checks |= CheckCharging
		}
		return info, info.Reserved != 0
	}
	if info.Vehicle, ok = lots[tags["amenity"]]; !ok {
		return Info{}, false
	}
	info.Kind = KindNone
	for k, v := range tags {
		t, isType := strings.CutPrefix(k, "capacity:")
		if !isType || strings.Contains(t, ":") { // capacity:disabled:conditional and the like say nothing new
			continue
		}
		info.Kind = KindPartial
		if none(v) {
			continue // "no reserved spaces" is information, but there are none to show
		}
		if r, known := types[t]; known {
			info.Reserved |= r
		} else {
			info.Reserved |= Other
		}
	}
	if v, has := tags["capacity"]; has {
		info.Kind = KindCapacity
		info.Capacity = number(v)
	}
	if v, has := tags["capacity:disabled"]; has {
		if info.Disabled = number(v); none(v) {
			info.Disabled = new(int32)
		}
	}
	info.check(tags)
	return info, true
}

func number(v string) *int32 {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
	if err != nil || n < 0 {
		return nil
	}
	c := int32(n)
	return &c
}

func none(v string) bool {
	switch strings.TrimSpace(v) {
	case "0", "no", "none":
		return true
	}
	return false
}
