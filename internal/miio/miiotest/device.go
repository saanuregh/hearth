// Package miiotest is a purifier made of software, for tests and for the demo. It speaks miIO over any net.PacketConn:
// a UDP port, or a Network in memory.
//
//	device := miiotest.New(miiotest.Options{})
//	device.Set(miiotest.Humidity, 61)
//	go device.Serve(ctx, conn)
package miiotest

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync"
	"time"
)

// Token is the token of a device that was given none.
const Token = "00112233445566778899aabbccddeeff"

// DeviceID is the id in every packet of the device.
const DeviceID = 0x0badcafe

const (
	mostProperties = 15
	oldestStamp    = 60 // seconds a stamp may be away from the device's own
)

// Property is an address in the MIoT specification of the purifier.
type Property struct{ Siid, Piid int }

// The properties the device has. Set takes a bool, int or float64, as noted.
var (
	Power       = Property{2, 1} // bool
	Fault       = Property{2, 2} // int: 0 none, 1 dust sensor, 2 temperature, 3 humidity, 4 no filter
	Mode        = Property{2, 4} // int: 0 auto, 1 sleep, 2 favourite, 3 manual
	FanLevel    = Property{2, 5} // int, 1 to 3
	Humidity    = Property{3, 1} // int, percent
	PM25        = Property{3, 4} // int
	Temperature = Property{3, 7} // float64, Celsius
	FilterLife  = Property{4, 1} // int, percent
	MotorSpeed  = Property{9, 1} // int, rpm
	Favorite    = Property{9, 5} // int, 0 to 11
	FilterDoor  = Property{9, 6} // bool, true is open
)

// Codes of the MIoT specification for one property.
const (
	CodeNotReadable = -4001
	CodeNotWritable = -4002
	CodeUnknown     = -4003
	CodeWrongValue  = -4005
)

// Options are fixed for the life of a device. Every field may be left out.
type Options struct {
	Token           string // 32 hexadecimal digits
	Model, Firmware string
}

// Request is one request the device could decrypt, also when it then lost or refused it.
type Request struct {
	ID     int
	Method string
	At     time.Time
}

// Device is the purifier. Its methods may be called at any time, also while it serves.
type Device struct {
	options Options
	keys    keys

	mu        sync.Mutex
	started   time.Time
	values    map[Property]any
	codes     map[Property]int
	stuck     map[Property]bool
	before    map[Property]any // what it still answers after a request to set
	stale     int              // how often it does
	late      int              // how often it will after the next one
	drop      int
	silent    bool
	stray     bool
	contacted bool
	hellos    int
	requests  []Request
}

// New makes a purifier that is on, in auto, in clean air. It panics when the token is not 32 hexadecimal digits.
func New(o Options) *Device {
	if o.Token == "" {
		o.Token = Token
	}
	if o.Model == "" {
		o.Model = "zhimi.airp.mb5"
	}
	if o.Firmware == "" {
		o.Firmware = "2.1.4"
	}
	token, err := hex.DecodeString(o.Token)
	if err != nil || len(token) != 16 {
		panic("miiotest: the token must be 32 hexadecimal digits")
	}
	return &Device{
		options: o, keys: newKeys(token), started: time.Now(), codes: map[Property]int{}, stuck: map[Property]bool{},
		values: map[Property]any{
			Power: true, Fault: 0, Mode: 0, FanLevel: 1, Humidity: 48, PM25: 7, Temperature: 23.5, FilterLife: 82,
			MotorSpeed: 920, Favorite: 5, FilterDoor: false,
		},
	}
}

// Serve answers until ctx ends, and then returns nil. It closes conn.
func (d *Device) Serve(ctx context.Context, conn net.PacketConn) error {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer conn.Close()
	defer stop()
	buffer := make([]byte, 1<<16)
	for {
		n, from, err := conn.ReadFrom(buffer)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return fmt.Errorf("receive: %w", err)
		}
		for _, answer := range d.receive(buffer[:n]) {
			if _, err := conn.WriteTo(answer, from); err != nil && ctx.Err() == nil {
				return fmt.Errorf("answer: %w", err)
			}
		}
	}
}

// Set changes a property, as if by the device itself. The driver sees it at its next poll.
func (d *Device) Set(p Property, value any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.values[p] = value
}

// Get is the present value of a property.
func (d *Device) Get(p Property) any {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.values[p]
}

// Fail makes the device answer a code instead of the value of a property; 0 ends that.
func (d *Device) Fail(p Property, code int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.codes[p] = code
}

// Stick makes the device accept requests to set a property, and keep its old value.
func (d *Device) Stick(p Property) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stuck[p] = true
}

// Lag makes the device answer the n readings after the next request to set with the values from before it.
func (d *Device) Lag(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.late = n
}

// Drop loses the next n packets, hellos included.
func (d *Device) Drop(n int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.drop = n
}

// Silence stops all answers, for good.
func (d *Device) Silence() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.silent = true
}

