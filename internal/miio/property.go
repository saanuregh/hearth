package miio

import (
	"context"
	"errors"
	"fmt"
)

// property is an address in the MIoT specification of zhimi.airp.mb5: a service and a property in it.
type property struct{ siid, piid int }

func (p property) String() string { return fmt.Sprintf("%d/%d", p.siid, p.piid) }

var (
	power       = property{2, 1}
	fault       = property{2, 2}
	mode        = property{2, 4}
	fanLevel    = property{2, 5}
	humidity    = property{3, 1}
	pm25        = property{3, 4}
	temperature = property{3, 7}
	filterLife  = property{4, 1}
	motorSpeed  = property{9, 1}
	favorite    = property{9, 5}
	filterDoor  = property{9, 6}
)

// setting is a property and the value it should have.
type setting struct {
	property property
	value    any
}

// item is one entry of a request or an answer.
type item struct {
	Did   string `json:"did"` // local requests may use any text here; the device repeats it
	Siid  int    `json:"siid"`
	Piid  int    `json:"piid"`
	Value any    `json:"value,omitzero"`
	Code  int    `json:"code,omitzero"`
}

func (p property) item(value any) item {
	return item{Did: p.String(), Siid: p.siid, Piid: p.piid, Value: value}
}

// get reads at most 15 properties, which is what one request may name. One the device has no value for now is left out.
func (c *conn) get(ctx context.Context, properties []property) (map[property]any, error) {
	ask := make([]item, len(properties))
	for i, p := range properties {
		ask[i] = p.item(nil)
	}
	var got []item
	if err := c.call(ctx, "get_properties", ask, &got); err != nil {
		return nil, fmt.Errorf("read the properties: %w", err)
	}
	values := map[property]any{}
	for _, i := range got {
		if i.Code == 0 && i.Value != nil {
			values[property{i.Siid, i.Piid}] = i.Value
		}
	}
	return values, nil
}

// set returns what the device refused in rejected. err means that the request itself failed.
func (c *conn) set(ctx context.Context, settings []setting) (rejected, err error) {
	ask := make([]item, len(settings))
	for i, s := range settings {
		ask[i] = s.property.item(s.value)
	}
	var got []item
	if err := c.call(ctx, "set_properties", ask, &got); err != nil {
		return nil, fmt.Errorf("set the properties: %w", err)
	}
	var wrong []error
	for _, i := range got {
		if i.Code != 0 {
			wrong = append(wrong, fmt.Errorf("the device answered code %d for property %v", i.Code, property{i.Siid, i.Piid}))
		}
	}
	return errors.Join(wrong...), nil
}
