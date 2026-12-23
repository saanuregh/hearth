package wire

import (
	"bytes"
	"encoding/json"
)

// Points are values by the number of their data point.
type Points map[int]Value

// Value is a value as JSON, such as `true`, `450` or `"white"`. Two equal values are equal strings.
type Value string

// Of makes a value.
func Of[T bool | int | string](v T) Value {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // none of these types can fail
	}
	return Value(b)
}

// As reads a value. It is false when the point is missing or of another type.
func As[T bool | int | string](p Points, id int) (v T, ok bool) {
	text := p[id]
	if text == "" || text == "null" {
		return v, false
	}
	return v, json.Unmarshal([]byte(text), &v) == nil
}

// MarshalJSON writes the value as it is.
func (v Value) MarshalJSON() ([]byte, error) { return []byte(v), nil }

// UnmarshalJSON keeps the value without spaces.
func (v *Value) UnmarshalJSON(b []byte) error {
	var tight bytes.Buffer
	if err := json.Compact(&tight, b); err != nil {
		return err
	}
	*v = Value(tight.String())
	return nil
}

// Reported finds the data points in a payload of either side; nil when it holds none, as in an acknowledgement.
func Reported(payload []byte) Points {
	var body struct {
		DPS  Points
		Data struct{ DPS Points }
	}
	if json.Unmarshal(payload, &body) != nil {
		return nil
	}
	if len(body.DPS) > 0 {
		return body.DPS
	}
	return body.Data.DPS
}
