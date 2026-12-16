package bsc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Only associate a source bundle when the reported runtime matches the pinned block.
func verified(ctx context.Context, client *http.Client, s *Snapshot, base string) *Verification {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", base+s.Address+"?fields=compilation,sources,runtimeBytecode.onchainBytecode", nil)
	if e != nil {
		return nil
	}
	resp, e := client.Do(req)
	if e != nil {
		return nil
	}
	defer resp.Body.Close()
	var v struct {
		Address, ChainID, RuntimeMatch string
		Compilation                    struct{ Name, CompilerVersion string }
		RuntimeBytecode                struct{ OnchainBytecode string }
		Sources                        map[string]struct {
			Content string `json:"content"`
		}
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&v) != nil ||
		v.ChainID != "56" || !strings.EqualFold(v.Address, s.Address) || len(v.Sources) == 0 ||
		(v.RuntimeMatch != "exact_match" && v.RuntimeMatch != "match") {
		return nil
	}
	raw, e := hex.DecodeString(strings.TrimPrefix(v.RuntimeBytecode.OnchainBytecode, "0x"))
	if e != nil || len(raw) == 0 || fmt.Sprintf("%x", sha256.Sum256(raw)) != s.CodeSHA256 {
		return nil
	}
	bundle, _ := json.Marshal(v.Sources)
	return &Verification{RuntimeMatch: v.RuntimeMatch, Contract: v.Compilation.Name, CompilerVersion: v.Compilation.CompilerVersion, SourcesSHA256: fmt.Sprintf("%x", sha256.Sum256(bundle)), Files: len(v.Sources)}
}
