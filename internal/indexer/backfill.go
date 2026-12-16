package indexer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"time"

	"github.com/mush0n/token-dna/internal/discovery"
)

const DeployBlock uint64 = 6809737

type Config struct {
	Factory           string
	Start, End, Chunk uint64
	Delay             time.Duration
}

var hashPattern = regexp.MustCompile("^0x[0-9a-fA-F]{64}$")

func header(ctx context.Context, call discovery.Call, n uint64) (string, error) {
	var h struct{ Number, Hash string }
	tag := fmt.Sprintf("0x%x", n)
	if err := call(ctx, "eth_getBlockByNumber", []any{tag, false}, &h); err != nil {
		return "", err
	}
	if h.Number != tag || !hashPattern.MatchString(h.Hash) {
		return "", fmt.Errorf("invalid header at %d", n)
	}
	return h.Hash, nil
}

func advance(cp Checkpoint, from, to uint64, hash string, rows []discovery.Created) (Checkpoint, error) {
	if cp.Next != 0 && cp.Next != from || to < from {
		return cp, errors.New("invalid checkpoint range")
	}
	if cp.Next == 0 {
		cp.First = from
	}
	block := from
	for _, r := range rows {
		if r.Block < block || r.Block > to || !hashPattern.MatchString(r.Hash) || r.Block == to && r.Hash != hash {
			return cp, errors.New("inconsistent event block")
		}
		if cp.Ordinal == 0 && cp.First > DeployBlock {
			cp.Ordinal = r.Ordinal - 1
		}
		if r.Ordinal != cp.Ordinal+1 {
			return cp, fmt.Errorf("non-contiguous pair ordinal: expected %d, got %d", cp.Ordinal+1, r.Ordinal)
		}
		cp.Ordinal = r.Ordinal
		block = r.Block
	}
	cp.Next = to + 1
	cp.Hash = hash
	return cp, nil
}

func Run(ctx context.Context, cfg Config, call, logs discovery.Call) error {
	if cfg.Chunk < 1 || cfg.Chunk > 10000 || cfg.Delay < 0 {
		return errors.New("use chunk 1..10000 and nonnegative delay")
	}
	for _, rpc := range []discovery.Call{call, logs} {
		var chain string
		if err := rpc(ctx, "eth_chainId", []any{}, &chain); err != nil {
			return err
		}
		if chain != "0x38" {
			return errors.New("expected BSC chain 56")
		}
	}
	var head string
	if err := call(ctx, "eth_blockNumber", []any{}, &head); err != nil {
		return err
	}
	n, err := strconv.ParseUint(head, 0, 63)
	if err != nil || n < 15 {
		return errors.New("invalid chain head")
	}
	if cfg.End == 0 {
		cfg.End = n - 15
	}
	if cfg.End > n-15 {
		return errors.New("end must be at least 15 blocks behind head")
	}
	db, err := Open()
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err = db.ExecContext(ctx, schema); err != nil {
		return err
	}
	scope := Scope(cfg.Factory)
	cp, err := checkpoint(ctx, db, scope)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	from := cp.Next
	if from == 0 {
		from = cfg.Start
		if from == 0 {
			from = DeployBlock
		}
		if from < DeployBlock || from > cfg.End {
			return errors.New("invalid start block")
		}
	} else {
		if cfg.Start != 0 && cfg.Start != cp.First {
			return errors.New("start differs from saved history; use another namespace")
		}
		h, err := header(ctx, call, from-1)
		if err != nil {
			return err
		}
		if h != cp.Hash {
			return errors.New("checkpoint hash mismatch; verify RPC or rebuild in a fresh namespace")
		}
	}
	log.Printf("next=%d target=%d last_ordinal=%d", from, cfg.End, cp.Ordinal)
	for from <= cfg.End {
		to := min(from+cfg.Chunk-1, cfg.End)
		next, count, err := batch(ctx, cfg, call, logs, db, cp, from, to)
		if err != nil {
			return fmt.Errorf("range %d..%d (resume at %d): %w", from, to, from, err)
		}
		log.Printf("committed=%d..%d pairs=%d next=%d last_ordinal=%d", from, to, count, next.Next, next.Ordinal)
		cp, from = next, next.Next
		if from <= cfg.End && cfg.Delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(cfg.Delay):
			}
		}
	}
	return nil
}

func batch(ctx context.Context, cfg Config, call, logs discovery.Call, db *sql.DB, cp Checkpoint, from, to uint64) (Checkpoint, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	h, err := header(ctx, call, to)
	if err != nil {
		return cp, 0, err
	}
	if cp.Next != 0 {
		previous, e := header(ctx, call, from-1)
		if e != nil {
			return cp, 0, e
		}
		if previous != cp.Hash {
			return cp, 0, errors.New("previous checkpoint hash changed")
		}
	}
	rows, err := discovery.History(ctx, logs, cfg.Factory, from, to)
	if err != nil {
		return cp, 0, err
	}
	check, err := header(ctx, logs, to)
	if err != nil {
		return cp, 0, err
	}
	if check != h {
		return cp, 0, errors.New("RPC block hash mismatch")
	}
	next, err := advance(cp, from, to, h, rows)
	if err != nil {
		return cp, 0, err
	}
	return next, len(rows), commit(ctx, db, Scope(cfg.Factory), cp, next, rows)
}
