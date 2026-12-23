package miiotest

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/binary"
)

// This is written apart from the driver's codec on purpose: with shared code, one mistake would agree with itself.

const (
	magic      = 0x2131
	headerSize = 32
)

type keys struct {
	token, iv []byte
	block     cipher.Block
}

func newKeys(token []byte) keys {
	key := md5.Sum(token)
	iv := md5.Sum(append(key[:], token...))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err) // an MD5 sum always has the length of an AES key
	}
	return keys{token: token, iv: iv[:], block: block}
}

func header(length int, device, stamp uint32) []byte {
	h := binary.BigEndian.AppendUint16(nil, magic)
	h = binary.BigEndian.AppendUint16(h, uint16(length))
	h = binary.BigEndian.AppendUint32(h, 0)
	h = binary.BigEndian.AppendUint32(h, device)
	return binary.BigEndian.AppendUint32(h, stamp)
}

func (k keys) sum(start, body []byte) []byte {
	s := md5.Sum(bytes.Join([][]byte{start, k.token, body}, nil))
	return s[:]
}

func (k keys) encrypt(device, stamp uint32, text []byte) []byte {
	pad := 16 - len(text)%16
	text = append(text, bytes.Repeat([]byte{byte(pad)}, pad)...)
	cipher.NewCBCEncrypter(k.block, k.iv).CryptBlocks(text, text)
	start := header(headerSize+len(text), device, stamp)
	return bytes.Join([][]byte{start, k.sum(start, text), text}, nil)
}

// decrypt returns the text and stamp of a request, or false for one that a device ignores.
func (k keys) decrypt(packet []byte) (text []byte, stamp uint32, ok bool) {
	if len(packet) <= headerSize || len(packet)%16 != 0 || int(binary.BigEndian.Uint16(packet[2:])) != len(packet) ||
		!bytes.Equal(packet[16:headerSize], k.sum(packet[:16], packet[headerSize:])) {
		return nil, 0, false
	}
	text = make([]byte, len(packet)-headerSize)
	cipher.NewCBCDecrypter(k.block, k.iv).CryptBlocks(text, packet[headerSize:])
	pad := int(text[len(text)-1])
	if pad < 1 || pad > 16 {
		return nil, 0, false
	}
	// Some clients end the text with a zero byte, as some devices do.
	return bytes.TrimRight(text[:len(text)-pad], "\x00"), binary.BigEndian.Uint32(packet[12:]), true
}
