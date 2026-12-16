package report

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mush0n/token-dna/internal/app"
	"github.com/mush0n/token-dna/internal/bsc"
	"github.com/mush0n/token-dna/internal/fees"
)

func TestCompactComparison(t *testing.T) {
	c := &bsc.Comparison{Status: "INSUFFICIENT_DATA", Verified: 1, Measured: 1, Pairs: []bsc.PairResult{
		{Symbol: "WBNB", PairStatus: "ABSENT"},
		{Symbol: "CAKE", PairStatus: "VERIFIED", Fees: &fees.Measurement{Rates: &fees.Rates{SellBPS: 300}}},
	}}
	var out bytes.Buffer
	if err := Render(&out, app.Result{Snapshot: &bsc.Snapshot{Symbol: "BIB", Comparison: c}}, true); err != nil {
		t.Fatal(err)
	}
	visible, details, ok := strings.Cut(out.String(), "<details>")
	if !ok || !strings.Contains(visible, "BIB / CAKE") || strings.Contains(visible, "WBNB") || !strings.Contains(visible, "3.00%") || !strings.Contains(details, "WBNB") || !strings.Contains(details, "<summary>Raw JSON</summary><pre>") {
		t.Fatal(out.String())
	}
}

func TestFeeCardStates(t *testing.T) {
	for _, tc := range []struct {
		fees  *fees.Measurement
		label string
	}{
		{nil, "Not measured"},
		{&fees.Measurement{Status: "UNKNOWN", Reason: "RPC unavailable"}, "Unknown"},
		{&fees.Measurement{Status: "MEASURED", Rates: &fees.Rates{}}, "Measured"},
	} {
		s := &bsc.Snapshot{Symbol: "BIB", PairStatus: "VERIFIED", Quote: "USDT", Fees: tc.fees}
		var out bytes.Buffer
		if err := Render(&out, app.Result{Snapshot: s}, true); err != nil {
			t.Fatal(err)
		}
		visible, _, _ := strings.Cut(out.String(), "<details>")
		if !strings.Contains(visible, ">"+tc.label+"<") || strings.Contains(visible, "0.00%") != (tc.label == "Measured") {
			t.Fatal(tc.label)
		}
	}
}

func TestPairLogosByAddress(t *testing.T) {
	s := &bsc.Snapshot{
		Address: "0x3CB20d96E866D128BC469a6e66505d46D7F9BaBa", Symbol: "BIB",
		PairStatus: "VERIFIED", Quote: "0x55d398326f99059ff775485246999027b3197955",
	}
	var out bytes.Buffer
	if err := Render(&out, app.Result{Snapshot: s}, true); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "<img src=\"data:image/") != 2 || strings.Contains(out.String(), "#ZgotmplZ") {
		t.Fatal("missing embedded pair logos")
	}
	other := icon("0x"+strings.Repeat("0", 40), "BIB")
	if other.Image != "" || other.Initial != "B" {
		t.Fatal("unknown address should use an initial")
	}
}
