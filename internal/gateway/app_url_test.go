package gateway_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/gateway/gatewaytest"
)

// An app served on the UI host is given to a token's holder, such as a coding
// agent, with the UI's address in front of its path, so it can hand the
// person an address that opens. A browser session gets the path, which opens
// at whatever address the browser used. With no address known, it stays a path.
func TestAppURLCarriesTheUIAddress(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		o    apitest.Options
		want string
	}{
		"public host":  {apitest.Options{Urls: config.URLs{Scheme: "http"}, PublicHost: "localhost:8080"}, "http://localhost:8080/u/" + apitest.LocalAlice() + "/sales-app/"},
		"ui host wins": {apitest.Options{Urls: config.URLs{Scheme: "https", UIHost: "javo.example.com"}, PublicHost: "localhost:8080"}, "https://javo.example.com/u/" + apitest.LocalAlice() + "/sales-app/"},
		"no address":   {apitest.Options{}, "/u/" + apitest.LocalAlice() + "/sales-app/"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := apitest.New(t, tc.o, gatewaytest.Template("streamlit", "streamlit"), gatewaytest.Workspace("sales-app", apitest.LocalAlice(), "Sales app"))
			c := f.LoginAlice()
			tok := f.NewToken(c, `{"name":"agent","scope":"read"}`).Token
			path := "/u/" + apitest.LocalAlice() + "/sales-app/"
			for _, route := range []string{"/api/workspaces/sales-app", "/api/workspaces/sales-app/sharing"} {
				for caller, w := range map[string]*httptest.ResponseRecorder{
					"token":   f.Bearer("GET", route, "", tok, nil),
					"session": f.Do("GET", route, "", c),
				} {
					var got struct{ URL, Link string }
					if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
						t.Fatalf("%s %s: %d %s", caller, route, w.Code, w.Body)
					}
					want := tc.want
					if caller == "session" {
						want = path
					}
					if u := got.URL + got.Link; u != want {
						t.Errorf("%s %s: %q, want %q", caller, route, u, want)
					}
				}
			}
		})
	}
}
