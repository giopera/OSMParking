package parking

import (
	"regexp"
	"slices"
	"strings"
)

// Flag is a bit mask of the problems found on a parking.
type Flag int32

const (
	NoEntrance        Flag = 1 << iota // underground or multi-storey, but no amenity=parking_entrance nearby
	NoPayment                          // fee, but no barrier, toll booth or ticket machine nearby
	NoChargingStation                  // charging spaces, but no amenity=charging_station nearby
	Duplicate                          // a node inside the area of another parking of the same type
	DisabledSpaces                     // more single disabled spaces mapped inside than capacity:disabled
	CapacityArea                       // too many or too few spaces for the area
	CapacityValue                      // capacity is not a positive number
	CapacityTypes                      // capacity:<type> is greater than capacity
	FeeConflict                        // fee=no with a price or a payment method
	ParkingValue                       // unknown value of parking=*
	GenericName                        // name=Parcheggio: a description, not a name
	MachineAlone                       // a ticket machine without a parking nearby
	SpaceAlone                         // a space outside every parking
	NoAmenity                          // parking=*, parking_space=* or building=parking without amenity=*
	MachineTag                         // vending=parking_tickets without amenity=vending_machine
	FeeMissing                         // a ticket machine at the parking, but no fee=* or fee=no
	SpacesCapacity                     // more single spaces mapped inside than capacity
	SpaceArea                          // a space that is too large or too small for its capacity
	SpaceCapacity                      // capacity:<type> on a single space
	SpaceTag                           // parking_space=* on a whole parking
	OpenWay                            // an area drawn as an open line
	Overlap                            // an area that covers another parking of the same type
	OldTags                            // deprecated tags
	EntranceType                       // an entrance without parking=underground or multi-storey
	OnNode                             // a parking or space mapped as a node: a note, not a problem
	numFlags          = iota
)

// Notes are the flags that are no mistake: the object can be improved.
const Notes = OnNode

// FlagNames are the API names, in the order of the bits.
var FlagNames = [numFlags]string{"no_entrance", "no_payment", "no_charging_station", "duplicate", "disabled_spaces",
	"capacity_area", "capacity_value", "capacity_types", "fee_conflict", "parking_value", "generic_name",
	"machine_alone", "space_alone", "no_amenity", "machine_tag", "fee_missing", "spaces_capacity", "space_area", "space_capacity",
	"space_tag", "open_way", "overlap", "old_tags", "entrance_type", "on_node"}

// Check is a bit mask of the checks that need the objects around the parking.
type Check int16

const (
	CheckEntrance Check = 1 << iota
	CheckPayment
	CheckCharging
	CheckArea
	CheckMachine   // is there a parking for this ticket machine?
	CheckFee       // is there a ticket machine at this parking?
	CheckSpaceArea // a space for one car or less
	CheckClosed    // must be an area when it is a way
	CheckNode      // better as an area than as a node
)

// Level tells apart parkings that can be one above the other.
type Level int16

const (
	Ground Level = iota
	Underground
	MultiStorey
	Rooftop
)

// Facility is a bit mask of what the checks look for.
type Facility int16

const (
	Entrance Facility = 1 << iota
	Barrier
	TicketMachine
	ChargingStation
	StreetParking // a street with parking lanes (parking:left=* and the like)
)

// FacilityOf reads what an object means for the checks of the parkings near it.
func FacilityOf(tags map[string]string) (f Facility) {
	switch tags["amenity"] {
	case "parking_entrance":
		f |= Entrance
	case "charging_station":
		f |= ChargingStation
	}
	switch tags["barrier"] {
	case "lift_gate", "swing_gate", "sliding_beam", "toll_booth":
		f |= Barrier
	}
	if ticketMachine(tags) {
		f |= TicketMachine
	}
	if tags["highway"] != "" {
		for _, side := range []string{"left", "right", "both"} {
			if lane(tags["parking:"+side]) || lane(tags["parking:lane:"+side]) {
				f |= StreetParking
			}
		}
	}
	return f
}

// lane reports whether parking:<side>=* says that cars park there. With
// "separate" the parking is an object of its own.
func lane(v string) bool {
	return v != "" && v != "separate" && v != "none" && !strings.HasPrefix(v, "no")
}

// The values of parking=* in the OSM wiki.
var parkingValues = map[string]bool{
	"": true, "surface": true, "underground": true, "multi-storey": true, "rooftop": true, "street_side": true, "lane": true,
	"on_kerb": true, "half_on_kerb": true, "shoulder": true, "layby": true, "carports": true, "sheds": true, "garage_boxes": true,
}

// Types of parking that have an entrance worth mapping.
var entranceTypes = map[string]bool{"underground": true, "multi-storey": true, "rooftop": true, "garage_boxes": true, "carports": true, "sheds": true}

// Spaces for vehicles larger or smaller than a car.
var otherSizes = map[string]bool{"motorcycle": true, "motocycle": true, "bicycle": true, "scooter": true, "kick-scooter": true, "bus": true, "coach": true,
	"tourist_bus": true, "psv": true, "hgv": true, "truck": true, "caravan": true, "motorhome": true, "trailer": true, "delivery": true,
	"loading": true, "goods": true}

