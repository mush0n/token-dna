package httpapi

import (
	"embed"
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/mush0n/token-dna/internal/app"
	"github.com/mush0n/token-dna/internal/bsc"
	"github.com/mush0n/token-dna/internal/report"
)

//go:embed examples/*.json
var examples embed.FS

func home(slot chan struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		params := q.URL.Query()
		web := report.Web{Address: strings.TrimSpace(params.Get("token")), Network: "PancakeSwap V2"}
		if height := os.Getenv("TOKENDNA_FORK_BLOCK"); height != "" {
			web.Network = "Anvil fork #" + height
		}
		var r app.Result
		switch {
		case !params.Has("token"):
			web.Demo = params.Get("demo")
			switch web.Demo {
			case "buy", "sell", "transfer", "bib":
			default:
				web.Demo = "bib"
			}
			data, err := examples.ReadFile("examples/" + web.Demo + ".json")
			if err != nil || json.Unmarshal(data, &r) != nil {
				web.Error = "Example unavailable."
			}
		case os.Getenv("BSC_TOKEN_VALIDATOR") == "":
			web.Error = "Fee checks need a validator. Start the Anvil server or view a recorded example."
		default:
			select {
			case slot <- struct{}{}:
				defer func() { <-slot }()
				var err error
				r, err = app.Run(q.Context(), app.Request{Mode: "compare", Address: web.Address})
				if err != nil {
					switch {
					case err == bsc.ErrInput:
						web.Error = "Enter a valid BSC token address."
					case err.Error() == "NOT_CONTRACT":
						web.Error = "No contract found at this address."
					default:
						web.Error = "Could not read this token. Check the BSC connection and try again."
					}
				}
			default:
				web.Error = "Another check is running. Try again shortly."
			}
		}
		if err := report.Home(w, r, web); err != nil {
			return
		}
	}
}
