package gateway_test

import (
	"encoding/json"
	"testing"

	"github.com/nebari-dev/javo/internal/config"
	"github.com/nebari-dev/javo/internal/gateway/apitest"
	"github.com/nebari-dev/javo/internal/gateway/gatewaytest"
)

// An app served on the UI host is given with the UI's address in front of
// its path, so a coding agent can hand the person an address that opens. With
// no address known, it stays a path.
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
			for _, path := range []string{"/api/workspaces/sales-app", "/api/workspaces/sales-app/sharing"} {
				w := f.Do("GET", path, "", c)
				var got struct{ URL, Link string }
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
					t.Fatalf("%s: %d %s", path, w.Code, w.Body)
				}
				if u := got.URL + got.Link; u != tc.want {
					t.Errorf("%s: %q, want %q", path, u, tc.want)
				}
			}
		})
	}
}
