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
