// Package discovery resolves V2 quote candidates from indexed PairCreated logs.
package discovery

import (
	"context"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

const signature = "0x0d3648bd0f6ba80134a33ba9275ac585d9d315f0ad8355cddefde31afa28d0e9"
const chunk = 2000

type Call func(context.Context, string, []any, any) error

type Event struct {
	Quote, Pair string
	Block       uint64
}

type Coverage struct {
	FromBlock, ToBlock                uint64
	Status                            string
	Completed, Failed, Found, Omitted int
}

type logEntry struct {
	Address, Data, BlockNumber string
	Topics                     []string
	Removed                    bool
}

func wordAddress(word string) string {
	if len(word) != 64 || !strings.HasPrefix(word, strings.Repeat("0", 24)) || word == strings.Repeat("0", 64) {
		return ""
	}
	if _, err := hex.DecodeString(word); err != nil {
		return ""
	}
	return "0x" + strings.ToLower(word[24:])
}

func (l logEntry) decode(factory, token string, position int, lo, hi uint64) (Event, bool) {
	if l.Removed || !strings.EqualFold(l.Address, factory) || len(l.Topics) != 3 || !strings.EqualFold(l.Topics[0], signature) ||
		!strings.HasPrefix(l.BlockNumber, "0x") || !strings.HasPrefix(l.Data, "0x") || len(l.Data) != 130 {
		return Event{}, false
	}
	block, err := strconv.ParseUint(l.BlockNumber[2:], 16, 64)
	if err != nil || block < lo || block > hi {
		return Event{}, false
	}
	var tokens [2]string
	for i, topic := range l.Topics[1:] {
		if len(topic) != 66 || !strings.HasPrefix(topic, "0x") {
			return Event{}, false
		}
		tokens[i] = wordAddress(topic[2:])
	}
	pair := wordAddress(l.Data[2:66])
	if _, err := hex.DecodeString(l.Data[66:]); err != nil || tokens[0] == "" || tokens[1] == "" || tokens[0] >= tokens[1] || tokens[position] != token || pair == "" {
		return Event{}, false
	}
	return Event{tokens[1-position], pair, block}, true
}

// Scan reads newest ranges first. A failed query leaves a visible gap.
// A V2 factory can have only one pair for each unordered token combination.
func Scan(ctx context.Context, call Call, factory, token string, from, to uint64) ([]Event, Coverage) {
	coverage := Coverage{FromBlock: from, ToBlock: to, Status: "UNAVAILABLE"}
	if from > to || len(token) != 42 {
		return nil, coverage
	}
	token = strings.ToLower(token)
	topic := "0x" + strings.Repeat("0", 24) + token[2:]
	seen := make(map[string]Event)
	var query func(uint64, uint64, int, bool)
	query = func(lo, hi uint64, pos int, retry bool) {
		topics := []any{signature, nil, nil}
		topics[pos+1] = topic
		filter := map[string]any{"address": factory, "topics": topics, "fromBlock": fmt.Sprintf("0x%x", lo), "toBlock": fmt.Sprintf("0x%x", hi)}
		var logs []logEntry
		if ctx.Err() != nil || call(ctx, "eth_getLogs", []any{filter}, &logs) != nil {
			if retry && lo < hi && ctx.Err() == nil {
				mid := lo + (hi-lo)/2
				query(mid+1, hi, pos, false)
				query(lo, mid, pos, false)
				return
			}
			coverage.Failed++
			return
		}
		invalid := false
		for _, l := range logs {
			if l.Removed {
				continue
			}
			event, ok := l.decode(factory, token, pos, lo, hi)
			if !ok {
				invalid = true
				continue
			}
			if prior, exists := seen[event.Quote]; exists && prior != event {
				invalid = true
				continue
			}
			seen[event.Quote] = event
		}
		if invalid {
			coverage.Failed++
		} else {
			coverage.Completed++
		}
	}
	for hi := to; ; {
		lo := from
		if hi-from >= chunk {
			lo = hi - chunk + 1
		}
		for pos := 0; pos < 2; pos++ {
			query(lo, hi, pos, true)
		}
		if lo == from || ctx.Err() != nil || coverage.Completed == 0 && len(seen) == 0 {
			break
		}
		hi = lo - 1
	}
	if coverage.Failed == 0 && ctx.Err() == nil {
		coverage.Status = "WINDOW_SCANNED"
	} else if coverage.Completed > 0 || len(seen) > 0 {
		coverage.Status = "PARTIAL"
	}
	events := make([]Event, 0, len(seen))
	for _, e := range seen {
		events = append(events, e)
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].Block != events[j].Block {
			return events[i].Block > events[j].Block
		}
		return events[i].Quote < events[j].Quote
	})
	coverage.Found = len(events)
	return events, coverage
}
