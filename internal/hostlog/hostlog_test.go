package hostlog

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// It notes the host of https and http requests, and passes them on untouched.
func TestRecords(t *testing.T) {
	r, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "secure") }))
	defer secure.Close()
	open := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "open") }))
	defer open.Close()
	p, _ := url.Parse(r.URL())
	c := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(p), TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	for _, u := range []string{secure.URL, secure.URL, open.URL} {
		resp, err := c.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if string(b) != "secure" && string(b) != "open" {
			t.Fatalf("passed on wrong: %q", b)
		}
	}
	c.CloseIdleConnections()
	got := r.Stop()
	want := []string{strings.TrimPrefix(secure.URL, "https://"), strings.TrimPrefix(open.URL, "http://")}
	if len(got) != 2 || got[0] != want[0] && got[1] != want[0] {
		t.Fatalf("hosts %v, want %v", got, want)
	}
}

// A proxy the user set stays theirs; local addresses go straight there.
func TestEnv(t *testing.T) {
	r, err := Start()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if e := r.Env([]string{"HTTPS_PROXY=http://corp:3128"}); e != nil {
		t.Fatalf("overrode the user's proxy: %v", e)
	}
	e := r.Env([]string{"NO_PROXY=.internal"})
	if e["HTTPS_PROXY"] != r.URL() || e["http_proxy"] != r.URL() || e["NO_PROXY"] != ".internal,localhost,127.0.0.1,::1" {
		t.Fatalf("env: %v", e)
	}
}

func TestNote(t *testing.T) {
	r := &Recorder{hosts: map[string]int{}}
	r.note("API.GitHub.com:443", "443")
	r.note("example.com:8443", "443")
	r.note("plain.test:80", "80")
	for _, h := range []string{"api.github.com", "example.com:8443", "plain.test"} {
		if r.hosts[h] != 1 {
			t.Fatalf("%s: %v", h, r.hosts)
		}
	}
}
