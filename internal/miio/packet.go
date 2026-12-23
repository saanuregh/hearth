package miio

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/saanuregh/hearth/internal/home"
)

// A packet is a header of 32 bytes and an encrypted payload. The header holds, in big endian: magic (2 bytes), length of
// the whole packet (2), unknown (4), device id (4), stamp (4) and checksum (16).
const (
	magic      = 0x2131
	headerSize = 32
)

// helloPacket asks a device for its id and stamp. It needs no token.
var helloPacket = append([]byte{0x21, 0x31, 0, headerSize}, bytes.Repeat([]byte{0xff}, headerSize-4)...)

var errInvalid = errors.New("the packet is not valid for this token")

// codec seals and opens packets with one token.
type codec struct {
	token []byte
	block cipher.Block
	iv    []byte
}

func newCodec(token string) (*codec, error) {
	raw, err := hex.DecodeString(token)
	if err != nil || len(raw) != md5.Size {
		// The error of hex names a character of the token, so it is left out.
		return nil, fmt.Errorf("the token must be 32 hexadecimal digits: %w", home.ErrWrongKey)
	}
	key := md5.Sum(raw)
	iv := md5.Sum(append(key[:], raw...))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("prepare the cipher: %w", err)
	}
	return &codec{token: raw, block: block, iv: iv[:]}, nil
}

func (c *codec) checksum(header, body []byte) []byte {
	h := md5.New()
	h.Write(header[:16])
	h.Write(c.token)
	h.Write(body)
	return h.Sum(nil)
}

func (c *codec) seal(device, stamp uint32, payload []byte) []byte {
	pad := aes.BlockSize - len(payload)%aes.BlockSize
	body := append(bytes.Clone(payload), bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(c.block, c.iv).CryptBlocks(body, body)

	header := make([]byte, headerSize, headerSize+len(body))
	binary.BigEndian.PutUint16(header, magic)
	binary.BigEndian.PutUint16(header[2:], uint16(headerSize+len(body)))
	binary.BigEndian.PutUint32(header[8:], device)
	binary.BigEndian.PutUint32(header[12:], stamp)
	copy(header[16:], c.checksum(header, body))
	return append(header, body...)
}

// open checks and decrypts a packet. Any fault in it is errInvalid.
func (c *codec) open(packet []byte) ([]byte, error) {
	if !framed(packet) || len(packet) == headerSize || len(packet)%aes.BlockSize != 0 {
		return nil, errInvalid
	}
	header, body := packet[:headerSize], bytes.Clone(packet[headerSize:])
	if !bytes.Equal(header[16:], c.checksum(header, body)) {
		return nil, errInvalid
	}
	cipher.NewCBCDecrypter(c.block, c.iv).CryptBlocks(body, body)
	pad := int(body[len(body)-1])
	if pad < 1 || pad > aes.BlockSize || !bytes.Equal(body[len(body)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, errInvalid
	}
	// Some devices end the text with a zero byte, as in C.
	return bytes.TrimRight(body[:len(body)-pad], "\x00"), nil
}

// framed reports whether the magic and the length fit.
func framed(packet []byte) bool {
	return len(packet) >= headerSize && binary.BigEndian.Uint16(packet) == magic &&
		int(binary.BigEndian.Uint16(packet[2:])) == len(packet)
}

// identity is the device id and stamp of a packet.
func identity(packet []byte) (device, stamp uint32) {
	return binary.BigEndian.Uint32(packet[8:]), binary.BigEndian.Uint32(packet[12:])
}
