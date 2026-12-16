package report

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/mush0n/token-dna/internal/app"
)

//go:embed report.html
var markup string

func units(raw string, decimals *uint8) string {
	if raw == "" {
		return "Unknown"
	}
	if decimals == nil {
		return raw + " raw units"
	}
	n := int(*decimals)
	if n == 0 {
		return raw
	}
	if len(raw) <= n {
		raw = strings.Repeat("0", n+1-len(raw)) + raw
	}
	cut := len(raw) - n
	return strings.TrimRight(strings.TrimRight(raw[:cut]+"."+raw[cut:], "0"), ".")
}

var page = template.Must(template.New("report").Funcs(template.FuncMap{
	"icon":   icon,
	"units":  units,
	"serial": func(i int) string { return fmt.Sprintf("%02d", i+1) },
	"cards":  cards, "rings": rings, "palette": palette,
	"short": func(s string) string {
		if len(s) == 42 && strings.HasPrefix(s, "0x") {
			return s[:6] + "…" + s[38:]
		}
		return s
	},
	"pct": func(bps uint64) string { return fmt.Sprintf("%d.%02d%%", bps/100, bps%100) },
}).Parse(markup))

type Web struct{ Address, Demo, Error, Network string }
type view struct {
	R    app.Result
	Data string
	Web  *Web
}

func Home(w io.Writer, r app.Result, web Web) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return page.Execute(w, view{R: r, Data: string(data), Web: &web})
}

func Render(w io.Writer, r app.Result, html bool) error {
	data, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	if html {
		return page.Execute(w, view{R: r, Data: string(data)})
	}
	_, e = w.Write(append(data, '\n'))
	return e
}
