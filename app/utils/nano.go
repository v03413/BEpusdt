package utils

import (
	"bytes"
	"strings"

	"golang.org/x/crypto/blake2b"
)

// Nano 地址使用自定义 base32 字母表：前缀 nano_（旧前缀 xrb_）+ 52 位公钥 + 8 位校验和
const nanoAlphabet = "13456789abcdefghijkmnopqrstuwxyz"

// IsValidNanoAddress 校验 Nano (XNO) 地址格式与校验和
func IsValidNanoAddress(address string) bool {
	var body string
	switch {
	case strings.HasPrefix(address, "nano_"):
		body = address[5:]
	case strings.HasPrefix(address, "xrb_"):
		body = address[4:]
	default:
		return false
	}
	if len(body) != 60 || (body[0] != '1' && body[0] != '3') {
		return false
	}

	// 60 个字符共 300 bit：前 4 bit 填充为 0，随后 256 bit 公钥，最后 40 bit 校验和
	bits := make([]byte, 0, 300)
	for i := 0; i < len(body); i++ {
		v := strings.IndexByte(nanoAlphabet, body[i])
		if v < 0 {
			return false
		}
		for b := 4; b >= 0; b-- {
			bits = append(bits, byte(v>>b)&1)
		}
	}
	for _, b := range bits[:4] {
		if b != 0 {
			return false
		}
	}

	pack := func(bs []byte) []byte {
		out := make([]byte, len(bs)/8)
		for i := range out {
			for j := 0; j < 8; j++ {
				out[i] = out[i]<<1 | bs[i*8+j]
			}
		}
		return out
	}
	pub := pack(bits[4:260])
	sum := pack(bits[260:])

	h, err := blake2b.New(5, nil)
	if err != nil {
		return false
	}
	h.Write(pub)
	want := h.Sum(nil)
	for i, j := 0, len(want)-1; i < j; i, j = i+1, j-1 {
		want[i], want[j] = want[j], want[i]
	}

	return bytes.Equal(sum, want)
}

// NanoNormalizeAddress 将旧前缀 xrb_ 统一为 nano_，节点 RPC 返回的都是 nano_
func NanoNormalizeAddress(address string) string {
	if strings.HasPrefix(address, "xrb_") {
		return "nano_" + address[4:]
	}

	return address
}
