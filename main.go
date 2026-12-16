package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

type Fact struct {
	Op, Target, Amount, Src string
	Line                    int
	Path                    []int
}
type Report struct {
	Rule, Status, Activation, SourceSHA256, Compiler, Error string
	Facts                                                   []Fact
	RatePercent                                             *float64
}

var rate = regexp.MustCompile(`^\(\(amount\*([0-9]+)\)/([0-9]+)\)$`)

func evaluate(r *Report) {
	f := r.Facts
	if len(f) != 6 {
		return
	}
	for i, v := range []string{"equalrecipient", "-=recipient", "+=dead", "syncrecipient", "-=seller", "+=recipient"} {
		if f[i].Op+f[i].Target != v {
			return
		}
	}
	if f[1].Amount != f[2].Amount || f[4].Amount != "amount" || f[5].Amount != "amount" {
		return
	}
	m := rate.FindStringSubmatch(f[1].Amount)
	if m == nil {
		return
	}
	a, e := strconv.ParseUint(m[1], 10, 53)
	b, d := strconv.ParseUint(m[2], 10, 53)
	if e != nil || d != nil || a == 0 || b == 0 {
		return
	}
	p := 100 * float64(a) / float64(b)
	r.RatePercent = &p
	r.Status = "DETECTED"
}
func scan(ctx context.Context, src []byte) Report {
	r := Report{Rule: "POOL_BURN_ON_SELL/v1", Status: "UNKNOWN", Activation: "UNKNOWN", SourceSHA256: fmt.Sprintf("%x", sha256.Sum256(src))}
	if len(src) == 0 || len(src) > 262144 {
		r.Error = "expected 1–262144 bytes"
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "--max-old-space-size=256", "analyzer.mts")
	cmd.Stdin = bytes.NewReader(src)
	out, err := cmd.Output()
	if err != nil || json.Unmarshal(out, &r) != nil {
		r.Error = "analyzer unavailable or timed out"
		return r
	}
	if r.Error == "" {
		evaluate(&r)
	}
	return r
}
func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run . file.sol | serve")
	}
	if os.Args[1] == "serve" {
		slot := make(chan struct{}, 1)
		http.HandleFunc("POST /v1/scans", func(w http.ResponseWriter, q *http.Request) {
			if q.Header.Get("Content-Type") != "application/octet-stream" {
				http.Error(w, "use application/octet-stream", 415)
				return
			}
			select {
			case slot <- struct{}{}:
				defer func() { <-slot }()
			default:
				http.Error(w, "busy", 429)
				return
			}
			src, e := io.ReadAll(http.MaxBytesReader(w, q.Body, 262144))
			if e != nil {
				http.Error(w, "invalid body", 413)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(scan(q.Context(), src))
		})
		server := http.Server{Addr: "127.0.0.1:18761", ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second}
		log.Fatal(server.ListenAndServe())
	}
	src, e := os.ReadFile(os.Args[1])
	if e != nil {
		log.Fatal(e)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(scan(context.Background(), src))
}
