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
	numFlags          = iota
)

// FlagNames are the API names, in the order of the bits.
var FlagNames = [numFlags]string{"no_entrance", "no_payment", "no_charging_station", "duplicate", "disabled_spaces",
	"capacity_area", "capacity_value", "capacity_types", "fee_conflict", "parking_value", "generic_name"}

// Check is a bit mask of the checks that need the objects around the parking.
type Check int16

const (
	CheckEntrance Check = 1 << iota
	CheckPayment
	CheckCharging
	CheckArea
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
)

// FacilityOf reads the tags of an object that is not a parking.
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
	if tags["vending"] == "parking_tickets" {
		f |= TicketMachine
	}
	return f
}

// The values of parking=* in the OSM wiki.
var parkingValues = map[string]bool{
	"": true, "surface": true, "underground": true, "multi-storey": true, "rooftop": true, "street_side": true, "lane": true,
	"on_kerb": true, "half_on_kerb": true, "shoulder": true, "layby": true, "carports": true, "sheds": true, "garage_boxes": true,
}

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

	if v, has := tags["capacity"]; has && (info.Capacity == nil || *info.Capacity == 0) && strings.TrimSpace(v) != "" {
		info.Flags |= CapacityValue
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

	if info.Vehicle != Car {
		return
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
