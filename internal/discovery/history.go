package discovery

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type Created struct {
	Token0, Token1, Pair, Hash string
	Block, Ordinal             uint64
}

// History fetches the entire factory, without a token topic. Indexing must
// never treat malformed responses or removed logs as a completed range.
func History(ctx context.Context, call Call, factory string, lo, hi uint64) ([]Created, error) {
	var logs []struct {
		logEntry
		BlockHash string
	}
	filter := map[string]any{"address": factory, "topics": []string{signature}, "fromBlock": fmt.Sprintf("0x%x", lo), "toBlock": fmt.Sprintf("0x%x", hi)}
	if err := call(ctx, "eth_getLogs", []any{filter}, &logs); err != nil {
		return nil, err
	}
	if logs == nil {
		return nil, errors.New("missing log array")
	}
	rows := make([]Created, 0, len(logs))
	for _, l := range logs {
		if len(l.Topics) != 3 || len(l.Topics[1]) != 66 || len(l.BlockHash) != 66 || !strings.HasPrefix(l.BlockHash, "0x") {
			return nil, errors.New("invalid log metadata")
		}
		a := wordAddress(l.Topics[1][2:])
		e, ok := l.decode(factory, a, 0, lo, hi)
		if !ok {
			return nil, errors.New("invalid PairCreated log")
		}
		n, err := strconv.ParseUint(l.Data[66:], 16, 63)
		if err != nil || n == 0 {
			return nil, errors.New("invalid pair ordinal")
		}
		rows = append(rows, Created{a, e.Quote, e.Pair, strings.ToLower(l.BlockHash), e.Block, n})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Ordinal < rows[j].Ordinal })
	return rows, nil
}
