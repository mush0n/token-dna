package bsc

import (
	"bytes"
	"context"
	"encoding/hex"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Metadata is optional. A missing or malformed getter must not invalidate fees.
func (url rpc) field(ctx context.Context, address, block, selector string) []byte {
	var raw string
	err := url.call(ctx, "eth_call", []any{map[string]string{"to": address, "data": selector}, block}, &raw)
	if err != nil || !strings.HasPrefix(raw, "0x") || len(raw) > 1026 {
		return nil
	}
	b, err := hex.DecodeString(raw[2:])
	if err != nil {
		return nil
	}
	return b
}

func textField(b []byte) string {
	switch {
	case len(b) == 32:
		b = bytes.TrimRight(b, "\x00")
	case len(b) >= 96 && len(b)%32 == 0 && new(big.Int).SetBytes(b[:32]).Cmp(big.NewInt(32)) == 0:
		n := new(big.Int).SetBytes(b[32:64])
		if !n.IsUint64() || n.Uint64() > uint64(len(b)-64) {
			return ""
		}
		b = b[64 : 64+n.Uint64()]
	default:
		return ""
	}
	if !utf8.Valid(b) || len(b) > 128 {
		return ""
	}
	for _, r := range string(b) {
		if !unicode.IsPrint(r) {
			return ""
		}
	}
	return strings.TrimSpace(string(b))
}

func (url rpc) metadata(ctx context.Context, s *Snapshot) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	read := func(id string) []byte { return url.field(ctx, s.Address, s.Block, id) }
	s.Symbol = textField(read("0x95d89b41"))
	s.Name = textField(read("0x06fdde03"))
	if d := read("0x313ce567"); len(d) == 32 && new(big.Int).SetBytes(d).BitLen() <= 8 {
		value := d[31]
		s.Decimals = &value
	}
	if n := read("0x18160ddd"); len(n) == 32 {
		s.TotalSupply = new(big.Int).SetBytes(n).String()
	}
}
