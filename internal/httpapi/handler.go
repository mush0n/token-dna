package httpapi

import (
	"errors"
	"log"
	"net/http"

	"github.com/mush0n/token-dna/internal/app"
	"github.com/mush0n/token-dna/internal/bsc"
	"github.com/mush0n/token-dna/internal/report"
)

func Handler() http.Handler {
	mux := http.NewServeMux()
	slot := make(chan struct{}, 1)
	mux.HandleFunc("GET /{$}", home(slot))
	for route, mode := range map[string]string{"POST /v1/scans": "source", "POST /v1/replays": "replay", "GET /v1/bsc/{address}": "bsc", "GET /v1/bsc/{address}/compare": "compare"} {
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
			r, e := app.Run(q.Context(), app.Request{Mode: mode, Address: q.PathValue("address"), Quote: q.URL.Query().Get("quote"), Amount: q.URL.Query().Get("amount"), Input: q.Body})
			if e != nil {
				status := 400
				if (mode == "bsc" || mode == "compare") && !errors.Is(e, bsc.ErrInput) {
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
			if err := report.Render(w, r, html); err != nil {
				log.Print(err)
			}
		})
	}
	return mux
}
