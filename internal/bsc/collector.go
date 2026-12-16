package bsc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mush0n/token-dna/internal/fees"
)

const (
	factory = "0xca143ce32fe78f1f7019d7d551a6402fc5350c73"
	wbnb    = "0xbb4cdb9cbd36b01bd1cbaebf2de08d9173bc095c"
)

var ErrInput = errors.New("expected distinct token and quote addresses and an optional positive uint256 amount")
var addressRE = regexp.MustCompile("^0x[0-9a-fA-F]{40}$")
var hashRE = regexp.MustCompile("^0x[0-9a-fA-F]{64}$")

type Verification struct {
	RuntimeMatch, Contract, CompilerVersion, SourcesSHA256 string
	Files                                                  int
}
type Snapshot struct {
	Name, Symbol                                                            string
	Decimals                                                                *uint8
	Comparison                                                              *Comparison       `json:"Comparison,omitempty"`
	Fees                                                                    *fees.Measurement `json:"Fees,omitempty"`
	Verification                                                            *Verification
	TotalSupply, PairBalance, PairReserve                                   string
	ChainID                                                                 int
	Address, Quote, Block, BlockHash, CodeSHA256, Factory, Pair, PairStatus string
}

func (url rpc) pair(ctx context.Context, s *Snapshot) {
	data := "0xe6a43905" + strings.Repeat("0", 24) + s.Address[2:] + strings.Repeat("0", 24) + s.Quote[2:]
	p, err := url.readAddress(ctx, factory, data, s.Block)
	if err != nil {
		return
	}
	if p == "0x"+strings.Repeat("0", 40) {
		s.PairStatus = "ABSENT"
		return
	}
	a, b := s.Address, s.Quote
	if a > b {
		a, b = b, a
	}
	for _, check := range [][2]string{{"0x0dfe1681", a}, {"0xd21220a7", b}, {"0xc45a0155", factory}} {
		v, err := url.readAddress(ctx, p, check[0], s.Block)
		if err != nil || v != check[1] {
			return
		}
	}
	s.Pair = p
	s.PairStatus = "VERIFIED"
}
func Collect(ctx context.Context, addr, quote, amount string) (*Snapshot, error) {
	return collect(ctx, addr, quote, amount, "https://sourcify.dev/server/v2/contract/56/")
}
func collect(ctx context.Context, addr, quote, amount, base string) (*Snapshot, error) {
	if amount != "" && !fees.ValidAmount(amount) {
		return nil, ErrInput
	}
	if quote == "" {
		quote = wbnb
	}
	if !addressRE.MatchString(addr) || !addressRE.MatchString(quote) || strings.EqualFold(addr, quote) {
		return nil, ErrInput
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	s, err := pinned(ctx, addr, func(url rpc, s *Snapshot) {
		s.Quote = strings.ToLower(quote)
		s.PairStatus = "UNKNOWN"
		url.pair(ctx, s)
		url.accounting(ctx, s)
		if amount != "" {
			probeCtx, cancelProbe := context.WithTimeout(ctx, 4*time.Second)
			s.Fees = fees.Measure(probeCtx, url.call, os.Getenv("BSC_TOKEN_VALIDATOR"), s.Address, s.Pair, amount, s.Block)
			cancelProbe()
		}
	})
	if err != nil {
		return nil, err
	}
	s.Verification = verified(ctx, http.DefaultClient, s, base)
	return s, nil
}

// All reads inside visit share one block. Discard the entire result on a reorg.
func pinned(ctx context.Context, addr string, visit func(rpc, *Snapshot)) (*Snapshot, error) {
	url := rpc(os.Getenv("BSC_RPC_URL"))
	if url == "" {
		url = "https://bsc-dataseed.bnbchain.org"
	}
	var chain, head, code string
	if err := url.call(ctx, "eth_chainId", []any{}, &chain); err != nil {
		return nil, err
	}
	if chain != "0x38" {
		return nil, errors.New("expected BSC mainnet")
	}
	if err := url.call(ctx, "eth_blockNumber", []any{}, &head); err != nil {
		return nil, err
	}
	n, e := strconv.ParseUint(strings.TrimPrefix(head, "0x"), 16, 64)
	if e != nil || n < 15 {
		return nil, errors.New("invalid block height")
	}
	s := &Snapshot{ChainID: 56, Address: strings.ToLower(addr), Factory: factory, Block: fmt.Sprintf("0x%x", n-15)}
	blockHash := func() string {
		var header struct{ Number, Hash string }
		if url.call(ctx, "eth_getBlockByNumber", []any{s.Block, false}, &header) != nil || header.Number != s.Block || !hashRE.MatchString(header.Hash) {
			return ""
		}
		return header.Hash
	}
	s.BlockHash = blockHash()
	if s.BlockHash == "" {
		return nil, errors.New("missing block header")
	}
	if err := url.call(ctx, "eth_getCode", []any{s.Address, s.Block}, &code); err != nil {
		return nil, err
	}
	if code == "0x" {
		return nil, errors.New("NOT_CONTRACT")
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(code, "0x"))
	if err != nil || len(raw) == 0 || !strings.HasPrefix(code, "0x") {
		return nil, errors.New("invalid code")
	}
	s.CodeSHA256 = fmt.Sprintf("%x", sha256.Sum256(raw))
	url.metadata(ctx, s)
	visit(url, s)
	if blockHash() != s.BlockHash {
		return nil, errors.New("block changed or unavailable")
	}
	return s, nil
}

// Keep uint256 values as decimal strings so clients never round token amounts.
func (url rpc) accounting(ctx context.Context, s *Snapshot) {
	read := func(target, data string, words, index int) string {
		var value string
		if url.call(ctx, "eth_call", []any{map[string]string{"to": target, "data": data}, s.Block}, &value) != nil || !strings.HasPrefix(value, "0x") {
			return ""
		}
		raw, e := hex.DecodeString(value[2:])
		if e != nil || len(raw) != 32*words {
			return ""
		}
		return new(big.Int).SetBytes(raw[32*index : 32*(index+1)]).String()
	}

	if s.PairStatus != "VERIFIED" {
		return
	}
	s.PairBalance = read(s.Address, "0x70a08231"+strings.Repeat("0", 24)+s.Pair[2:], 1, 0)
	index := 0
	if s.Address > s.Quote {
		index = 1
	}
	s.PairReserve = read(s.Pair, "0x0902f1ac", 3, index)
}
