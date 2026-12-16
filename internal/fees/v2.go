// Package fees adapts TokenValidator's V2 ABI to a read-only measurement.
package fees

import (
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

type Rates struct{ BuyBPS, SellBPS, ReferenceBPS uint64 }
type Measurement struct {
	Validator, Amount, Status string
	Reason                    string   `json:"Reason,omitempty"`
	Codes                     []uint64 `json:"Codes,omitempty"`
	Rates                     *Rates   `json:"Rates,omitempty"`
}

type Call func(context.Context, string, []any, any) error

var address = regexp.MustCompile("^0x[0-9a-fA-F]{40}$")
var decimal = regexp.MustCompile("^[1-9][0-9]{0,77}$")

func ValidAmount(amount string) bool {
	if !decimal.MatchString(amount) {
		return false
	}
	n, ok := new(big.Int).SetString(amount, 10)
	return ok && n.BitLen() <= 256
}

func Measure(ctx context.Context, call Call, validator, token, pair, amount, block string) *Measurement {
	m := &Measurement{Amount: amount, Status: "UNKNOWN"}
	if !address.MatchString(validator) || validator == "0x"+strings.Repeat("0", 40) {
		m.Reason = "BSC_TOKEN_VALIDATOR missing or invalid"
		return m
	}
	m.Validator = validator
	if !address.MatchString(pair) || !address.MatchString(token) {
		m.Reason = "verified V2 pair required"
		return m
	}
	if !ValidAmount(amount) {
		m.Reason = "invalid raw amount"
		return m
	}
	n, _ := new(big.Int).SetString(amount, 10)
	// validateV2ByPool(address,address,uint256)
	data := fmt.Sprintf("0x01bb5ee9%064s%064s%064x", token[2:], pair[2:], n)
	var result string
	if call(ctx, "eth_call", []any{map[string]string{"to": validator, "data": data}, block}, &result) != nil {
		m.Reason = "validator call failed"
		return m
	}
	m.Rates, m.Codes = decode(result)
	switch {
	case m.Codes == nil:
		m.Reason = "malformed validator response"
	case m.Rates == nil:
		m.Reason = "validator reported an error"
	default:
		m.Status = "MEASURED"
	}
	return m
}

// The dynamic tuple is (uint256,uint256,uint256,uint8[]). Only [0] is success.
func decode(result string) (*Rates, []uint64) {
	if !strings.HasPrefix(result, "0x") || (len(result) != 2+7*64 && len(result) != 2+8*64) {
		return nil, nil
	}
	raw, err := hex.DecodeString(result[2:])
	if err != nil {
		return nil, nil
	}
	words := make([]uint64, len(raw)/32)
	for i := range words {
		v := new(big.Int).SetBytes(raw[i*32 : (i+1)*32])
		if !v.IsUint64() {
			return nil, nil
		}
		words[i] = v.Uint64()
	}
	if words[0] != 32 || words[4] != 128 || words[5] != uint64(len(words)-6) {
		return nil, nil
	}
	codes := words[6:]
	if len(codes) != 1 || codes[0] != 0 {
		return nil, codes
	}
	for _, bps := range words[1:4] {
		if bps > 10000 {
			return nil, nil
		}
	}
	return &Rates{words[1], words[2], words[3]}, codes
}
