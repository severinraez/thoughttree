package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Other websites must not be able to change anything through the user's
// browser. Reading, the app's own pages and programs such as curl go through.
func TestCrossOrigin(t *testing.T) {
	h := Handler(houseBackend())
	for _, tc := range []struct {
		name, method, path string
		header             map[string]string
		want               int
	}{
		{"other site", "POST", "/ideas", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"other port", "POST", "/ideas", map[string]string{"Origin": "http://localhost:3000", "Sec-Fetch-Site": "same-site"}, http.StatusForbidden},
		{"old browser, other site", "POST", "/ideas", map[string]string{"Origin": "https://evil.example"}, http.StatusForbidden},
		{"own page", "POST", "/ideas", map[string]string{"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"}, http.StatusSeeOther},
		{"old browser, own page", "POST", "/ideas", map[string]string{"Origin": "http://example.com"}, http.StatusSeeOther},
		{"curl", "POST", "/ideas", nil, http.StatusSeeOther},
		{"link from another site", "GET", "/ideas/new", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, tc.path, nil) // host example.com
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("status %d, want %d", w.Code, tc.want)
			}
		})
	}
}
