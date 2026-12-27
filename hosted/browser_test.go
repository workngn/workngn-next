package hosteddb

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTeamAssets(t *testing.T) {
	h := TeamBrowser("staging.invalid", "")
	for _, test := range []struct {
		method, url string
		want        int
	}{
		{"GET", "https://staging.invalid/team/", 200},
		{"GET", "https://staging.invalid/team/app.js", 200},
		{"GET", "https://staging.invalid/team/style.css", 200},
		{"GET", "https://staging.invalid/team/identity.js", 200},
		{"GET", "https://staging.invalid/team/testdata/browser.cjs", 404},
		{"GET", "https://staging.invalid/team/?workspace=example", 404},
		{"GET", "https://staging.invalid/team/%61pp.js", 404},
		{"GET", "https://other.invalid/team/", 404},
		{"GET", "http://staging.invalid/team/", 404},
		{"POST", "https://staging.invalid/team/", 404},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(test.method, test.url, nil))
		if rec.Code != test.want || rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("unexpected response for %s %s", test.method, test.url)
		}
		if test.want != 200 {
			continue
		}
		for _, secret := range []string{"test.provider", "fixtureVerify", "localStorage", "sessionStorage", "indexedDB", "console.log"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Fatalf("unexpected %s in %s", secret, test.url)
			}
		}
		if strings.HasSuffix(test.url, "identity.js") && rec.Body.String() != "export default null;" {
			t.Fatal("identity must be disabled by default")
		}
	}
}
