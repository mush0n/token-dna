package bsc

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func TestTextField(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{fmt.Sprintf("%064x%064x%-064s", 32, 3, "424942"), "BIB"},
		{fmt.Sprintf("%-064s", "424942"), "BIB"},
		{fmt.Sprintf("%064x%064x%064x", 32, 500, 0), ""},
		{fmt.Sprintf("%-064s", "ff"), ""},
		{"01", ""},
	} {
		b, e := hex.DecodeString(strings.ReplaceAll(tc.raw, " ", "0"))
		if e != nil {
			t.Fatal(e)
		}
		if got := textField(b); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}
