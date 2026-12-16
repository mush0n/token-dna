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
