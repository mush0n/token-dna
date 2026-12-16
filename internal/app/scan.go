package app

import (
	"context"
	"errors"
	"io"

	"github.com/mush0n/token-dna/internal/analysis"
	"github.com/mush0n/token-dna/internal/bsc"
)

type Result struct {
	analysis.Result
	Snapshot *bsc.Snapshot `json:"Snapshot,omitempty"`
}

type Request struct {
	Mode, Address, Quote, Amount string
	Input                        io.Reader
}

func Run(ctx context.Context, req Request) (Result, error) {
	if req.Mode == "compare" {
		if req.Quote != "" {
			return Result{}, bsc.ErrInput
		}
		s, err := bsc.Compare(ctx, req.Address, req.Amount)
		if err != nil {
			return Result{}, err
		}
		return Result{Result: analysis.Evaluate(nil, nil), Snapshot: s}, nil
	}
	if req.Mode == "bsc" {
		s, e := bsc.Collect(ctx, req.Address, req.Quote, req.Amount)
		if e != nil {
			return Result{}, e
		}
		return Result{Result: analysis.Evaluate(nil, nil), Snapshot: s}, nil
	}
	src, e := io.ReadAll(io.LimitReader(req.Input, 262145))
	if e != nil || len(src) == 0 || len(src) > 262144 {
		return Result{}, errors.New("expected 1–262144 bytes")
	}
	if req.Mode == "replay" {
		r, err := analysis.ReplayJSON(src)
		return Result{Result: r}, err
	}
	report := analysis.Scan(ctx, src)
	return Result{Result: analysis.Evaluate(nil, &report)}, nil
}
