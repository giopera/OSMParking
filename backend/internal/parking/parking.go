// Package parking turns the tags of an OSM object into what the map shows:
// its kind (is the capacity tagged?) and the reserved spaces it has.
package parking

import (
	"strconv"
	"strings"
)

// Kind says what the object is and how complete its capacity is. Stored in
// the database: do not renumber without bumping ModelVersion.
type Kind int16

const (
	KindCapacity Kind = iota // amenity=parking with capacity=*
	KindPartial              // amenity=parking with only capacity:<type>=*
	KindNone                 // amenity=parking without any capacity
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
const ModelVersion = 1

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

// Filters are the tag filters of the OSM feed.
var Filters = []string{
	"nwr/amenity=parking",
	"nwr/parking_space=disabled,parent,parents,baby,charging,woman,women,man,men,emergency",
}

// Info is the classification of one object.
type Info struct {
	Kind     Kind
	Reserved Reserved
	Capacity *int32
}

// Classify reads the tags of an object. ok is false for objects the site does
// not show (parking_space=* on something that is not a parking space).
func Classify(tags map[string]string) (info Info, ok bool) {
	switch tags["amenity"] {
	case "parking_space":
		r := types[tags["parking_space"]]
		return Info{Kind: KindSpace, Reserved: r}, r != 0
	case "parking":
	default:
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
		if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32); err == nil && n >= 0 {
			c := int32(n)
			info.Capacity = &c
		}
	}
	return info, true
}

func none(v string) bool {
	switch strings.TrimSpace(v) {
	case "0", "no", "none":
		return true
	}
	return false
}
