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

// A nil leg has no valid numeric result. Codes distinguish failed from untested legs.
type PartialRates struct{ BuyBPS, SellBPS, ReferenceBPS *uint64 }

type Measurement struct {
	Partial                   *PartialRates `json:"Partial,omitempty"`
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
	probe := func(payload string) error {
		return call(ctx, "eth_call", []any{map[string]string{"to": validator, "data": payload}, block}, &result)
	}
	if probe(data) != nil {
		// The single-call ABI can revert before the callback. The one-pool
		// batch ABI converts that revert to a typed error at the same block.
		batch := fmt.Sprintf("0x8b591057%064x%064x%064x%064x%064x%064s%064x%064s", 128, 192, n, 10000000, 1, token[2:], 1, pair[2:])
		if ctx.Err() != nil || probe(batch) != nil {
			m.Reason = "validator call failed"
			return m
		}
		prefix := fmt.Sprintf("0x%064x%064x", 32, 1)
		if !strings.HasPrefix(result, prefix) {
			m.Reason = "malformed validator response"
			return m
		}
		result = "0x" + result[len(prefix):]
	}
	rates, codes := decode(result)
	m.Codes = codes
	if rates == nil {
		m.Reason = "malformed validator response"
		return m
	}
	switch codes[0] {
	case 0:
		m.Status = "MEASURED"
		m.Rates = rates
	case 5:
		m.Status = "TRANSFER_FAILED"
		m.Reason = "Pool to validator failed"
		m.Partial = &PartialRates{}
	case 6, 7:
		m.Status = "TRANSFER_FAILED"
		m.Partial = &PartialRates{BuyBPS: &rates.BuyBPS}
		switch {
		case len(codes) == 2:
			m.Reason = "Sell and reference transfers failed"
		case codes[0] == 6:
			m.Reason = "Transfer back to pool failed"
			m.Partial.ReferenceBPS = &rates.ReferenceBPS
		default:
			m.Reason = "Reference transfer failed"
			m.Partial.SellBPS = &rates.SellBPS
		}
	case 4:
		m.Reason = "Insufficient liquidity"
	default:
		m.Reason = "validator reported an error"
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
	if len(codes) == 2 && (codes[0] != 6 || codes[1] != 7) || codes[0] > 8 {
		return nil, nil
	}
	for _, bps := range words[1:4] {
		if bps > 10000 {
			return nil, nil
		}
	}
	return &Rates{words[1], words[2], words[3]}, codes
}
