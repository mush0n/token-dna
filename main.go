package main

import (
	"context"
	"flag"
	"github.com/mush0n/token-dna/internal/bsc"
	"github.com/mush0n/token-dna/internal/indexer"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mush0n/token-dna/internal/app"
	"github.com/mush0n/token-dna/internal/httpapi"
	"github.com/mush0n/token-dna/internal/report"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "backfill" {
		flags := flag.NewFlagSet("backfill", flag.ExitOnError)
		var cfg indexer.Config
		flags.Uint64Var(&cfg.Start, "from", 0, "initial block, defaults to factory deployment")
		flags.Uint64Var(&cfg.End, "to", 0, "inclusive target, defaults to head minus 15")
		flags.Uint64Var(&cfg.Chunk, "chunk", 1000, "blocks per database transaction")
		flags.DurationVar(&cfg.Delay, "delay", 0, "pause between commits")
		flags.Parse(os.Args[2:])
		if flags.NArg() != 0 {
			log.Fatal("unexpected backfill arguments")
		}
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		if err := bsc.Backfill(ctx, cfg); err != nil {
			log.Fatal(err)
		}
		return
	}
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
