// Package parking turns the tags of an OSM object into what the map shows: the
// vehicle it is for, its kind (a parking and how complete its capacity is, a
// single space, or something that belongs to a parking), the reserved spaces
// it has and the problems of its tags.
package parking

import (
	"slices"
	"strconv"
	"strings"
)

// Vehicle is what can be parked. Stored in the database, like Kind.
type Vehicle int16

const (
	NoVehicle   Vehicle = iota - 1 // what is not a parking or a space: ticket machines, entrances...
	Car                            // amenity=parking, and the single spaces
	Bicycle                        // amenity=bicycle_parking
	Motorcycle                     // amenity=motorcycle_parking
	Scooter                        // amenity=kick-scooter_parking, small_electric_vehicle_parking
	numVehicles = iota - 1
)

// Vehicles are the API names, in the order of the constants.
var Vehicles = [numVehicles]string{"car", "bicycle", "motorcycle", "scooter"}

func (v Vehicle) String() string {
	if v == NoVehicle {
		return ""
	}
	return Vehicles[v]
}

var lots = map[string]Vehicle{
	"parking": Car, "bicycle_parking": Bicycle, "motorcycle_parking": Motorcycle,
	"kick-scooter_parking": Scooter, "small_electric_vehicle_parking": Scooter,
}

// Kind says what the object is and, for a parking, how complete its capacity
// is. Stored in the database: do not renumber without bumping ModelVersion.
// Kinds before KindSpace are parkings.
type Kind int16

const (
	KindCapacity Kind = iota // a parking with capacity=*
	KindPartial              // a parking with only capacity:<type>=*
	KindNone                 // a parking without any capacity
	KindSpace                // a single space, or a few equal ones: amenity=parking_space
	KindPayment              // a ticket machine, a cash desk or a ticket validator
	KindEntrance             // amenity=parking_entrance
	KindGate                 // a gate, toll booth or height restrictor of a parking
	KindCharging             // amenity=charging_station in a parking
	KindUntagged             // looks like a parking or a space, but has no amenity=*
	numKinds
)

// Kinds are the API names, in the order of the constants.
var Kinds = [numKinds]string{"capacity", "partial", "none", "space", "payment", "entrance", "gate", "charging", "untagged"}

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

// Show tells when an object is on the map.
type Show int16

const (
	Always         Show = iota
	NearParking         // only next to a parking: most gates and charging stations are elsewhere
	WithoutParking      // only when it does not touch a parking
)

// ModelVersion changes when the same data gives a different result, so that the
// worker classifies and checks everything again.
const ModelVersion = 4

// Suffixes of capacity:<type> and values of parking_space=*, with the spelling
// variants in use.
var types = map[string]Reserved{
	"disabled": Disabled,
	"parent":   Parent, "parents": Parent, "baby": Parent, "family": Parent, "pregnant": Parent,
	"charging": Charging, "electric_vehicle": Charging,
	"woman": Woman, "women": Woman,
	"man": Man, "men": Man,
	"emergency": Emergency,
}

// Filters are the tag filters of the OSM feed. Streets with parking lanes are
// not shown: the checks look for them.
var Filters = []string{
	"nwr/amenity=parking,bicycle_parking,motorcycle_parking,kick-scooter_parking,small_electric_vehicle_parking",
	"nwr/amenity=parking_space,parking_entrance,charging_station,payment_terminal,payment_centre,ticket_validator",
	"nwr/barrier=lift_gate,swing_gate,sliding_gate,sliding_beam,toll_booth,height_restrictor",
	"nwr/vending=parking_tickets,parking_tickets;public_transport_tickets",
	"nwr/parking_space",
	"nwr/parking=surface,underground,multi-storey,rooftop,street_side,layby,carports,garage_boxes,sheds",
	"nwr/building=parking",
	"w/parking:left", "w/parking:right", "w/parking:both",
	"w/parking:lane:left", "w/parking:lane:right", "w/parking:lane:both",
}

