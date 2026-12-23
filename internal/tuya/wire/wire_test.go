package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"maps"
	"net"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/saanuregh/hearth/internal/home"
)

const testKey = "0123456789abcdef"

var versions = []string{V33, V34, V35}

func hexed(t testing.TB, text string) []byte {
	b, err := hex.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Frames that tinytuya 1.21.2 made with testKey, so that this package is not only checked against itself.
var references = []struct {
	name, version string
	device        bool
	frame         Frame
	hex           string
}{
	{"3.3 query", V33, false, Frame{Seq: 7, Command: Query, Payload: []byte(`{"gwId":"d","devId":"d"}`)}, "000055aa000000070000000a00000028fc3dc0c452eb012030a3baaf5f323347d277369d1a9c8c8bc34bb54cbfcf6f9c566661f60000aa55"},
	{"3.3 control", V33, false, Frame{Seq: 8, Command: Control, Payload: []byte(`{"dps":{"20":true}}`)}, "000055aa000000080000000700000037332e330000000000000000000000006c43740537c46421392c83bfa222a5ee31836d84bd28cb4b20619eb84882ca2a209c0a1a0000aa55"},
	{"3.3 push", V33, true, Frame{Seq: 9, Command: Status, Payload: []byte(`{"dps":{"20":true}}`)}, "000055aa00000009000000080000003b00000000332e330000000000000000000000006c43740537c46421392c83bfa222a5ee31836d84bd28cb4b20619eb84882ca2a643fad9e0000aa55"},
	{"3.3 acknowledgement", V33, true, Frame{Seq: 8, Command: Control}, "000055aa00000008000000070000000c000000002290a3fc0000aa55"},
	{"3.4 control", V34, false, Frame{Seq: 8, Command: ControlNew, Payload: []byte(`{"data":{"dps":{"20":true}}}`)}, "000055aa000000080000000d000000544490b05d74be9368c24a038cbaeded8ec7d803e191094ebca96b3641d55de830f3c3062fdc2871ebf6efeccc9abc887336d759652c24333369c7c3c40b7e400e3df6e44f656866d4f384f7146f04da4f0000aa55"},
	{"3.4 push", V34, true, Frame{Seq: 9, Command: Status, Payload: []byte(`{"data":{"dps":{"20":true}}}`)}, "000055aa000000090000000800000058000000004490b05d74be9368c24a038cbaeded8ec7d803e191094ebca96b3641d55de830f3c3062fdc2871ebf6efeccc9abc887324cb7296b107306acea54ef0944cda30354891816f8b2c322bd82e3b57ec7b720000aa55"},
	{"3.5 control", V35, false, Frame{Seq: 8, Command: ControlNew, Payload: []byte(`{"data":{"dps":{"20":true}}}`)}, "000066990000000000080000000d000000476162636465666768696a6b6cd6fc49b553a559a55930b43af63edf7228718d9359d90929a698bd0b706d33932e2e7dab4ac1a42df8887585f1886f09d375f4e843cf971a7b98e100009966"},
	{"3.5 push", V35, true, Frame{Seq: 9, Command: Status, Payload: []byte(`{"data":{"dps":{"20":true}}}`)}, "00006699000000000009000000080000004b6162636465666768696a6b6ce5d27cb5608b6ca55930b43af63edf090a15ec9c1a9f5226e5def703703338c23e2424b30c83f372f1877d3a52ab7760f98f44240e08ec5e694ce92c53580a00009966"},
}

func sameFrame(a, b Frame) bool {
	return a.Seq == b.Seq && a.Command == b.Command && a.Code == b.Code && bytes.Equal(a.Payload, b.Payload)
}

func TestFramesMatchTinytuya(t *testing.T) {
	for _, r := range references {
		s := seal{r.version, []byte(testKey)}
		want := hexed(t, r.hex)
		got, err := s.decode(want, r.device)
		if err != nil || !sameFrame(got, r.frame) {
			t.Errorf("%s: read %+v, %v; want %+v", r.name, got, err, r.frame)
		}
		// 3.5 seals with a random nonce, so there the round trip and nix/checks/tuya.py speak for the writer.
		made, err := s.encode(r.frame, r.device)
		if err != nil {
			t.Fatal(err)
		}
		if r.version != V35 && !bytes.Equal(made, want) {
			t.Errorf("%s: wrote %x, want %x", r.name, made, want)
		}
		if back, err := s.decode(made, r.device); err != nil || !sameFrame(back, r.frame) {
			t.Errorf("%s: round trip gave %+v, %v", r.name, back, err)
		}
	}
}

func TestSessionKeysMatchTinytuya(t *testing.T) {
	ours, theirs := []byte("AAAAAAAABBBBBBBB"), []byte("0123456789ABCDEF")
	for version, want := range map[string]string{V34: "272ded3afbaae304d749dcbf419ec70f", V35: "4a05940b911391d10e052a1abac3071f"} {
		got, err := sessionKey(version, []byte(testKey), ours, theirs)
		if err != nil || hex.EncodeToString(got) != want {
			t.Errorf("%s: session key %x, %v; want %s", version, got, err, want)
		}
	}
}

func TestSplitAndJoinedFrames(t *testing.T) {
	for _, version := range versions {
		s := seal{version, []byte(testKey)}
		var stream []byte
		for i := range 3 {
			b, err := s.encode(Frame{Seq: uint32(i), Command: Status, Payload: []byte(`{"dps":{"1":true}}`)}, true)
			if err != nil {
				t.Fatal(err)
			}
			stream = append(stream, b...)
		}
		for name, in := range map[string]io.Reader{"joined": bytes.NewReader(stream), "split": iotest.OneByteReader(bytes.NewReader(stream))} {
			for i := range 3 {
				b, err := next(in)
				if err != nil {
					t.Fatalf("%s %s: frame %d: %v", version, name, i, err)
				}
				if f, err := s.decode(b, true); err != nil || f.Seq != uint32(i) {
					t.Errorf("%s %s: frame %d is %+v, %v", version, name, i, f, err)
				}
			}
			if _, err := next(in); !errors.Is(err, io.EOF) {
				t.Errorf("%s %s: after the last frame: %v", version, name, err)
			}
		}
	}
}

func TestAbsurdFramesAreRefused(t *testing.T) {
	header := func(prefix uint32, size uint32) []byte {
		b := binary.BigEndian.AppendUint32(nil, prefix)
		if prefix == prefixNew {
			b = append(b, 0, 0)
		}
		b = append(b, 0, 0, 0, 1, 0, 0, 0, 8)
		return binary.BigEndian.AppendUint32(b, size)
	}
	for name, b := range map[string][]byte{
		"too long":       header(prefixOld, 1<<31),
		"too long, new":  header(prefixNew, maxLength+1),
		"another prefix": header(0x12345678, 8),
	} {
		if _, err := next(bytes.NewReader(append(b, make([]byte, 64)...))); err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := next(bytes.NewReader(header(prefixOld, 100))); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a frame that ends early: %v", err)
	}
}

func TestDamagedFramesAreRefused(t *testing.T) {
	for _, r := range references {
		b := hexed(t, r.hex)
		b[len(b)/2] ^= 1
		if f, err := (seal{r.version, []byte(testKey)}).decode(b, r.device); err == nil {
			t.Errorf("%s: a damaged frame reads as %+v", r.name, f)
		}
	}
}

func TestNegotiation(t *testing.T) {
	for _, version := range versions {
		client, server := net.Pipe()
		device := make(chan *Conn, 1)
		go func() {
			d, err := Accept(server, version, testKey)
			if err != nil {
				t.Error(err)
			}
			device <- d
		}()
		c, err := Open(client, version, testKey)
		if err != nil {
			t.Fatal(version, err)
		}
		d := <-device
		if version != V33 && (string(c.seal.key) == testKey || !bytes.Equal(c.seal.key, d.seal.key)) {
			t.Errorf("%s: the two sides hold different session keys, or none", version)
		}
		go c.Write(Frame{Command: Heartbeat, Payload: []byte("{}")})
		if f, err := d.Read(); err != nil || f.Command != Heartbeat || string(f.Payload) != "{}" {
			t.Errorf("%s: the device read %+v, %v", version, f, err)
		}
		c.Close()
		if _, err := d.Read(); !errors.Is(err, io.EOF) {
			t.Errorf("%s: after closing: %v", version, err)
		}
	}
}

func TestEachConnectionHasItsOwnNonce(t *testing.T) {
	for _, version := range []string{V34, V35} {
		seen := map[string]bool{}
		for range 3 {
			client, server := net.Pipe()
			go Open(client, version, testKey)
			b, err := next(server)
			if err != nil {
				t.Fatal(err)
			}
			f, err := seal{version, []byte(testKey)}.decode(b, false)
			if err != nil || len(f.Payload) != 16 {
				t.Fatalf("%s: the first frame is %+v, %v", version, f, err)
			}
			seen[string(f.Payload)] = true
			server.Close()
		}
		if len(seen) != 3 {
			t.Errorf("%s: 3 connections used %d nonces", version, len(seen))
		}
	}
}

func TestFailedNegotiationIsAWrongKey(t *testing.T) {
	for _, version := range []string{V34, V35} {
		for name, answer := range map[string]func(net.Conn){
			"closed": func(c net.Conn) { next(c); c.Close() },
			"another key": func(c net.Conn) {
				next(c)
				b, _ := seal{version, []byte("fedcba9876543210")}.encode(Frame{Command: KeyAnswer, Payload: make([]byte, 48)}, true)
				c.Write(b)
			},
			"another secret": func(c net.Conn) {
				next(c)
				b, _ := seal{version, []byte(testKey)}.encode(Frame{Command: KeyAnswer, Payload: make([]byte, 48)}, true)
				c.Write(b)
				io.Copy(io.Discard, c) // a client that goes on would succeed
			},
		} {
			client, server := net.Pipe()
			go answer(server)
			_, err := Open(client, version, testKey)
			if !errors.Is(err, home.ErrWrongKey) {
				t.Errorf("%s, %s: %v", version, name, err)
			}
			if _, unproven := errors.AsType[*home.UnprovenKey](err); unproven != (name == "closed") {
				t.Errorf("%s, %s: the key is unproven: %v", version, name, unproven)
			}
			if err != nil && strings.Contains(err.Error(), testKey) {
				t.Errorf("%s, %s: the error holds the key", version, name)
			}
		}
	}
}

func TestDiscardThrowsAwayWhatWasNotSent(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for _, discard := range []bool{false, true} {
		client, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		server, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		c, err := Open(client, V33, testKey)
		if err != nil {
			t.Fatal(err)
		}
		if discard {
			c.Discard()
		}
		c.Close()
		// A reset instead of an end is how the other side sees that nothing more comes.
		if _, err := server.Read(make([]byte, 1)); errors.Is(err, io.EOF) == discard {
			t.Errorf("discard %v: the device read %v", discard, err)
		}
		server.Close()
	}
}

func TestReported(t *testing.T) {
	want := Points{20: Of(true), 22: Of(450), 24: Of("00f003e803e8")}
	for _, text := range []string{
		`{"dps":{"20":true,"22":450,"24":"00f003e803e8"}}`,
		`{"protocol":4,"t":1,"data":{"dps":{"20":true,"22": 450 ,"24":"00f003e803e8"}}}`,
	} {
		if got := Reported([]byte(text)); !maps.Equal(got, want) {
			t.Errorf("%s reads as %v", text, got)
		}
	}
	for _, text := range []string{"", "json obj data unvalid", `{"dps":[]}`, `{"dps":{"x":1}}`, `{}`} {
		if got := Reported([]byte(text)); len(got) != 0 {
			t.Errorf("%q reads as %v", text, got)
		}
	}
	if on, ok := As[bool](want, 20); !on || !ok {
		t.Error("20 is not true")
	}
	if _, ok := As[int](want, 20); ok {
		t.Error("true passes for a number")
	}
	if _, ok := As[int](want, 23); ok {
		t.Error("a missing point has a value")
	}
	if _, ok := As[bool](Points{20: "null"}, 20); ok {
		t.Error("null passes for a value")
	}
}

func FuzzDecode(f *testing.F) {
	for _, r := range references {
		f.Add(hexed(f, r.hex))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		b, err := next(bytes.NewReader(data))
		if err != nil {
			return
		}
		for _, version := range versions {
			for _, device := range []bool{true, false} {
				s := seal{version, []byte(testKey)}
				got, err := s.decode(b, device)
				if err != nil {
					continue
				}
				Reported(got.Payload)
				again, err := s.encode(got, device)
				if err != nil {
					t.Fatal(err)
				}
				if back, err := s.decode(again, device); err != nil || back.Command != got.Command || back.Seq != got.Seq {
					t.Errorf("%s: %+v came back as %+v, %v", version, got, back, err)
				}
			}
		}
	})
}
