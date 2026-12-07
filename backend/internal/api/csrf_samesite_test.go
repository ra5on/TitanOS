package api

import (
	"bytes"
	"net/http"
	"testing"
)

// A page of an app on a subdomain of the NAS is same-site: SameSite
// cookies do not stop its requests. http.CrossOriginProtection in front of
// every route (api.go) refuses them all the same; only TitanOS's own pages
// change something.
func TestSameSitePagesChangeNothing(t *testing.T) {
	ts := newTestServer(t)
	ts.setup()
	post := func(site, origin string) int {
		req, _ := http.NewRequest("POST", ts.url+"/api/v1/users", bytes.NewReader([]byte(`{"name":"gast","password":"`+testPassword+`","role":"user"}`)))
		req.Header.Set("Content-Type", "application/json")
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res, err := ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := post("same-site", "https://immich.nas.local"); c != http.StatusForbidden {
		t.Fatalf("same-site page: %d", c)
	}
	if c := post("", "https://immich.nas.local"); c != http.StatusForbidden {
		t.Fatalf("old browser on an app page: %d", c)
	}
	if c := post("same-origin", ts.url); c != http.StatusCreated {
		t.Fatalf("TitanOS itself: %d", c)
	}
}