// Deprecated tags of parkings, from the lists of JOSM and iD.
var oldTags = map[string]string{"disabled_spaces": "", "parking:orientation": "", "bicycle_parking": "sheffield"}

var (
	generic = regexp.MustCompile(`(?i)^(parcheggio|parcheggi|posteggio|parking|park|p|(parcheggio|posteggio|parking) ` +
		`(auto|pubblico|privato|gratuito|libero|a pagamento|coperto|scoperto|interrato|sotterraneo|bici|biciclette|moto|motocicli|disabili|clienti)|` +
		`(private|public|free) parking|bicycle parking|rastrelliera|portabici|porta bici)$`)
	digit = regexp.MustCompile(`[0-9]`)
)

// check fills Flags, Checks and Level of a parking (not of a single space).
func (info *Info) check(tags map[string]string) {
	switch tags["parking"] {
	case "underground":
		info.Level = Underground
	case "multi-storey":
		info.Level = MultiStorey
	case "rooftop":
		info.Level = Rooftop
	}

	info.checkCapacity(tags)
	if tags["parking_space"] != "" {
		info.Flags |= SpaceTag
	}
	for k, v := range oldTags {
		if got, has := tags[k]; has && (v == "" || v == got) {
			info.Flags |= OldTags
		}
	}
	if info.Capacity != nil && *info.Capacity > 0 {
		for k, v := range tags {
			if t, isType := strings.CutPrefix(k, "capacity:"); isType && !strings.Contains(t, ":") {
				if n := number(v); n != nil && *n > *info.Capacity {
					info.Flags |= CapacityTypes
				}
			}
		}
	}
	if name := strings.TrimSpace(tags["name"]); generic.MatchString(name) {
		info.Flags |= GenericName
	}
	if tags["fee"] == "no" && paid(tags) {
		info.Flags |= FeeConflict
	}
	if info.Reserved&Charging != 0 {
		info.Checks |= CheckCharging
	}

	switch tags["parking"] {
	case "lane", "layby", "on_kerb", "half_on_kerb", "shoulder": // can be a line along the street
	default:
		if info.Vehicle == Car || info.Vehicle == Motorcycle {
			info.Checks |= CheckClosed
		}
	}
	// The outline of an underground parking cannot be seen: a node is fine.
	if (info.Vehicle == Car || info.Vehicle == Motorcycle) && info.Level != Underground {
		info.Checks |= CheckNode
	}
	if info.Vehicle != Car {
		return
	}
	if fee := tags["fee"]; (fee == "" || fee == "no") && tags["fee:conditional"] == "" {
		info.Checks |= CheckFee
	}
	if !parkingValues[tags["parking"]] {
		info.Flags |= ParkingValue
	}
	if info.Level == Underground || info.Level == MultiStorey {
		info.Checks |= CheckEntrance
	}
	// fee=* can also hold the hours when parking is not free.
	if fee := tags["fee"]; slices.Contains([]string{"yes", "interval", "conditional"}, fee) || digit.MatchString(fee) {
		info.Checks |= CheckPayment
	}
	switch tags["parking"] {
	case "", "surface", "street_side", "lane", "rooftop":
		info.Checks |= CheckArea
	}
}

// checkSpace fills Flags and Checks of a single space.
func (info *Info) checkSpace(tags map[string]string) {
	info.Checks = CheckClosed | CheckNode
	if info.Reserved&Charging != 0 {
		info.Checks |= CheckCharging
	}
	info.checkCapacity(tags)
	for k, v := range tags {
		if t, isType := strings.CutPrefix(k, "capacity:"); isType && !strings.Contains(t, ":") && !none(v) {
			info.Flags |= SpaceCapacity
		}
	}
	for v := range strings.SplitSeq(tags["parking_space"], ";") {
		if otherSizes[strings.TrimSpace(v)] {
			return
		}
	}
	for v := range otherSizes { // bus=designated and the like
		if tags[v] == "designated" || tags[v] == "yes" {
			return
		}
	}
	info.Checks |= CheckSpaceArea
}

// checkCapacity looks at the values of capacity=* and capacity:<type>=*.
func (info *Info) checkCapacity(tags map[string]string) {
	if v, has := tags["capacity"]; has && (info.Capacity == nil || *info.Capacity == 0) && strings.TrimSpace(v) != "" {
		info.Flags |= CapacityValue
	}
	for k, v := range tags {
		t, isType := strings.CutPrefix(k, "capacity:")
		if isType && !strings.Contains(t, ":") && v != "yes" && !none(v) && number(v) == nil {
			info.Flags |= CapacityValue
		}
	}
}

// paid reports whether the tags tell a price or how to pay.
func paid(tags map[string]string) bool {
	if v := tags["charge"]; v != "" && !none(v) {
		return true
	}
	for k, v := range tags {
		if strings.HasPrefix(k, "payment:") && !none(v) {
			return true
		}
	}
	return false
}
