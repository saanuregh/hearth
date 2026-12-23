// Package wire is Tuya's local protocol: frames, their encryption and the exchange of keys, for both sides, so that the
// driver and the fake device share it. The protocol is known from tinytuya (MIT).
package wire

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"unicode/utf8"

	"github.com/saanuregh/hearth/internal/home"
)

// The versions of the protocol.
const (
	V33 = "3.3" // AES-ECB and a checksum
	V34 = "3.4" // AES-ECB, an HMAC and a key for each connection
	V35 = "3.5" // AES-GCM and a key for each connection
)

// Command says what a frame is for.
type Command uint32

// The commands. From 3.4 on, devices use the new ones.
const (
	KeyStart   Command = 0x03
	KeyAnswer  Command = 0x04
	KeyFinish  Command = 0x05
	Control    Command = 0x07
	Status     Command = 0x08 // a report that nobody asked for
	Heartbeat  Command = 0x09
	Query      Command = 0x0a
	ControlNew Command = 0x0d // also a query by list, for devices that refuse the normal one
	QueryNew   Command = 0x10
	Refresh    Command = 0x12 // asks a meter to measure now
)

// Frame is one message, opened.
type Frame struct {
	Seq     uint32
	Command Command
	Code    uint32 // only from a device; 0 is success
	Payload []byte
}

const (
	prefixOld, suffixOld = 0x000055aa, 0x0000aa55
	prefixNew, suffixNew = 0x00006699, 0x00009966

	headerOld = 16 // prefix, sequence, command, length
	headerNew = 18 // the same with two unknown bytes after the prefix
	codeSize  = 4
	overhead  = 28 // nonce and tag of AES-GCM

	// Devices have little memory and send less than 1.5 kB. A longer frame means the stream is not what it seems.
	maxLength = 4096
)

// next takes one frame off a stream without opening it.
func next(in io.Reader) ([]byte, error) {
	b := make([]byte, headerOld, 256)
	if _, err := io.ReadFull(in, b); err != nil {
		return nil, err
	}
	rest := 0
	switch prefix := binary.BigEndian.Uint32(b); prefix {
	case prefixOld:
	case prefixNew:
		b = b[:headerNew]
		if _, err := io.ReadFull(in, b[headerOld:]); err != nil {
			return nil, cut(err)
		}
		rest = 4 // here the length leaves out the suffix
	default:
		return nil, fmt.Errorf("not a Tuya frame: it starts with %08x", prefix)
	}
	length := binary.BigEndian.Uint32(b[len(b)-4:])
	if length > maxLength {
		return nil, fmt.Errorf("a frame of %d bytes is too long", length)
	}
	head := len(b)
	b = append(b, make([]byte, int(length)+rest)...)
	if _, err := io.ReadFull(in, b[head:]); err != nil {
		return nil, cut(err)
	}
	return b, nil
}

// cut marks an end inside a frame, which is never a clean one.
func cut(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// seal opens and closes frames of one version with one key.
type seal struct {
	version string
	key     []byte
}

// named reports whether the version stands before the content. Devices ignore a frame that has it wrong.
func (c Command) named() bool {
	switch c {
	case KeyStart, KeyAnswer, KeyFinish, Heartbeat, Query, QueryNew, Refresh:
		return false
	}
	return true
}

func (s seal) encode(f Frame, fromDevice bool) ([]byte, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	var name, code []byte
	if f.Command.named() && len(f.Payload) > 0 {
		name = append([]byte(s.version), make([]byte, 12)...)
	}
	if fromDevice {
		code = binary.BigEndian.AppendUint32(nil, f.Code)
	}
	if s.version == V35 {
		plain := bytes.Join([][]byte{code, name, f.Payload}, nil)
		b := binary.BigEndian.AppendUint32(nil, prefixNew)
		b = append(b, 0, 0)
		b = binary.BigEndian.AppendUint32(b, f.Seq)
		b = binary.BigEndian.AppendUint32(b, uint32(f.Command))
		b = binary.BigEndian.AppendUint32(b, uint32(len(plain)+overhead))
		gcm, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return nil, err
		}
		b = append(b, gcm.Seal(nil, nil, plain, b[4:])...)
		return binary.BigEndian.AppendUint32(b, suffixNew), nil
	}

	body := f.Payload
	if s.version == V34 {
		body = append(name, body...)
	}
	if len(body) > 0 || !fromDevice {
		body = encrypt(block, pad(body))
	}
	if s.version == V33 {
		body = append(name, body...)
	}
	body = append(code, body...)
	b := binary.BigEndian.AppendUint32(nil, prefixOld)
	b = binary.BigEndian.AppendUint32(b, f.Seq)
	b = binary.BigEndian.AppendUint32(b, uint32(f.Command))
	b = binary.BigEndian.AppendUint32(b, uint32(len(body)+s.checkSize()+4))
	b = append(b, body...)
	b = append(b, s.check(b)...)
	return binary.BigEndian.AppendUint32(b, suffixOld), nil
}

