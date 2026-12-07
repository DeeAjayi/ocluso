package e2e

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAPI is an HTTPS server that calls itself api.openai.com. Only test
// builds of ocluso can be pointed at it.
func fakeAPI(t *testing.T, s *sandbox) (env []string, auths func() []string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames: []string{"api.openai.com", "api.anthropic.com", "ai.corp.example"}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	must(t, err == nil, "cert: %v", err)
	ca := filepath.Join(s.root, "fake-ca.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	var mu sync.Mutex
	var got []string
	up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		auth := r.Header.Get("Authorization") + r.Header.Get("X-Api-Key")
		mu.Lock()
		got = append(got, r.Host+r.URL.Path+" "+auth)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"x","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"hi, your key is %s"}}],"got":%d}`, auth, len(b))
	}))
	up.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}}}
	up.StartTLS()
	t.Cleanup(up.Close)
	return []string{"OCLUSO_TEST_UPSTREAM=" + up.Listener.Addr().String(), "OCLUSO_TEST_UPSTREAM_CA=" + ca}, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
}

const askScript = `curl -sS -H "Authorization: Bearer $OPENAI_API_KEY" -d '{}' "$OPENAI_BASE_URL/chat/completions"; echo`

func TestStandIn(t *testing.T) {
	s := newSandbox(t)
	api, auths := fakeAPI(t, s)
	key := randomToken("sk-proj-", 40)
	_, errb, code := s.tw(key, api, "add", "OPENAI_API_KEY")
	must(t, code == 0, "add: %s", errb)
	gh := randomToken("ghp_", 36)
	s.tw(gh, nil, "add", "GITHUB_TOKEN")
	real := "api.openai.com/v1/chat/completions Bearer " + key

	// The program can use the key. Its environment, written to a file so that
	// masking plays no part, does not hold it, and neither does the answer.
	dump := filepath.Join(s.root, "dump")
	script := askScript + `; env > "` + dump + `"; cat "` + dump + `"; curl -sS -H "Authorization: Bearer $OPENAI_API_KEY" -d '{}' "$OPENAI_BASE_URL/chat/completions" >> "` + dump + `"`
	for _, extra := range []string{"X=1", "CLAUDECODE=1", "MY_COPY=key:" + key, "OPENAI_BASE_URL=https://api.openai.com/v1", "HTTP_PROXY=http://127.0.0.1:9"} {
		out, errb, code := s.tw("", append(api, extra), "run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "sh", "-c", script)
		must(t, code == 0 && strings.Contains(out, "hi, your key is Bearer ****"), "%s: %s %s", strings.SplitN(extra, "=", 2)[0], out, errb)
		a := auths()
		must(t, len(a) == 2 && a[0] == real && a[1] == real, "the provider got %d requests", len(a))
		b, _ := os.ReadFile(dump)
		must(t, !strings.Contains(string(b), key) && strings.Contains(string(b), "OPENAI_API_KEY=sk-ocluso-standin-"), "environment: %s", b)
		must(t, !strings.Contains(out, "ocluso-standin-"), "the stand-in was printed: %s", out)
		if strings.HasPrefix(extra, "MY_COPY") {
			must(t, strings.Contains(string(b), "MY_COPY=key:sk-ocluso-standin-"), "a copy in the shell: %s", b)
		}
	}

	// What can't work is refused before anything starts.
	for _, c := range []struct {
		env  string
		args []string
		says string
	}{
		{"OPENAI_BASE_URL=https://gateway.example/v1", []string{"--stand-in", "-t", "OPENAI_API_KEY"}, "$OPENAI_BASE_URL is set to"},
		{"OPENAI_API_BASE=https://gateway.example/v1", []string{"--stand-in", "-t", "OPENAI_API_KEY"}, "$OPENAI_API_BASE is set to"},
		{"X=1", []string{"--stand-in", "-t", "GITHUB_TOKEN"}, "only works for openai, anthropic, gemini, groq"},
		{"X=1", []string{"--stand-in=NOPE", "-t", "OPENAI_API_KEY"}, "add -t NOPE"},
	} {
		out, errb, code := s.tw("", append(api, c.env), append(append([]string{"run"}, c.args...), "--", "echo", "STARTED")...)
		must(t, code != 0 && !strings.Contains(out, "STARTED") && strings.Contains(errb, c.says), "%v %s: %s %s", c.args, c.env, out, errb)
	}
	_, errb, code = s.tw("", api, "run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "echo", "x"+key)
	must(t, code != 0 && strings.Contains(errb, "contains the real key"), "key in the command: %s", errb)
	out, errb, code := s.tw("", api, "run", "--stand-in=OPENAI_API_KEY", "-t", "OPENAI_API_KEY", "-t", "GITHUB_TOKEN", "--", "sh", "-c", askScript+"; echo ${#GITHUB_TOKEN}")
	must(t, code == 0 && strings.Contains(out, "hi, your key") && strings.Contains(out, "\n40\n"), "one of two: %s %s", out, errb)

	// As the key's default: shims, agents and MCP, with no way back for agents.
	_, errb, code = s.tw("", nil, "edit", "GITHUB_TOKEN", "--stand-in")
	must(t, code != 0 && strings.Contains(errb, "only works for"), "unsupported default: %s", errb)
	_, errb, code = s.tw("", nil, "edit", "OPENAI_API_KEY", "--stand-in", "--for", "ask")
	must(t, code == 0, "edit: %s", errb)
	_, _, code = s.tw("", []string{"CLAUDECODE=1"}, "edit", "OPENAI_API_KEY", "--no-stand-in")
	must(t, code != 0, "an agent turned it off")
	os.WriteFile(filepath.Join(s.fakebin, "ask"), []byte("#!/bin/sh\n"+script+"\n"), 0o755)
	path := "PATH=" + filepath.Join(s.home, ".config", "ocluso", "shims") + ":" + s.fakebin + ":" + filepath.Join(s.home, ".local", "bin") + ":/usr/bin:/bin"
	auths()
	out, errb, code = s.run(s.home, "", s.env(append(api, path)...), "/bin/sh", "-c", "ask")
	b, _ := os.ReadFile(dump)
	must(t, code == 0 && strings.Contains(out, "hi, your key") && !strings.Contains(string(b), key) && len(auths()) == 2, "shim: %s %s", out, errb)
	out, errb, _ = s.run(s.home, "", s.env(append(api, path, "OPENAI_BASE_URL=https://gateway.example")...), "/bin/sh", "-c", `ask >/dev/null 2>&1; printf '#!/bin/sh\necho "k=$OPENAI_API_KEY."\n' > `+s.fakebin+`/ask; ask`)
	must(t, strings.Contains(out, "k=.") && strings.Contains(errb, "key not given to ask"), "shim with a gateway: %s %s", out, errb)
	mc := startMCP(t, s, api...)
	os.WriteFile(filepath.Join(s.fakebin, "dumpenv"), []byte("#!/bin/sh\nprintenv > \"$1\"\n"), 0o755) // what a program could do
	mc.call(1, "run_command", map[string]any{"command": filepath.Join(s.fakebin, "dumpenv") + " " + dump, "tokens": []string{"OPENAI_API_KEY"}})
	mc.wait(1, 20*time.Second)
	b, _ = os.ReadFile(dump)
	must(t, strings.Contains(string(b), "OPENAI_API_KEY=sk-ocluso-standin-") && !strings.Contains(string(b), key), "MCP: %s", b)

	out, _, _ = s.tw("", nil, "log", "--json")
	must(t, strings.Contains(out, "stand-in: OPENAI_API_KEY"), "log: %s", out)
	s.assertNoLeak(gh)
	s.assertNoLeak(key)
}

// A run with --stand-in holds for shims and an ocluso further down too.
func TestStandInReachesFurtherDown(t *testing.T) {
	s := newSandbox(t)
	api, auths := fakeAPI(t, s)
	key := randomToken("sk-proj-", 40)
	s.tw(key, api, "add", "OPENAI_API_KEY", "--for", "ask")
	dump := filepath.Join(s.root, "dump")
	os.WriteFile(filepath.Join(s.fakebin, "ask"), []byte("#!/bin/sh\nprintenv OPENAI_API_KEY >> '"+dump+"'\n"+askScript+"\n"), 0o755)
	path := "PATH=" + filepath.Join(s.home, ".config", "ocluso", "shims") + ":" + s.fakebin + ":" + filepath.Join(s.home, ".local", "bin") + ":/usr/bin:/bin"
	out, errb, code := s.run(s.home, "", s.env(append(api, path)...), twBin, "run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "sh", "-c", "ask; ocluso run -t OPENAI_API_KEY -- ask")
	b, _ := os.ReadFile(dump)
	must(t, code == 0 && strings.Count(out, "hi, your key") == 2 && len(auths()) == 2, "nested: %s %s", out, errb)
	must(t, strings.Count(string(b), "sk-ocluso-standin-") == 2 && !strings.Contains(string(b), key), "a nested command got: %s", b)

	// What the command leaves running loses access when it ends.
	s.tw("", nil, "edit", "OPENAI_API_KEY", "--for", "")
	late := filepath.Join(s.root, "late")
	s.tw("", api, "run", "--stand-in", "-t", "OPENAI_API_KEY", "--", "sh", "-c", "(sleep 1; "+strings.TrimSuffix(askScript, "; echo")+") > '"+late+"' 2>&1 &")
	for i := 0; i < 100; i++ {
		if b, _ := os.ReadFile(late); len(b) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	b, _ = os.ReadFile(late)
	must(t, regexp.MustCompile(`(?i)connect|refused`).Match(b) && len(auths()) == 0, "after the end: %s", b)
	s.assertNoLeak(key)
}
