package broker

import (
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func testTransport() *http.Transport { return http.DefaultTransport.(*http.Transport).Clone() }

func TestGitGatewayInjectsBasicAuth(t *testing.T) {
	var gotAuth, gotPath, gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath, gotQuery = r.Header.Get("Authorization"), r.URL.Path, r.URL.RawQuery
		w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	gw, err := startGitGateway("x-access-token", "ghp_tok", base, testTransport())
	if err != nil {
		t.Fatal(err)
	}
	defer gw.close()

	// git-style request to the gateway, with NO credential from the client.
	req, _ := http.NewRequest("GET", gw.baseURL()+"owner/repo.git/info/refs?service=git-upload-pack", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(resp.Body)
	resp.Body.Close()

	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:ghp_tok"))
	if gotAuth != want {
		t.Errorf("upstream saw Authorization %q, want %q", gotAuth, want)
	}
	if gotPath != "/owner/repo.git/info/refs" {
		t.Errorf("upstream path = %q", gotPath)
	}
	if gotQuery != "service=git-upload-pack" {
		t.Errorf("upstream query = %q", gotQuery)
	}
	if reqs, _, _ := gw.stats(); reqs != 1 {
		t.Errorf("reqs = %d, want 1", reqs)
	}
}

func TestGitGatewayRefusesBrowser(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("browser request reached upstream")
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	gw, err := startGitGateway("x-access-token", "tok", base, testTransport())
	if err != nil {
		t.Fatal(err)
	}
	defer gw.close()

	req, _ := http.NewRequest("GET", gw.baseURL()+"x", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("browser request status = %d, want 403", resp.StatusCode)
	}
}