// Info is the classification of one object.
type Info struct {
	Vehicle  Vehicle
	Kind     Kind
	Reserved Reserved
	Capacity *int32
	Disabled *int32 // the number in capacity:disabled=* (0 for "no")
	Level    Level
	Show     Show
	Flags    Flag  // problems the tags alone show
	Checks   Check // what to look for around the object
}

// Classify reads the tags of an object. ok is false for objects the site does
// not show.
func Classify(tags map[string]string) (info Info, ok bool) {
	if tags["amenity"] == "parking_space" {
		info = Info{Kind: KindSpace, Capacity: number(tags["capacity"])}
		info.Reserved = spaceType(tags)
		info.checkSpace(tags)
		return info, true
	}
	if _, isLot := lots[tags["amenity"]]; !isLot {
		return equipment(tags)
	}
	info.Vehicle, info.Kind = lots[tags["amenity"]], KindNone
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

// spaceType reads who a single space is for: parking_space=*, access tags such
// as disabled=designated, or capacity:<type>=* (discouraged there, but in use).
func spaceType(tags map[string]string) (r Reserved) {
	for v := range strings.SplitSeq(tags["parking_space"], ";") {
		if v = strings.TrimSpace(v); v == "" || v == "normal" || v == "yes" {
			continue
		}
		if t, known := types[v]; known {
			r |= t
		} else {
			r |= Other
		}
	}
	if tags["disabled"] == "designated" || tags["wheelchair"] == "designated" || tags["access"] == "disabled" {
		r |= Disabled
	}
	for name, t := range types {
		if v, has := tags["capacity:"+name]; has && !none(v) {
			r |= t
		}
	}
	return r
}

// equipment classifies what belongs to a parking without being one.
func equipment(tags map[string]string) (info Info, ok bool) {
	info = Info{Vehicle: NoVehicle}
	switch {
	case ticketMachine(tags):
		info.Kind = KindPayment
		info.Checks |= CheckMachine
		if tags["amenity"] != "vending_machine" {
			info.Flags |= MachineTag
		}
	case tags["amenity"] == "payment_terminal", tags["amenity"] == "payment_centre", tags["amenity"] == "ticket_validator":
		info.Kind, info.Show = KindPayment, NearParking
	case tags["amenity"] == "parking_entrance":
		info.Kind = KindEntrance
		if !entranceTypes[tags["parking"]] {
			info.Flags |= EntranceType
		}
	case gates[tags["barrier"]]:
		info.Kind, info.Show = KindGate, NearParking
	case tags["amenity"] == "charging_station":
		info.Kind, info.Show = KindCharging, NearParking
	case untagged(tags):
		info.Kind, info.Flags = KindUntagged, NoAmenity
		if tags["parking_space"] == "" {
			info.Show = WithoutParking // perhaps a building with its parking drawn apart
		}
	default:
		return Info{}, false
	}
	return info, true
}

var gates = map[string]bool{"lift_gate": true, "swing_gate": true, "sliding_gate": true, "sliding_beam": true,
	"toll_booth": true, "height_restrictor": true}

func ticketMachine(tags map[string]string) bool {
	return slices.Contains(strings.Split(tags["vending"], ";"), "parking_tickets")
}

// Keys that say what an object is: with one of them, parking=* is only a detail.
var mainKeys = []string{"amenity", "highway", "area:highway", "landuse", "leisure", "shop", "tourism", "office", "craft", "railway",
	"public_transport", "aeroway", "man_made", "barrier", "traffic_sign", "natural", "military", "construction", "site"}

// untagged reports whether an object looks like a parking or a space but lacks amenity=*.
func untagged(tags map[string]string) bool {
	for _, k := range mainKeys {
		if tags[k] != "" {
			return false
		}
	}
	for k := range tags { // disused:amenity=parking and the like
		if strings.HasSuffix(k, ":amenity") {
			return false
		}
	}
	return tags["building"] == "parking" || tags["parking_space"] != "" || (tags["parking"] != "" && parkingValues[tags["parking"]])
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
