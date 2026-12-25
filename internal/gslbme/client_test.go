package gslbme

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Options{BaseURL: srv.URL + "/3.0/", Username: "me@example.org", Password: "a:b", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	c.retryWait = time.Millisecond
	return c
}

// The same zone in the notation of the API today, and in regular JSON.
func TestZoneNotations(t *testing.T) {
	for name, body := range map[string]string{
		"mapped": `{"zone":{"name":"Example.com","active":"true","needscommit":"true"},
			"rrsets":{"rrset":{"id":"6","name":"@","readonly":"true","ttl":"86400","type":"NS","value":"ns1.gslb.me."}},
			"geohosts":{"geoHost":{"geohostName":"www","zoneName":"example.com","TTL":"75","howmanyreplies":"2","lbAlgorithm":"geolb.any","needscommit":"false","alerts":null,"georoutingRules":null,
				"targets":{"target":{"address":"192.0.2.1","active":"true","priority":"1","weight":"7","schedule":"15","reqChecks":"1","checks":{"check":{"id":"4","name":"x"}}}}}},
			"urlforwards":null}`,
		"regular": `{"zone":{"name":"example.com","active":true,"needscommit":true},
			"rrsets":{"rrset":[{"id":6,"name":"@","readonly":true,"ttl":86400,"type":"NS","value":"ns1.gslb.me."}]},
			"geohosts":{"geoHost":[{"geohostName":"www","zoneName":"example.com","TTL":75,"howmanyreplies":2,"lbAlgorithm":"geolb.any","needscommit":false,"alerts":{"alert":[]},
				"targets":{"target":[{"address":"192.0.2.1","active":true,"priority":1,"weight":7,"schedule":15,"reqChecks":1,"checks":{"check":[{"id":4,"name":"x"}]}}]}}]},
			"urlforwards":{"urlforward":[]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if u, p, _ := r.BasicAuth(); u != "me@example.org" || p != "a:b" || r.URL.Path != "/3.0/zone/example.com" {
					t.Errorf("wrong request: %s %s:%s", r.URL, u, p)
				}
				_, _ = w.Write([]byte(body))
			})
			z, err := c.GetZone(t.Context(), "example.com")
			if err != nil {
				t.Fatal(err)
			}
			if z.Name != "example.com" || !z.NeedsCommit || len(z.Records) != 1 || !z.Records[0].ReadOnly || z.Records[0].TTL != 86400 {
				t.Errorf("wrong zone: %+v", z)
			}
			if len(z.Geohosts) != 1 || z.Geohosts[0].TTL != 75 || len(z.Geohosts[0].Targets) != 1 {
				t.Fatalf("wrong geohosts: %+v", z.Geohosts)
			}
			if g := z.Geohosts[0].Targets[0]; g.Weight != 7 || !g.Active || len(g.CheckIDs) != 1 || g.CheckIDs[0] != "4" {
				t.Errorf("wrong target: %+v", g)
			}
		})
	}
}

func TestReadsAreRetriedAndWritesAreNot(t *testing.T) {
	calls := 0
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method == http.MethodGet && calls == 3 {
			_, _ = w.Write([]byte(`{"check":null}`))
			return
		}
		http.Error(w, "<html>gateway</html>", http.StatusBadGateway)
	})
	if _, err := c.ListChecks(t.Context()); err != nil || calls != 3 {
		t.Errorf("read: %d calls, %v", calls, err)
	}
	calls = 0
	err := c.CommitZone(t.Context(), "example.com")
	if err == nil || calls != 1 || IsRejected(err) || strings.Contains(err.Error(), "<html>") {
		t.Errorf("write: %d calls, %v", calls, err)
	}
}

func TestErrors(t *testing.T) {
	for _, c := range []struct {
		status                 int
		body                   string
		rejected, unauthorized bool
		text                   string
	}{
		{401, "badauth", false, true, "authentication failed"},
		{403, `{"message":"no more","returncode":"5"}`, true, false, "account limit reached: no more"},
		{200, `{"message":"no","returncode":"3"}`, false, false, "no"},
		{200, `<html>a proxy</html>`, false, false, "is the API URL right?"},
		{302, ``, false, false, "HTTP 302"},
	} {
		client := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		})
		err := client.CommitZone(t.Context(), "example.com")
		if err == nil || IsRejected(err) != c.rejected || IsUnauthorized(err) != c.unauthorized || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%d %s: got %v", c.status, c.body, err)
		}
		if err != nil && strings.Contains(err.Error(), "a:b") {
			t.Errorf("the password is in the error: %v", err)
		}
	}
}

func TestInvalidOptions(t *testing.T) {
	for _, o := range []Options{
		{}, {Username: "a", Password: ""}, {Username: "a:b", Password: "c"},
		{BaseURL: "api.gslb.me", Username: "a", Password: "b"}, {BaseURL: "https://u:p@api.gslb.me", Username: "a", Password: "b"},
	} {
		if _, err := New(o); err == nil {
			t.Errorf("%+v was accepted", o)
		}
	}
}
