package home

// Quantity is something a thing measures.
type Quantity string

// The quantities. Their names are used in the config, such as "purifier.pm25".
const (
	Temperature Quantity = "temperature" // Celsius
	Humidity    Quantity = "humidity"    // percent
	PM25        Quantity = "pm25"        // micrograms per cubic metre
	Filter      Quantity = "filter"      // percent left
	FanSpeed    Quantity = "fan"         // percent of its top speed
	Power       Quantity = "power"       // watts
	Current     Quantity = "current"     // amperes
	Voltage     Quantity = "voltage"     // volts
	EnergyUsed  Quantity = "energy"      // kilowatt hours, counted up; the hub counts it for a plug that measures only power
)

// QuantityInfo is everything the hub and the screens know about a quantity.
type QuantityInfo struct {
	Name     string // over a graph
	Label    string // under a number that has no value
	Unit     string
	Decimals int
	Counter  bool   // it only grows
	Words    []Word // from the lowest; empty when a number says enough
	Alarm    *Alarm
}

// Word names the values up to a limit. The last one has none.
type Word struct {
	UpTo float64
	Text string
}

// Alarm starts above On and ends below Off, so a value between them does not flicker.
type Alarm struct {
	On, Off float64
	Text    string
}

// Quantities has one row per quantity.
var Quantities = map[Quantity]QuantityInfo{
	Temperature: {Name: "Temperature", Label: "Room", Unit: "°", Decimals: 1},
	Humidity:    {Name: "Humidity", Label: "Humidity", Unit: "%"},
	PM25: {
		Name: "Dust", Label: "Air", Unit: "µg/m³",
		Words: []Word{{15, "Clean air"}, {35, "Fair air"}, {0, "Poor air"}},
		Alarm: &Alarm{On: 35, Off: 30, Text: "Air is poor"},
	},
	Filter:     {Name: "Filter", Label: "Filter", Unit: "%"},
	FanSpeed:   {Name: "Fan", Label: "Fan", Unit: "%"},
	Power:      {Name: "Power", Label: "Power", Unit: "W"},
	Current:    {Name: "Current", Label: "Current", Unit: "A", Decimals: 2},
	Voltage:    {Name: "Voltage", Label: "Voltage", Unit: "V"},
	EnergyUsed: {Name: "Energy", Label: "Energy", Unit: "kWh", Decimals: 3, Counter: true},
}

// Word is the word for a value, "" when the quantity has none.
func (q QuantityInfo) Word(value float64) string {
	for i, w := range q.Words {
		if value <= w.UpTo || i == len(q.Words)-1 {
			return w.Text
		}
	}
	return ""
}
