package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mush0n/token-dna/internal/app"
	"github.com/mush0n/token-dna/internal/httpapi"
	"github.com/mush0n/token-dna/internal/report"
)

func main() {
	html := flag.Bool("html", false, "write an HTML report")
	quote := flag.String("quote", "", "BSC quote token (default WBNB)")
	amount := flag.String("amount", "", "optional V2 fee probe in raw units")
	flag.Parse()
	if *amount != "" && ((flag.Arg(0) != "bsc" && flag.Arg(0) != "compare") || flag.NArg() != 2) {
		log.Fatal("-amount requires bsc or compare")
	}
	if flag.NArg() == 1 && flag.Arg(0) == "serve" {
		server := http.Server{Addr: "127.0.0.1:18761", ReadTimeout: 5 * time.Second, WriteTimeout: 125 * time.Second, Handler: httpapi.Handler()}
		log.Fatal(server.ListenAndServe())
	}
	mode, target := "source", flag.Arg(0)
	if flag.NArg() == 2 && (target == "compare" || target == "bsc" || target == "replay") {
		mode, target = target, flag.Arg(1)
	} else if flag.NArg() != 1 {
		log.Fatal("usage: go run . [-html] [-quote address] [-amount units] file.sol | replay file.json | bsc address | compare address | serve")
	}
	var input *os.File
	if mode != "bsc" && mode != "compare" {
		var e error
		input, e = os.Open(target)
		if e != nil {
			log.Fatal(e)
		}
		defer input.Close()
	}
	r, e := app.Run(context.Background(), app.Request{Mode: mode, Address: target, Quote: *quote, Amount: *amount, Input: input})
	if e != nil {
		log.Fatal(e)
	}
	if err := report.Render(os.Stdout, r, *html); err != nil {
		log.Fatal(err)
	}
}
