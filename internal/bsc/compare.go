package bsc

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mush0n/token-dna/internal/discovery"
	"github.com/mush0n/token-dna/internal/fees"
	"github.com/mush0n/token-dna/internal/indexer"
)

type PairResult struct {
	Source                          string
	Event                           *discovery.Event `json:"Event,omitempty"`
	Symbol, Quote, Pair, PairStatus string
	Fees                            *fees.Measurement `json:"Fees,omitempty"`
}

type Comparison struct {
	Index                       *indexer.Coverage `json:"Index,omitempty"`
	Discovery                   discovery.Coverage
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
		rows = append(rows, PairResult{Source: "getPair", Symbol: q[0], Quote: q[1], PairStatus: "UNKNOWN"})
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
	window := uint64(10000)
	if raw := os.Getenv("BSC_LOG_BLOCKS"); raw != "" {
		window, err = strconv.ParseUint(raw, 10, 64)
		if err != nil || window == 0 || window > 1000000 {
			return nil, errors.New("BSC_LOG_BLOCKS must be 1 to 1000000")
		}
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
		end, _ := strconv.ParseUint(s.Block[2:], 16, 64)
		start := uint64(0)
		if end >= window {
			start = end - window + 1
		}
		windowStart := start
		var indexed []discovery.Event
		if os.Getenv("TOKENDNA_DATABASE_URL") != "" {
			dbCtx, stopDB := context.WithTimeout(work, 5*time.Second)
			events, idx := indexer.Lookup(dbCtx, url.call, indexer.Scope(factory), s.Address, end)
			stopDB()
			indexed = events
			c.Index = &idx
			if idx.Status == "READY" && idx.First <= start && idx.Through >= start {
				start = idx.Through + 1
			}
		}
		if start <= end {
			logCtx, cancelLogs := context.WithTimeout(work, 12*time.Second)
			events, coverage := discovery.Scan(logCtx, url.call, factory, s.Address, start, end)
			cancelLogs()
			c.Discovery = coverage
			c.merge(events)
		} else {
			c.Discovery = discovery.Coverage{Status: "INDEX_COVERED", FromBlock: windowStart, ToBlock: end}
		}
		c.mergeSource(indexed, "PostgreSQL")
		rows = c.Pairs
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
				if row.Event != nil && candidate.Pair != row.Event.Pair {
					row.PairStatus = "UNKNOWN"
					return
				}
				row.Pair, row.PairStatus = candidate.Pair, candidate.PairStatus
				if row.PairStatus == "VERIFIED" {
					if row.Symbol == row.Quote {
						symbolCtx, cancel := context.WithTimeout(pairCtx, 3*time.Second)
						symbol := textField(url.field(symbolCtx, row.Quote, s.Block, "0x95d89b41"))
						cancel()
						if symbol != "" {
							row.Symbol = symbol
						}
					}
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

// Keep fallback candidates even on a successful scan: older pools may have
// been created before the configured log window.
func (c *Comparison) merge(events []discovery.Event) { c.mergeSource(events, "PairCreated") }
func (c *Comparison) mergeSource(events []discovery.Event, source string) {
	indices := make(map[string]int)
	for i, row := range c.Pairs {
		indices[row.Quote] = i
	}
	for _, event := range events {
		i, exists := indices[event.Quote]
		if !exists {
			if len(c.Pairs) >= 48 {
				c.Discovery.Omitted++
				continue
			}
			i = len(c.Pairs)
			c.Pairs = append(c.Pairs, PairResult{Symbol: event.Quote, Quote: event.Quote, PairStatus: "UNKNOWN"})
			indices[event.Quote] = i
		}
		c.Pairs[i].Source = source
		c.Pairs[i].Event = &event
	}
}
