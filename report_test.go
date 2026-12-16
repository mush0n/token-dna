package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestReplay(t *testing.T) {
	data, e := os.ReadFile("fixtures/replay.json")
	if e != nil {
		t.Fatal(e)
	}
	r, e := replay(data)
	if e != nil || r.Fingerprint != "11111111" {
		t.Fatalf("%+v %v", r, e)
	}
	for _, f := range r.Findings {
		t.Run(f.ID, func(t *testing.T) {
			p := append([]Observation(nil), f.Evidence...)
			if len(p) == 0 || f.Activation != "UNKNOWN" {
				t.Fatal(f)
			}
			check := func(paths [][]Observation) {
				if evaluatePaths(paths, nil, nil).Fingerprint != "????????" {
					t.Fatal("unexpected match")
				}
			}
			check([][]Observation{p[:1], p[1:]})
			p[0].Subject = "unrelated"
			check([][]Observation{p})
			p[0].Subject = p[1].Subject
			p[0], p[1] = p[1], p[0]
			check([][]Observation{p})
		})
	}
	for _, v := range []string{"{}", "null", string(data) + "{}"} {
		if _, e := replay([]byte(v)); e == nil {
			t.Fatal("accepted invalid replay")
		}
	}
}
func TestReports(t *testing.T) {
	h := api()
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/v1/replays", "{}", 400}, {"/v1/replays?format=html", `{"Version":1,"Paths":[[{"Action":"sell","Subject":"<script>","Line":1},{"Action":"policy_guard","Subject":"<script>","Value":"denied","Line":2},{"Action":"policy_revert","Subject":"<script>","Value":"denied","Line":3}]]}`, 200},
		{"/v1/scans", "", 415},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "<script>") || tc.status == 200 && !strings.Contains(w.Body.String(), "DETECTED") {
			t.Fatal(w)
		}
	}
}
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
			s, e := collect(context.Background(), addr, "", srv.URL+"/")
			if mode == "normal" || mode == "badPair" {
				if e != nil || s.TotalSupply != "255" {
					t.Fatal(s, e)
				}
				if mode == "normal" && (s.PairStatus != "VERIFIED" || s.PairBalance != "10" || s.PairReserve != "10") {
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
	var out bytes.Buffer
	if render(&out, evaluatePaths(nil, nil, s), false) != nil || !json.Valid(out.Bytes()) {
		t.Fatal(out.String())
	}
}

func TestNearMisses(t *testing.T) {
	data, err := os.ReadFile("fixtures/replay.json")
	if err != nil {
		t.Fatal(err)
	}
	var input Replay
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	p := input.Paths
	p[0][2].Amount++ // mismatched burn
	p[1][1].Action = "aggregate_cap_present"
	p[2][2].Value = "slippage"
	p[3][1].Value = "denied"
	p[4][1].Value = "router"
	p[5][2].Value = "staking_only"
	p[6][2].Value = "another_role"
	p[7][3].Amount = 0
	if r := evaluatePaths(p, nil, nil); r.Fingerprint != "????????" {
		t.Fatal(r)
	}
}
