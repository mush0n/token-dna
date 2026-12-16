package report

import (
	"crypto/sha256"
	"fmt"
	"math"

	"github.com/mush0n/token-dna/internal/bsc"
)

// A deterministic set of tilted rings gives each pool a distinct print.
// Only the pool address affects the artwork. Fees are displayed separately.
type ring struct{ X, Y, Radius, Angle string }

func rings(pair string) []ring {
	seed := sha256.Sum256([]byte(pair))
	lobes := float64(2 + seed[0]%4)
	phase := float64(seed[1]) / 40
	lines := make([]ring, 96)
	num := func(v float64) string { return fmt.Sprintf("%.2f", v) }
	for i := range lines {
		a := float64(i) * 2 * math.Pi / float64(len(lines))
		twist := math.Cos(lobes*a + phase)
		radius := 66 + 9*twist
		lines[i] = ring{num(160 + radius*math.Cos(a)), num(113 + radius*math.Sin(a)), num(24 + 10*twist), num(a*180/math.Pi + 45*math.Sin(lobes*a+phase))}
	}
	return lines
}

func palette(row bsc.PairResult) string {
	switch row.Symbol {
	case "WBNB":
		return "sunset"
	case "USDT":
		return "lagoon"
	case "CAKE":
		return "orchid"
	}
	seed := sha256.Sum256([]byte(row.Pair))
	return []string{"orchid", "lagoon", "sunset", "iris", "berry"}[seed[2]%5]
}

func cards(s *bsc.Snapshot) []bsc.PairResult {
	if s.Comparison == nil {
		if s.PairStatus != "VERIFIED" {
			return nil
		}
		return []bsc.PairResult{{Symbol: s.Quote, Quote: s.Quote, Pair: s.Pair, PairStatus: s.PairStatus, Fees: s.Fees}}
	}
	var rows []bsc.PairResult
	for _, row := range s.Comparison.Pairs {
		if row.PairStatus == "VERIFIED" {
			rows = append(rows, row)
		}
	}
	return rows
}
