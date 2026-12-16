package bsc

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mush0n/token-dna/internal/fees"
)

type PairResult struct {
	Symbol, Quote, Pair, PairStatus string
	Fees                            *fees.Measurement `json:"Fees,omitempty"`
}

type Comparison struct {
	Amount, Status              string
	Verified, Measured, Unknown int
	Spread                      *fees.Rates `json:"Spread,omitempty"`
	Pairs                       []PairResult
}

// The factory identifies a pair by both tokens. Keep discovery bounded and
// deterministic, including absent and unresolved lookups in the report.
func candidates(token, extra string) ([]PairResult, error) {
	quotes := [][2]string{
		{"WBNB", wbnb},
		{"USDT", "0x55d398326f99059ff775485246999027b3197955"},
		{"USDC", "0x8ac76a51cc950d9822d68b83fe1ad97b32cd580d"},
		{"BUSD", "0xe9e7cea3dedca5984780bafc599bd69add087d56"},
		{"FDUSD", "0xc5f0f7b66764f6ec8c8dff7ba683102295e16409"},
		{"CAKE", "0x0e09fabb73bd3ade0a17ecc321fd13a19e81ce82"},
	}
	if extra != "" {
		for _, addr := range strings.Split(extra, ",") {
			addr = strings.ToLower(strings.TrimSpace(addr))
			if !addressRE.MatchString(addr) || addr == "0x"+strings.Repeat("0", 40) {
				return nil, errors.New("invalid BSC_EXTRA_QUOTES")
			}
			quotes = append(quotes, [2]string{addr, addr})
		}
	}
	seen := map[string]bool{strings.ToLower(token): true}
	var rows []PairResult
	for _, q := range quotes {
		if seen[q[1]] {
			continue
		}
		seen[q[1]] = true
		rows = append(rows, PairResult{Symbol: q[0], Quote: q[1], PairStatus: "UNKNOWN"})
	}
	if len(rows) > 16 {
		return nil, errors.New("BSC_EXTRA_QUOTES exceeds 16 total candidates")
	}
	return rows, nil
}

func Compare(ctx context.Context, addr, amount string) (*Snapshot, error) {
	if amount == "" {
		amount = "10000"
	}
	if !addressRE.MatchString(addr) || !fees.ValidAmount(amount) {
		return nil, ErrInput
	}
	rows, err := candidates(addr, os.Getenv("BSC_EXTRA_QUOTES"))
	if err != nil {
		return nil, err
	}
	validator := os.Getenv("BSC_TOKEN_VALIDATOR")
	ctx, cancel := context.WithTimeout(ctx, 115*time.Second)
	defer cancel()
	return pinned(ctx, addr, func(url rpc, s *Snapshot) {
		c := &Comparison{Amount: amount, Pairs: rows}
		s.Comparison = c
		// Reserve time for the closing block hash check, even on a slow fork.
		work, stop := context.WithTimeout(ctx, 105*time.Second)
		defer stop()
		var wg sync.WaitGroup
		slots := make(chan struct{}, 3)
		for i := range rows {
			wg.Add(1)
			go func(row *PairResult) {
				defer wg.Done()
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-work.Done():
					return
				}
				pairCtx, done := context.WithTimeout(work, 75*time.Second)
				defer done()
				candidate := Snapshot{Address: s.Address, Quote: row.Quote, Block: s.Block, PairStatus: "UNKNOWN"}
				url.pair(pairCtx, &candidate)
				row.Pair, row.PairStatus = candidate.Pair, candidate.PairStatus
				if row.PairStatus == "VERIFIED" {
					row.Fees = fees.Measure(pairCtx, url.call, validator, s.Address, row.Pair, amount, s.Block)
				}
			}(&rows[i])
		}
		wg.Wait()
		c.summarize()
	})
}

func (c *Comparison) summarize() {
	c.Status = "INSUFFICIENT_DATA"
	var low, high fees.Rates
	for _, row := range c.Pairs {
		if row.PairStatus == "ABSENT" {
			continue
		}
		if row.PairStatus != "VERIFIED" {
			c.Unknown++
			continue
		}
		c.Verified++
		if row.Fees == nil || row.Fees.Status != "MEASURED" || row.Fees.Rates == nil {
			c.Unknown++
			continue
		}
		r := *row.Fees.Rates
		if c.Measured == 0 {
			low, high = r, r
		}
		c.Measured++
		low.BuyBPS = min(low.BuyBPS, r.BuyBPS)
		low.SellBPS = min(low.SellBPS, r.SellBPS)
		low.ReferenceBPS = min(low.ReferenceBPS, r.ReferenceBPS)
		high.BuyBPS = max(high.BuyBPS, r.BuyBPS)
		high.SellBPS = max(high.SellBPS, r.SellBPS)
		high.ReferenceBPS = max(high.ReferenceBPS, r.ReferenceBPS)
	}
	if c.Measured < 2 {
		return
	}
	c.Spread = &fees.Rates{BuyBPS: high.BuyBPS - low.BuyBPS, SellBPS: high.SellBPS - low.SellBPS, ReferenceBPS: high.ReferenceBPS - low.ReferenceBPS}
	c.Status = "SAME"
	if low != high {
		c.Status = "DIFFERENT"
	}
}