func (s seal) checkSize() int {
	if s.version == V33 {
		return crc32.Size
	}
	return sha256.Size
}

func (s seal) check(b []byte) []byte {
	if s.version == V33 {
		return binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(b))
	}
	return sign(s.key, b)
}

func sign(key, b []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(b)
	return mac.Sum(nil)
}

var errDamaged = errors.New("the frame does not match its checksum")

// decode opens a frame that next returned.
func (s seal) decode(b []byte, fromDevice bool) (Frame, error) {
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return Frame{}, err
	}
	name := []byte(s.version)
	isNew := binary.BigEndian.Uint32(b) == prefixNew
	if isNew != (s.version == V35) {
		return Frame{}, fmt.Errorf("the frame is not of version %s", s.version)
	}
	if isNew {
		f := Frame{Seq: binary.BigEndian.Uint32(b[6:]), Command: Command(binary.BigEndian.Uint32(b[10:]))}
		gcm, err := cipher.NewGCMWithRandomNonce(block)
		if err != nil {
			return Frame{}, err
		}
		body, err := gcm.Open(nil, nil, b[headerNew:len(b)-4], b[4:headerNew])
		if err != nil {
			return Frame{}, fmt.Errorf("opening the frame: %w", err)
		}
		if fromDevice {
			f.Code, body = splitCode(body)
		}
		f.Payload = unnamed(body, name)
		return f, nil
	}

	f := Frame{Seq: binary.BigEndian.Uint32(b[4:]), Command: Command(binary.BigEndian.Uint32(b[8:]))}
	end := len(b) - 4 - s.checkSize()
	if end < headerOld {
		return Frame{}, errors.New("the frame is too short")
	}
	if !hmac.Equal(s.check(b[:end]), b[end:len(b)-4]) {
		return Frame{}, errDamaged
	}
	body := b[headerOld:end]
	if fromDevice {
		f.Code, body = splitCode(body)
	}
	if s.version == V33 {
		body = unnamed(body, name)
	}
	if len(body) == 0 {
		return f, nil
	}
	body, err = decrypt(block, body)
	if err != nil {
		return Frame{}, err
	}
	if s.version == V34 {
		f.Payload = unnamed(body, name)
		return f, nil
	}
	// The checksum of 3.3 does not need the key, so only the content tells a wrong one. Devices sometimes send names in
	// another encoding inside the braces.
	if !utf8.Valid(body) && body[0] != '{' {
		return Frame{}, errUnreadable
	}
	f.Payload = body
	return f, nil
}

var errUnreadable = fmt.Errorf("%w: it does not open the device's answer", home.ErrWrongKey)

// splitCode takes the result off. Some frames leave it out; then the first bytes are content, which never starts like this.
func splitCode(b []byte) (uint32, []byte) {
	if len(b) < codeSize || b[0] != 0 || b[1] != 0 || b[2] != 0 {
		return 0, b
	}
	return binary.BigEndian.Uint32(b), b[codeSize:]
}

// unnamed takes the version and the 12 bytes after it off.
func unnamed(b, name []byte) []byte {
	if len(b) >= len(name)+12 && bytes.HasPrefix(b, name) {
		return b[len(name)+12:]
	}
	return b
}

func pad(b []byte) []byte {
	n := aes.BlockSize - len(b)%aes.BlockSize
	return append(bytes.Clone(b), bytes.Repeat([]byte{byte(n)}, n)...)
}

// encrypt is AES-ECB, which the standard library leaves out for good reasons, but the protocol asks for it.
func encrypt(block cipher.Block, b []byte) []byte {
	out := make([]byte, len(b))
	for i := 0; i < len(b); i += aes.BlockSize {
		block.Encrypt(out[i:], b[i:])
	}
	return out
}

func decrypt(block cipher.Block, b []byte) ([]byte, error) {
	if len(b)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("the content has %d bytes, which are not whole blocks", len(b))
	}
	out := make([]byte, len(b))
	for i := 0; i < len(b); i += aes.BlockSize {
		block.Decrypt(out[i:], b[i:])
	}
	n := int(out[len(out)-1])
	if n == 0 || n > aes.BlockSize || !bytes.Equal(out[len(out)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
		return nil, errUnreadable
	}
	return out[:len(out)-n], nil
}
