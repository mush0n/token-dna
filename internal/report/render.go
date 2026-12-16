package report

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"

	"github.com/mush0n/token-dna/internal/app"
)

//go:embed report.html
var markup string

var page = template.Must(template.New("report").Funcs(template.FuncMap{
	"pct": func(bps uint64) string { return fmt.Sprintf("%d.%02d%%", bps/100, bps%100) },
}).Parse(markup))

func Render(w io.Writer, r app.Result, html bool) error {
	data, e := json.MarshalIndent(r, "", "  ")
	if e != nil {
		return e
	}
	if html {
		return page.Execute(w, struct {
			R    app.Result
			Data string
		}{r, string(data)})
	}
	_, e = w.Write(append(data, '\n'))
	return e
}
