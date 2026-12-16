package bsc

import (
	"context"
	"os"

	"github.com/mush0n/token-dna/internal/indexer"
)

func Backfill(ctx context.Context, cfg indexer.Config) error {
	node := rpc(os.Getenv("BSC_RPC_URL"))
	if node == "" {
		node = "https://bsc-dataseed.bnbchain.org"
	}
	logs := rpc(os.Getenv("BSC_LOG_RPC_URL"))
	if logs == "" {
		logs = node
	}
	cfg.Factory = factory
	return indexer.Run(ctx, cfg, node.call, logs.call)
}
