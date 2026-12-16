package bsc

import (
	"context"
	"strings"
	"testing"

	"github.com/mush0n/token-dna/internal/discovery"
	"github.com/mush0n/token-dna/internal/fees"
)

func TestComparison(t *testing.T) {
	measured := func(b, s, r uint64) PairResult {
		return PairResult{PairStatus: "VERIFIED", Fees: &fees.Measurement{Status: "MEASURED", Rates: &fees.Rates{BuyBPS: b, SellBPS: s, ReferenceBPS: r}}}
	}
	absent := PairResult{PairStatus: "ABSENT"}
	failed := PairResult{PairStatus: "VERIFIED", Fees: &fees.Measurement{Status: "UNKNOWN"}}
	unknown := PairResult{PairStatus: "UNKNOWN"}
	zero := measured(0, 0, 0)
	for _, tc := range []struct {
		name              string
		pairs             []PairResult
		status            string
		measured, unknown int
		spread            *fees.Rates
	}{
		{"empty", []PairResult{absent}, "INSUFFICIENT_DATA", 0, 0, nil},
		{"partial", []PairResult{failed, zero, absent, unknown}, "INSUFFICIENT_DATA", 1, 2, nil},
		{"zero", []PairResult{zero, zero, failed}, "SAME", 2, 1, &fees.Rates{}},
		{"spread", []PairResult{measured(20, 30, 0), measured(5, 80, 2), measured(10, 15, 1), failed}, "DIFFERENT", 3, 1, &fees.Rates{BuyBPS: 15, SellBPS: 65, ReferenceBPS: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Comparison{Pairs: tc.pairs}
			c.summarize()
			if c.Status != tc.status || c.Measured != tc.measured || c.Unknown != tc.unknown || (c.Spread == nil) != (tc.spread == nil) || c.Spread != nil && *c.Spread != *tc.spread {
				t.Fatal(c)
			}
		})
	}
}

func TestCandidates(t *testing.T) {
	extra := "0x" + strings.Repeat("a", 40)
	rows, err := candidates(wbnb, wbnb+","+extra+","+extra)
	if err != nil || len(rows) != 6 || rows[0].Symbol != "USDT" || rows[5].Quote != extra {
		t.Fatal(rows, err)
	}
	if _, err := candidates(wbnb, "invalid"); err == nil {
		t.Fatal("invalid quote accepted")
	}
	if _, err := Compare(context.Background(), wbnb, "0"); err != ErrInput {
		t.Fatal(err)
	}
}

func TestMergeEventAndFallback(t *testing.T) {
	rows, err := candidates("0x"+strings.Repeat("1", 40), "")
	if err != nil {
		t.Fatal(err)
	}
	c := Comparison{Pairs: rows}
	c.merge([]discovery.Event{{Quote: wbnb, Block: 10}, {Quote: "0x" + strings.Repeat("2", 40), Block: 20}})
	if len(c.Pairs) != 7 || c.Pairs[0].Symbol != "WBNB" || c.Pairs[0].Event.Block != 10 || c.Pairs[6].Event.Block != 20 || c.Pairs[1].Source != "getPair" {
		t.Fatal(c.Pairs)
	}
}
