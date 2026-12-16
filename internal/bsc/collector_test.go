package bsc

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBSC(t *testing.T) {
	addr := "0x" + strings.Repeat("1", 40)
	for _, mode := range []string{"normal", "reorg", "noCode", "wrongChain", "badPair"} {
		t.Run(mode, func(t *testing.T) {
			headers := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" {
					w.WriteHeader(404)
					return
				}
				var q struct {
					Method string
					Params []json.RawMessage
				}
				json.NewDecoder(r.Body).Decode(&q)
				var v any
				switch q.Method {
				case "eth_chainId":
					v = "0x38"
					if mode == "wrongChain" {
						v = "0x1"
					}
				case "eth_blockNumber":
					v = "0x20"
				case "eth_getBlockByNumber":
					headers++
					hash := "a"
					if mode == "reorg" && headers > 1 {
						hash = "b"
					}
					v = map[string]string{"number": "0x11", "hash": "0x" + strings.Repeat(hash, 64)}
				case "eth_getCode":
					v = "0xab"
					if mode == "noCode" {
						v = "0x"
					}
				case "eth_call":
					if string(q.Params[1]) != `"0x11"` {
						t.Error("unpinned block")
					}
					var call map[string]string
					json.Unmarshal(q.Params[0], &call)
					if call["data"][:10] == "0x01bb5ee9" {
						if mode != "normal" || call["to"] != wbnb {
							t.Error("unexpected validator call")
						}
						v = fmt.Sprintf("0x%064x%064x%064x%064x%064x%064x%064x", 32, 200, 200, 0, 128, 1, 0)
						break
					}
					word := map[string]string{"0xe6a43905": strings.Repeat("2", 40), "0x0dfe1681": addr[2:], "0xd21220a7": wbnb[2:], "0xc45a0155": factory[2:], "0x18160ddd": "ff", "0x70a08231": "a", "0x0902f1ac": "a" + strings.Repeat("0", 128)}[call["data"][:10]]
					if mode == "badPair" && call["data"] == "0xc45a0155" {
						word = "0"
					}
					v = fmt.Sprintf("0x%064s", word)
					if len(word) > 64 {
						v = "0x" + strings.Repeat("0", 63) + word
					}
				default:
					t.Error(q.Method)
				}
				json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": v})
			}))
			defer srv.Close()
			t.Setenv("BSC_RPC_URL", srv.URL)
			t.Setenv("BSC_TOKEN_VALIDATOR", wbnb) // mock endpoint only
			amount := ""
			if mode == "normal" || mode == "badPair" {
				amount = "10000"
			}
			s, e := collect(context.Background(), addr, "", amount, srv.URL+"/")
			if mode == "normal" || mode == "badPair" {
				if e != nil || s.TotalSupply != "255" {
					t.Fatal(s, e)
				}
				if mode == "normal" && (s.Fees == nil || s.Fees.Rates == nil || s.Fees.Rates.BuyBPS != 200 || s.PairStatus != "VERIFIED" || s.PairBalance != "10" || s.PairReserve != "10") {
					t.Fatal(s)
				}
				if mode == "badPair" && s.PairStatus != "UNKNOWN" {
					t.Fatal(s)
				}
			} else if e == nil {
				t.Fatal("unexpected success")
			}
		})
	}
}
func TestVerification(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"chainId":"56","address":"%s","runtimeMatch":"match","runtimeBytecode":{"onchainBytecode":"0xab"},"sources":{"a.sol":{"content":"test"}}}`, wbnb)
	}))
	defer srv.Close()
	s := &Snapshot{Address: wbnb, CodeSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte{171}))}
	if verified(context.Background(), srv.Client(), s, srv.URL+"/") == nil {
		t.Fatal("missing match")
	}
	s.CodeSHA256 = "wrong"
	if verified(context.Background(), srv.Client(), s, srv.URL+"/") != nil {
		t.Fatal("accepted stale source")
	}
}
