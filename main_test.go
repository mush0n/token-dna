package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/mush0n/token-dna/internal/analysis"
)

func TestScan(t *testing.T) {
	for _, name := range []string{"Pool", "Wallet", "Plain", "Rename", "Broken", "Order"} {
		file := name
		if name == "Rename" || name == "Broken" || name == "Order" {
			file = "Pool"
		}
		b, e := os.ReadFile("fixtures/" + file + ".sol")
		if e != nil {
			t.Fatal(e)
		}
		s := string(b)
		switch name {
		case "Rename":
			s = strings.NewReplacer("pair", "x", "ledger", "y", "move", "z", "cut", "w").Replace(s)
		case "Broken":
			s = "bad source"
		case "Order":
			s = strings.Replace(strings.Replace(s, "Pool(to).sync();", "", 1), "uint cut", "Pool(to).sync(); uint cut", 1)
		}
		r := analysis.Scan(context.Background(), []byte(s))
		want := "UNKNOWN"
		if name == "Pool" || name == "Rename" {
			want = "DETECTED"
			if r.RatePercent == nil || *r.RatePercent != 30 {
				t.Errorf("%s %+v", name, r)
			}
		}
		if r.Status != want || r.Activation != "UNKNOWN" || (r.Error != "") != (name == "Broken") {
			t.Errorf("%s %+v", name, r)
		}
	}
}
