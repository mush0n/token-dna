package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReports(t *testing.T) {
	h := Handler()
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/v1/replays", "{}", 400}, {"/v1/replays?format=html", `{"Version":1,"Paths":[[{"Action":"sell","Subject":"<script>","Line":1},{"Action":"policy_guard","Subject":"<script>","Value":"denied","Line":2},{"Action":"policy_revert","Subject":"<script>","Value":"denied","Line":3}]]}`, 200},
		{"/v1/scans", "", 415},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || strings.Contains(w.Body.String(), "<script>") || tc.status == 200 && !strings.Contains(w.Body.String(), "DETECTED") {
			t.Fatal(w)
		}
	}
}

func TestFeeChecker(t *testing.T) {
	t.Setenv("BSC_TOKEN_VALIDATOR", "")
	h := Handler()
	for path, want := range map[string]string{
		"/":               "Recorded example",
		"/?demo=buy":      `<span>Buy</span><b class="failed">Failed`,
		"/?demo=sell":     `<span>Sell</span><b class="failed">Failed`,
		"/?demo=transfer": `<span>Transfer</span><b class="failed">Failed`,
		"/?token=%3Cscript%3Ealert(1)%3C/script%3E": "Fee checks need a validator",
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, want) || !strings.Contains(body, "Check fees") || strings.Contains(body, "<script>alert(1)") {
			t.Errorf("%s: expected safe page with %q, got status %d", path, want, w.Code)
		}
	}
}