// Stray makes the device send an answer with another id before each real one.
func (d *Device) Stray() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stray = true
}

// Restart makes the stamp count from zero again. The properties stay.
func (d *Device) Restart() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.started = time.Now()
}

// Contacted reports whether any packet arrived.
func (d *Device) Contacted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.contacted
}

// Hellos counts the hellos it answered.
func (d *Device) Hellos() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hellos
}

// Requests lists the requests so far.
func (d *Device) Requests() []Request {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.requests)
}

type item struct {
	Did   string `json:"did"`
	Siid  int    `json:"siid"`
	Piid  int    `json:"piid"`
	Code  int    `json:"code"`
	Value any    `json:"value,omitempty"`
}

type failure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (d *Device) receive(packet []byte) [][]byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.contacted = true
	hello := len(packet) == headerSize && bytes.Equal(packet[:4], []byte{0x21, 0x31, 0, headerSize})
	var request struct {
		ID     int
		Method string
		Params json.RawMessage
	}
	var stamp uint32
	if !hello {
		text, sent, ok := d.keys.decrypt(packet)
		if !ok || json.Unmarshal(text, &request) != nil {
			return nil
		}
		stamp = sent
		d.requests = append(d.requests, Request{ID: request.ID, Method: request.Method, At: time.Now()})
	}
	if d.silent {
		return nil
	}
	if d.drop > 0 {
		d.drop--
		return nil
	}
	now := uint32(time.Since(d.started) / time.Second)
	if hello {
		d.hellos++
		return [][]byte{append(header(headerSize, DeviceID, now), bytes.Repeat([]byte{0xff}, 16)...)}
	}
	if away := int64(now) - int64(stamp); away > oldestStamp || away < -oldestStamp {
		return nil
	}
	result, failed := d.answer(request.Method, request.Params)
	answer := func(id int) []byte {
		body := map[string]any{"id": id}
		if failed != nil {
			body["error"] = failed
		} else {
			body["result"] = result
		}
		text, err := json.Marshal(body)
		if err != nil {
			panic(fmt.Sprintf("miiotest: a property has a value that is not JSON: %v", err))
		}
		return d.keys.encrypt(DeviceID, now, append(text, 0))
	}
	if d.stray {
		return [][]byte{answer(request.ID + 1), answer(request.ID)}
	}
	return [][]byte{answer(request.ID)}
}

func (d *Device) answer(method string, params json.RawMessage) (any, *failure) {
	if method == "miIO.info" {
		// A real device tells its token here, so a probe must not show the whole answer.
		return map[string]any{"model": d.options.Model, "fw_ver": d.options.Firmware, "token": d.options.Token}, nil
	}
	handle := map[string]func(item) item{"get_properties": d.read, "set_properties": d.write}[method]
	if handle == nil {
		return nil, &failure{-32601, "Method not found."}
	}
	var items []item
	if err := json.Unmarshal(params, &items); err != nil {
		return nil, &failure{-32602, "Invalid params."}
	}
	if len(items) > mostProperties {
		return nil, &failure{-9999, "user ack timeout"}
	}
	if method == "set_properties" {
		d.before, d.stale, d.late = maps.Clone(d.values), d.late, 0
	}
	for i := range items {
		items[i] = handle(items[i])
	}
	if method == "set_properties" {
		d.values[MotorSpeed] = d.speed()
	} else if d.stale > 0 {
		d.stale--
	}
	return items, nil
}

func (d *Device) read(i item) item {
	p := Property{i.Siid, i.Piid}
	i.Value = nil
	values := d.values
	if d.stale > 0 {
		values = d.before
	}
	value, known := values[p]
	switch {
	case !known:
		i.Code = CodeUnknown
	case d.codes[p] != 0:
		i.Code = d.codes[p]
	default:
		i.Value = value
	}
	return i
}

func (d *Device) write(i item) item {
	p, value := Property{i.Siid, i.Piid}, i.Value
	i.Value = nil
	writes := map[Property][2]float64{Mode: {0, 3}, FanLevel: {1, 3}, Favorite: {0, 11}}
	limits, writable := writes[p]
	number, isNumber := value.(float64)
	_, isBool := value.(bool)
	switch {
	case d.values[p] == nil:
		i.Code = CodeUnknown
	case p != Power && !writable:
		i.Code = CodeNotWritable
	case p == Power && !isBool,
		p != Power && (!isNumber || number != float64(int(number)) || number < limits[0] || number > limits[1]):
		i.Code = CodeWrongValue
	case d.stuck[p]:
	case p == Power:
		d.values[p] = value
	default:
		d.values[p] = int(number)
	}
	return i
}

// speed is a motor speed that fits the settings, so that the demo's fan follows them.
func (d *Device) speed() int {
	if d.values[Power] != true {
		return 0
	}
	switch d.values[Mode] {
	case 1:
		return 460
	case 3:
		level, _ := d.values[FanLevel].(int)
		return 700 * level
	}
	return 920
}
