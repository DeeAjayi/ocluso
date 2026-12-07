package checks

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/oladipupo/tokenward/internal/store"
)

func TestProviderTable(t *testing.T) {
	for _, c := range []struct {
		provider, value string
		code            int
		body, status    string
		identity        string
		expires         string
	}{
		{"cloudflare", "x", 200, `{"result":{"id":"i1","status":"active","expires_on":"2027-01-02T00:00:00Z"}}`, "valid", "i1", "2027-01-02"},
		{"cloudflare", "x", 200, `{"result":{"id":"i1","status":"disabled"}}`, "invalid", "", ""},
		{"cloudflare", "cfat_x", 500, ``, "skipped", "", ""},
		{"vercel", "x", 403, `{"error":{"code":"forbidden","invalidToken":true}}`, "invalid", "", ""},
		{"vercel", "x", 200, `{"token":{"name":"ci","expiresAt":1798848000000}}`, "valid", "ci", "2027-01-02"},
		{"slack", "x", 200, `{"ok":true,"user":"bot"}`, "valid", "bot", ""},
		{"slack", "x", 200, `{"ok":false,"error":"token_revoked"}`, "invalid", "", ""},
		{"slack", "x", 200, `{"ok":false,"error":"ratelimited"}`, "error", "", ""},
		{"stripe", "x", 403, `{"error":{"type":"permission_error"}}`, "valid", "", ""},
		{"stripe", "x", 403, `<html>proxy`, "error", "", ""},
		{"stripe", "x", 401, `{}`, "invalid", "", ""},
		{"resend", "x", 401, `{"name":"restricted_api_key"}`, "valid", "", ""},
		{"resend", "x", 400, `{"message":"API key is invalid"}`, "invalid", "", ""},
		{"npm", "x", 404, `{}`, "error", "", ""},
		{"npm", "x", 302, ``, "error", "", ""},
		{"npm", "x", 503, ``, "error", "", ""},
		{"datadog", "x", 403, `{"errors":["Forbidden"]}`, "invalid", "", ""},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(c.code)
			io.WriteString(w, c.body)
		}))
		r := Run(context.Background(), &store.Token{Name: "T", Provider: c.provider, APIURL: s.URL}, c.value, env())
		s.Close()
		got := ""
		if r.ExpiresAt != nil {
			got = r.ExpiresAt.Format("2006-01-02")
		}
		if r.Status != c.status || r.Identity != c.identity || got != c.expires {
			t.Errorf("%s %d %s: got %+v", c.provider, c.code, c.body, r)
		}
	}
}

func TestDetectNewProviders(t *testing.T) {
	for _, c := range [][3]string{
		{"sk-or-v1-0123456789012345678901234567890", "X", "openrouter"}, {"sk-0123456789012345678901234567890123", "X", "openai"},
		{"sk-0123456789012345678901234567890123", "DEEPSEEK_API_KEY", "deepseek"}, {"sk-ant-abc", "X", "anthropic"}, {"npm_abc", "X", "npm"},
		{"AKIAIOSFODNN7EXAMPLE", "X", "aws"}, {"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "AWS_SECRET_ACCESS_KEY", "aws"}, {"ghp_0123456789", "NPM_TOKEN", "github"}, {"glpat-0123456789", "NPM_TOKEN", "gitlab"}, {"0123456789ab", "NPM_TOKEN", "npm"},
		{"re_something_else", "X", ""}, {"wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "AWS_SECRET_ACCESS_KEY_PROD", "aws"}, {"whatever1", "X", ""},
	} {
		if got := Detect(c[0], c[1]); got != c[2] {
			t.Errorf("Detect(%s, %s) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}

// Compares our AWS signature with the one curl makes for the same request.
func TestAWSSignatureMatchesCurl(t *testing.T) {
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("no curl")
	}
	var got *http.Request
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r }))
	defer s.Close()
	c := AWSCreds{ID: "AKIAIOSFODNN7EXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
	cmd := exec.Command(curl, "-s", "--aws-sigv4", "aws:amz:us-east-1:sts", "-K", "-", "-d", "Action=GetCallerIdentity&Version=2011-06-15", s.URL+"/")
	cmd.Stdin = strings.NewReader("user = \"" + c.ID + ":" + c.Secret + "\"\n")
	if out, err := cmd.CombinedOutput(); err != nil || got == nil {
		t.Skipf("curl has no --aws-sigv4: %v %s", err, out)
	}
	want := got.Header.Get("Authorization")
	if !strings.Contains(want, "SignedHeaders=host;x-amz-date,") {
		t.Skipf("curl signs other headers: %s", want)
	}
	at, err := time.Parse("20060102T150405Z", got.Header.Get("X-Amz-Date"))
	if err != nil {
		t.Fatal(err)
	}
	AWSIdentity(context.Background(), s.URL, c, Env{HTTP: http.DefaultClient, Now: func() time.Time { return at }})
	if have := got.Header.Get("Authorization"); strings.ReplaceAll(have, " ", "") != strings.ReplaceAll(want, " ", "") {
		t.Errorf("signature differs:\n%s\n%s", have, want)
	}
}

// Sends made-up tokens to the real APIs: TOKENWARD_LIVE=1 go test -run Live -v
func TestLiveFakeTokensAreInvalid(t *testing.T) {
	if os.Getenv("TOKENWARD_LIVE") == "" {
		t.Skip("set TOKENWARD_LIVE=1")
	}
	var b bytes.Buffer
	for _, p := range table {
		if p.Path == "" {
			continue
		}
		v := "0000000000000000000000000000000000000000"
		if len(p.Prefixes) > 0 {
			v = p.Prefixes[0] + v
		}
		r := Run(context.Background(), &store.Token{Name: "T", Provider: p.Name}, v, Env{})
		if r.Status != "invalid" {
			t.Errorf("%s: %+v", p.Name, r)
		}
		b.WriteString(p.Name + " ")
	}
	t.Log("checked:", b.String())
}
