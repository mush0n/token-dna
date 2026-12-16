package fees

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestMeasure(t *testing.T) {
	validator := "0x" + strings.Repeat("1", 40)
	token := "0x" + strings.Repeat("2", 40)
	pair := "0x" + strings.Repeat("3", 40)
	for _, tc := range []struct {
		name, encoded string
		success       bool
	}{
		{"normal", fmt.Sprintf("0x%064x%064x%064x%064x%064x%064x%064x", 32, 200, 200, 0, 128, 1, 0), true},
		{"zero", fmt.Sprintf("0x%064x%064x%064x%064x%064x%064x%064x", 32, 0, 0, 0, 128, 1, 0), true},
		{"failed", fmt.Sprintf("0x%064x%064x%064x%064x%064x%064x%064x%064x", 32, 0, 0, 0, 128, 2, 6, 7), false},
		{"bad offset", fmt.Sprintf("0x%064x%064x%064x%064x%064x%064x%064x", 32, 0, 0, 0, 96, 1, 0), false},
		{"empty", "0x", false}, {"rpc", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(_ context.Context, method string, args []any, out any) error {
				tx := args[0].(map[string]string)
				want := "0x01bb5ee9" + strings.Repeat("0", 24) + token[2:] + strings.Repeat("0", 24) + pair[2:] + strings.Repeat("0", 60) + "2710"
				if tc.name == "rpc" && strings.HasPrefix(tx["data"], "0x8b591057") {
					return errors.New("RPC failed")
				}
				if method != "eth_call" || args[1] != "0x11" || tx["to"] != validator || tx["data"] != want {
					t.Fatal(args)
				}
				if tc.encoded == "" {
					return errors.New("RPC failed")
				}
				*out.(*string) = tc.encoded
				return nil
			}
			m := Measure(context.Background(), call, validator, token, pair, "10000", "0x11")
			if (m.Rates != nil) != tc.success || (m.Status == "MEASURED") != tc.success {
				t.Fatal(m)
			}
			if tc.name == "normal" && *m.Rates != (Rates{200, 200, 0}) {
				t.Fatal(m)
			}
			if tc.name == "failed" && fmt.Sprint(m.Codes) != "[6 7]" {
				t.Fatal(m)
			}
		})
	}
}
func TestInvalidInputs(t *testing.T) {
	for _, v := range []string{"0", "-1", "0x11", "1.5", "", strings.Repeat("9", 78)} {
		if ValidAmount(v) {
			t.Fatal(v)
		}
	}
	if Measure(context.Background(), nil, "", "", "", "1", "0x11").Status != "UNKNOWN" {
		t.Fatal("missing validator")
	}
}

func TestFailedLegs(t *testing.T) {
	addr := "0x" + strings.Repeat("1", 40)
	for _, code := range []int{4, 5, 6, 7} {
		calls := 0
		call := func(_ context.Context, _ string, args []any, out any) error {
			calls++
			data := args[0].(map[string]string)["data"]
			if code == 5 && calls == 1 {
				return errors.New("revert")
			}
			prefix := "0x"
			if code == 5 {
				if !strings.HasPrefix(data, "0x8b591057") || args[1] != "0x20" {
					t.Fatal(args)
				}
				prefix = fmt.Sprintf("0x%064x%064x", 32, 1)
			}
			*out.(*string) = prefix + fmt.Sprintf("%064x%064x%064x%064x%064x%064x%064x", 32, 200, 300, 0, 128, 1, code)
			return nil
		}
		m := Measure(context.Background(), call, addr, addr, addr, "10000", "0x20")
		if m.Rates != nil {
			t.Fatal(m)
		}
		if code == 4 {
			if m.Status != "UNKNOWN" || m.Partial != nil {
				t.Fatal(m)
			}
			continue
		}
		p := m.Partial
		if m.Status != "TRANSFER_FAILED" || p == nil || (p.BuyBPS != nil) != (code != 5) || (p.SellBPS != nil) != (code == 7) || (p.ReferenceBPS != nil) != (code == 6) {
			t.Fatal(m)
		}
	}
}
