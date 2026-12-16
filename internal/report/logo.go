package report

import (
	"embed"
	"encoding/base64"
	"html/template"
	"path"
	"strings"
	"unicode/utf8"
)

//go:embed logos/*.png logos/*.jpg
var images embed.FS

// Only bundled raster assets can become data URLs. Never trust token metadata
// as a URL or infer a project's identity from a token symbol.
var logos = func() map[string]template.URL {
	files, err := images.ReadDir("logos")
	if err != nil {
		panic(err)
	}
	out := make(map[string]template.URL)
	for _, file := range files {
		name := file.Name()
		data, err := images.ReadFile("logos/" + name)
		if err != nil {
			panic(err)
		}
		ext := path.Ext(name)
		mime := "image/png"
		if ext == ".jpg" {
			mime = "image/jpeg"
		}
		out[strings.TrimSuffix(name, ext)] = template.URL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data))
	}
	return out
}()

type coin struct {
	Image                    template.URL
	Symbol, Address, Initial string
}

func icon(address, symbol string) coin {
	label := symbol
	if label == "" || strings.EqualFold(label, address) {
		label = strings.TrimPrefix(address, "0x")
	}
	first, _ := utf8.DecodeRuneInString(label)
	if first == utf8.RuneError {
		first = '?'
	}
	return coin{logos[strings.ToLower(address)], symbol, address, strings.ToUpper(string(first))}
}
