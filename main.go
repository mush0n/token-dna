package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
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
func run(ctx context.Context, mode, addr, quote string, input io.Reader) (Result, error) {
	if mode == "bsc" {
		s, e := snapshot(ctx, addr, quote)
		if e != nil {
			return Result{}, e
		}
		return evaluatePaths(nil, nil, s), nil
	}
	src, e := io.ReadAll(io.LimitReader(input, 262145))
	if e != nil || len(src) == 0 || len(src) > 262144 {
		return Result{}, errors.New("expected 1–262144 bytes")
	}
	if mode == "replay" {
		return replay(src)
	}
	report := scan(ctx, src)
	return evaluatePaths(nil, &report, nil), nil
}

var page = template.Must(template.New("report").Parse(`<!doctype html><html lang="en"><meta charset="utf-8">
<title>TokenDNA report</title><style>body{font:16px system-ui;color:#173047;margin:4% auto;max-width:960px;padding:1rem}table{width:100%;text-align:left;border-collapse:collapse}td,th{padding:.65rem;border-bottom:1px solid #adc}pre{white-space:pre-wrap;overflow-wrap:anywhere;background:#eff5fa;padding:1rem}strong{color:#087563}</style>
<h1>TokenDNA · {{if .R.Snapshot}}BSC snapshot{{else if .R.Source}}Local Solidity{{else}}Fixture replay{{end}}</h1>
{{with .R.Snapshot}}<p>Block {{.Block}} · V2 pair {{.PairStatus}} {{.Pair}}</p><p>Chain data only. No source or replay attached.</p>{{end}}
{{with .R.Source}}{{if .Error}}<p>{{.Error}}</p>{{end}}{{end}}
<p>Fingerprint <code>{{.R.Fingerprint}}</code> · ? means insufficient evidence.</p>
<table><tr><th>Detector</th><th>Result</th><th>Activation</th></tr>
{{range .R.Findings}}<tr><td>{{.ID}}</td><td>{{if eq .Status "DETECTED"}}<strong>{{.Status}}</strong>{{else}}{{.Status}}{{end}}</td><td>{{.Activation}}</td></tr>{{end}}</table>
<h2>Evidence and provenance</h2><pre>{{.Data}}</pre></html>`))

func render(w io.Writer, r Result, html bool) error {
	data, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	if html {
		return page.Execute(w, struct {
			R    Result
			Data string
		}{r, string(data)})
	}
	_, e = w.Write(append(data, '\n'))
	return e
}
func api() http.Handler {
	mux := http.NewServeMux()
	slot := make(chan struct{}, 1)
	for route, mode := range map[string]string{"POST /v1/scans": "source", "POST /v1/replays": "replay", "GET /v1/bsc/{address}": "bsc"} {
		mux.HandleFunc(route, func(w http.ResponseWriter, q *http.Request) {
			if mode == "source" && q.Header.Get("Content-Type") != "application/octet-stream" {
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
			r, e := run(q.Context(), mode, q.PathValue("address"), q.URL.Query().Get("quote"), q.Body)
			if e != nil {
				status := 400
				if mode == "bsc" && addressRE.MatchString(q.PathValue("address")) {
					status = 502
				}
				http.Error(w, e.Error(), status)
				return
			}
			html := q.URL.Query().Get("format") == "html"
			w.Header().Set("Content-Type", "application/json")
			if html {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
			}
			w.Header().Set("Cache-Control", "no-store")
			if err := render(w, r, html); err != nil {
				log.Print(err)
			}
		})
	}
	return mux
}
func main() {
	html := flag.Bool("html", false, "write an HTML report")
	quote := flag.String("quote", "", "BSC quote token (default WBNB)")
	flag.Parse()
	if flag.NArg() == 1 && flag.Arg(0) == "serve" {
		server := http.Server{Addr: "127.0.0.1:18761", ReadTimeout: 5 * time.Second, WriteTimeout: 25 * time.Second, Handler: api()}
		log.Fatal(server.ListenAndServe())
	}
	mode, target := "source", flag.Arg(0)
	if flag.NArg() == 2 && (target == "bsc" || target == "replay") {
		mode, target = target, flag.Arg(1)
	} else if flag.NArg() != 1 {
		log.Fatal("usage: go run . [-html] [-quote address] file.sol | replay file.json | bsc address | serve")
	}
	var input *os.File
	if mode != "bsc" {
		var e error
		input, e = os.Open(target)
		if e != nil {
			log.Fatal(e)
		}
		defer input.Close()
	}
	r, e := run(context.Background(), mode, target, *quote, input)
	if e != nil {
		log.Fatal(e)
	}
	if err := render(os.Stdout, r, *html); err != nil {
		log.Fatal(err)
	}
}
