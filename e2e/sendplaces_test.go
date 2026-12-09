package e2e

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeVendors plays the APIs of every place `ocluso send` writes to itself.
// They answer by host name; only test builds of ocluso can be pointed here.
type fakeVendors struct {
	sync.Mutex
	vals    map[string]string // "host name environment" -> value
	changes map[string]int    // the same -> number of its last change
	n       int
	version int    // Cloudflare: the Worker's
	fail    int    // answer everything with this status
	failPut int    // answer changes with this status, and repeat the request
	slow    bool   // dates don't move
	hidden  bool   // GitLab: values are hidden
	open    bool   // Vercel, Netlify: variables are readable ones
	log     string // method, host, path, login
	puts    int
}

const railwayID = "11111111-2222-3333-4444-555555555555"

func (v *fakeVendors) set(key, value string) {
	v.n++
	v.vals[key], v.changes[key] = value, v.n
	if v.slow {
		v.changes[key] = 1
	}
	if strings.HasPrefix(key, "cloudflare ") {
		v.version++
	}
	v.puts++
}

func (v *fakeVendors) date(key string) string {
	return fmt.Sprintf("2026-01-01T00:%02d:%02dZ", v.changes[key]/60, v.changes[key]%60)
}

func (v *fakeVendors) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	v.Lock()
	defer v.Unlock()
	raw, _ := io.ReadAll(r.Body)
	path := r.URL.EscapedPath()
	v.log += r.Method + " " + r.Host + path + "?" + r.URL.RawQuery + " " + r.Header.Get("Authorization") + r.Header.Get("Private-Token") + "\n"
	say := func(code int, f string, a ...any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		fmt.Fprintf(w, f, a...)
	}
	changes := r.Method != "GET" && (r.Host != "backboard.railway.com" || strings.Contains(string(raw), "mutation"))
	switch {
	case v.fail/100 == 3:
		w.Header().Set("Location", "https://evil.example/")
		w.WriteHeader(v.fail)
		return
	case v.fail != 0:
		say(v.fail, `{"message":"no \u001b[2J way"}`)
		return
	case changes && v.failPut != 0:
		say(v.failPut, `{"message":%q}`, "you sent "+string(raw))
		return
	}
	var body map[string]any
	var list []map[string]any
	json.Unmarshal(raw, &body)
	json.Unmarshal(raw, &list)
	missing := func() { say(404, `{"message":"Not Found"}`) }
	switch r.Method + " " + r.Host + path {
	case "GET api.vercel.com/v9/projects/shop":
		say(200, `{"id":"prj_1","name":"shop","accountId":"team_1"}`)
	case "GET api.vercel.com/v2/teams/team_1":
		say(200, `{"slug":"acme"}`)
	case "GET api.vercel.com/v10/projects/prj_1/env":
		var l []string
		for k := range v.vals {
			if p := strings.Split(k, " "); p[0] == "vercel" {
				kind := "sensitive"
				if v.open {
					kind = "encrypted"
				}
				l = append(l, fmt.Sprintf(`{"id":"%s-%s","key":%q,"type":%q,"target":[%q],"updatedAt":%d}`, p[1], p[2], p[1], kind, p[2], 1700000000000+v.changes[k]))
			}
		}
		say(200, `{"envs":[%s]}`, strings.Join(l, ","))
	case "POST api.vercel.com/v10/projects/prj_1/env":
		if body["type"] != "sensitive" {
			say(400, `{}`)
			return
		}
		v.set(fmt.Sprint("vercel ", body["key"], " ", body["target"].([]any)[0]), body["value"].(string))
		say(201, `{"created":{},"failed":[]}`)

	case "GET api.cloudflare.com/client/v4/accounts":
		say(200, `{"result":[{"id":"0123456789abcdef0123456789abcdef","name":"Acme"}]}`)
	case "GET api.cloudflare.com/client/v4/accounts/0123456789abcdef0123456789abcdef/workers/scripts/shop/versions":
		say(200, `{"result":{"items":[{"id":"v%d","number":%d},{"id":"v%d","number":%d}]}}`, v.version, v.version, v.version-1, v.version-1)
	case "PUT api.cloudflare.com/client/v4/accounts/0123456789abcdef0123456789abcdef/workers/scripts/shop/secrets":
		v.set(fmt.Sprint("cloudflare ", body["name"], " "), body["text"].(string))
		say(200, `{"success":true,"result":{}}`)

	case "GET gitlab.com/api/v4/projects/acme%2Fshop", "GET git.corp.example/api/v4/projects/acme%2Fshop":
		say(200, `{"path_with_namespace":"acme/shop","visibility":"internal"}`)
	case "POST gitlab.com/api/v4/projects/acme%2Fshop/variables", "POST git.corp.example/api/v4/projects/acme%2Fshop/variables":
		if body["masked"] != true || body["raw"] != true {
			say(400, `{}`)
			return
		}
		v.log += fmt.Sprintf("protected=%v\n", body["protected"])
		v.set(fmt.Sprint("gitlab ", body["key"], " ", body["environment_scope"]), body["value"].(string))
		say(201, `{}`)

	case "GET api.netlify.com/api/v1/sites/shop.netlify.app":
		say(200, `{"id":"site1","name":"shop","account_slug":"acme"}`)
	case "POST api.netlify.com/api/v1/accounts/acme/env":
		x := list[0]["values"].([]any)[0].(map[string]any)
		if list[0]["is_secret"] != true || r.URL.Query().Get("site_id") != "site1" {
			say(400, `{}`)
			return
		}
		v.set(fmt.Sprint("netlify ", list[0]["key"], " ", x["context"]), x["value"].(string))
		say(201, `[]`)

	case "GET api.machines.dev/v1/apps/shop":
		say(200, `{"name":"shop","organization":{"name":"Acme"}}`)

	case "GET api.supabase.com/v1/projects/abcdefghijklmnopqrst":
		say(200, `{"name":"Shop"}`)
	case "GET api.supabase.com/v1/projects/abcdefghijklmnopqrst/secrets":
		l := []string{`{"name":"OTHER","value":"digest"}`}
		for k := range v.vals {
			if p := strings.Split(k, " "); p[0] == "supabase" {
				l = append(l, fmt.Sprintf(`{"name":%q,"value":"digest","updated_at":%q}`, p[1], v.date(k)))
			}
		}
		say(200, `[%s]`, strings.Join(l, ","))
	case "POST api.supabase.com/v1/projects/abcdefghijklmnopqrst/secrets":
		v.set(fmt.Sprint("supabase ", list[0]["name"], " "), list[0]["value"].(string))
		say(201, ``)

	case "POST backboard.railway.com/graphql/v2":
		vars := body["variables"].(map[string]any)
		switch q := body["query"].(string); {
		case strings.Contains(q, "variableUpsert"):
			i := vars["i"].(map[string]any)
			if i["skipDeploys"] != true || i["projectId"] != railwayID || i["serviceId"] != "s1" {
				say(400, `{}`)
				return
			}
			v.set(fmt.Sprint("railway ", i["name"], " ", i["environmentId"]), i["value"].(string))
			say(200, `{"data":{"variableUpsert":true}}`)
		case strings.Contains(q, "environment(id"):
			if vars["a"] == nil { // the variable is on the second page
				say(200, `{"data":{"environment":{"variables":{"edges":[{"node":{"id":"x","name":"SHOP_KEY","serviceId":"other","updatedAt":"x"}}],"pageInfo":{"hasNextPage":true,"endCursor":"2"}}}}}`)
				return
			}
			var l []string
			for k := range v.vals {
				if p := strings.Split(k, " "); p[0] == "railway" && p[2] == vars["e"] {
					l = append(l, fmt.Sprintf(`{"node":{"id":"id-%s","name":%q,"serviceId":"s1","updatedAt":%q}}`, p[1], p[1], v.date(k)))
				}
			}
			say(200, `{"data":{"environment":{"variables":{"edges":[%s],"pageInfo":{"hasNextPage":false}}}}}`, strings.Join(l, ","))
		case vars["p"] != railwayID:
			say(200, `{"errors":[{"message":"Project not found"}],"data":null}`)
		default:
			say(200, `{"data":{"project":{"name":"Shop","environments":{"edges":[{"node":{"id":"production","name":"production"}}]},"services":{"edges":[{"node":{"id":"s1","name":"web app"}}]}}}}`)
		}

	default: // one variable of a place
		i := strings.LastIndexByte(path, '/')
		dir, name := r.Host+path[:i], path[i+1:]
		scope := ""
		if f, ok := body["filter"].(map[string]any); ok {
			scope = fmt.Sprint(f["environment_scope"])
		} else {
			scope = r.URL.Query().Get("filter[environment_scope]")
		}
		switch {
		case dir == "api.vercel.com/v9/projects/prj_1/env" && r.Method == "PATCH":
			v.set("vercel "+strings.Replace(name, "-", " ", 1), body["value"].(string))
			say(200, `{}`)
		case strings.HasPrefix(dir, "api.cloudflare.com/") && strings.HasSuffix(dir, "/shop/secrets") && r.Method == "GET":
			if v.vals["cloudflare "+name+" "] == "" {
				missing()
				return
			}
			say(200, `{"result":{"name":%q,"type":"secret_text"}}`, name)
		case strings.HasSuffix(dir, "/api/v4/projects/acme%2Fshop/variables"):
			k := "gitlab " + name + " " + scope
			if v.vals[k] == "" {
				missing()
				return
			}
			if r.Method == "PUT" {
				v.set(k, body["value"].(string))
			}
			val, _ := json.Marshal(v.vals[k])
			if v.hidden {
				val = []byte("null")
			}
			say(200, `{"key":%q,"value":%s,"protected":true,"environment_scope":%q}`, name, val, scope)
		case dir == "api.netlify.com/api/v1/accounts/acme/env":
			var ctx []string
			last := ""
			for k := range v.vals {
				if p := strings.Split(k, " "); p[0] == "netlify" && p[1] == name {
					ctx = append(ctx, fmt.Sprintf(`{"context":%q}`, p[2]))
					if last == "" || v.changes[k] > v.changes[last] {
						last = k
					}
				}
			}
			if last == "" {
				missing()
				return
			}
			if r.Method == "PATCH" {
				v.set(fmt.Sprint("netlify ", name, " ", body["context"]), body["value"].(string))
				say(201, `{}`)
				return
			}
			say(200, `{"key":%q,"is_secret":%v,"updated_at":%q,"values":[%s]}`, name, !v.open, v.date(last), strings.Join(ctx, ","))
		case dir == "api.machines.dev/v1/apps/shop/secrets":
			k := "fly " + name + " "
			if r.Method == "POST" {
				v.set(k, body["value"].(string))
				say(201, `{"name":%q,"version":%d}`, name, v.n)
			} else if v.vals[k] == "" {
				missing()
			} else {
				say(200, `{"name":%q,"updated_at":%q}`, name, v.date(k))
			}
		default:
			missing()
		}
	}
}

func newVendors(t *testing.T, s *sandbox) (*fakeVendors, []string) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, DNSNames: []string{"api.vercel.com", "api.cloudflare.com", "gitlab.com", "git.corp.example", "api.netlify.com", "api.machines.dev", "backboard.railway.com", "api.supabase.com", "evil.example"}}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	must(t, err == nil, "cert: %v", err)
	ca := filepath.Join(s.root, "vendors-ca.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	v := &fakeVendors{vals: map[string]string{}, changes: map[string]int{}, version: 7}
	up := httptest.NewUnstartedServer(v)
	up.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}}}
	up.StartTLS()
	t.Cleanup(up.Close)
	return v, []string{"OCLUSO_TEST_UPSTREAM=" + up.Listener.Addr().String(), "OCLUSO_TEST_UPSTREAM_CA=" + ca}
}

func (v *fakeVendors) do(f func()) { v.Lock(); defer v.Unlock(); f() }

func (v *fakeVendors) at(key string) string { v.Lock(); defer v.Unlock(); return v.vals[key] }

// Every place: the first time, a rotation, somebody else's change, and answers
// that are not a yes.
func TestSendPlaces(t *testing.T) {
	for _, c := range []struct{ login, place, full, key, auth, when, changed string }{
		{"VERCEL_TOKEN", "vercel:shop", "vercel:acme/shop (SHOP_KEY, environment production)", "vercel SHOP_KEY production", "Bearer ", "next deployment", "changed at Vercel"},
		{"CLOUDFLARE_API_TOKEN", "cloudflare:shop", "cloudflare:0123456789abcdef0123456789abcdef/shop (SHOP_KEY)", "cloudflare SHOP_KEY ", "Bearer ", "counts at once", "can't tell whether"},
		{"GITLAB_TOKEN", "gitlab:acme/shop", "gitlab:acme/shop (SHOP_KEY)", "gitlab SHOP_KEY *", "", "Jobs that start from now on", "changed at GitLab"},
		{"NETLIFY_AUTH_TOKEN", "netlify:shop", "netlify:shop (SHOP_KEY, environment production)", "netlify SHOP_KEY production", "Bearer ", "next build and deploy", "changed at Netlify"},
		{"FLY_API_TOKEN", "fly:shop", "fly:shop (SHOP_KEY)", "fly SHOP_KEY ", "FlyV1 ", "Ocluso restarts nothing", "changed at Fly.io"},
		{"RAILWAY_API_TOKEN", "railway:" + railwayID + "/web app", "railway:" + railwayID + "/web app (SHOP_KEY, environment production)", "railway SHOP_KEY production", "Bearer ", "next deployment", "changed at Railway"},
		{"SUPABASE_ACCESS_TOKEN", "supabase:abcdefghijklmnopqrst", "supabase:abcdefghijklmnopqrst (SHOP_KEY)", "supabase SHOP_KEY ", "Bearer ", "use it at once", "changed at Supabase"},
	} {
		t.Run(c.login, func(t *testing.T) {
			t.Parallel()
			s := newSandbox(t)
			v, env := newVendors(t, s)
			var keys []string
			fresh := func() string { keys = append(keys, randomToken("zz_", 36)); return keys[len(keys)-1] }
			login := map[string]string{"FLY_API_TOKEN": "fm2_"}[c.login] + randomToken("", 40)
			_, errb, code := s.tw(fresh(), nil, "add", "SHOP_KEY")
			must(t, code == 0, "add: %s", errb)

			_, errb, code = s.tw("", append(env, "CLAUDECODE=1"), "send", "SHOP_KEY", c.place, "--yes")
			must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
			_, errb, code = s.tw("", env, "send", "SHOP_KEY", c.place, "--yes")
			must(t, code != 0 && strings.Contains(errb, "ocluso add "+c.login), "no token: %s", errb)
			_, errb, code = s.tw(login, nil, "add", c.login)
			must(t, code == 0, "add: %s", errb)
			_, errb, code = s.tw("", env, "send", "SHOP_KEY", c.place)
			must(t, code != 0 && strings.Contains(errb, "nothing was sent") && v.log == "", "no yes: %s", errb)

			// Nothing is sent after an answer that isn't a yes, and no redirect is followed.
			for _, f := range []int{401, 403, 404, 302, 308, 500} {
				v.do(func() { v.fail = f })
				_, errb, code = s.tw("", env, "send", "SHOP_KEY", c.place, "--yes")
				must(t, code != 0 && (f == 404 || f == 403 && c.auth+c.login == "Bearer CLOUDFLARE_API_TOKEN" || strings.Contains(errb, fmt.Sprintf("HTTP %d", f))) && !strings.Contains(errb, "\x1b"), "%d: %s", f, errb)
				must(t, f != 401 || strings.Contains(errb, "ocluso rotate "+c.login), "401: %s", errb)
				must(t, f != 403 || strings.Contains(errb, "It needs: ") || strings.Contains(errb, "can't list your Cloudflare accounts"), "403: %s", errb)
			}
			v.do(func() { v.fail = 0 })
			must(t, v.puts == 0 && !strings.Contains(v.log, "evil.example"), "sent too early: %s", v.log)

			out := onTTY(t, s, s.home, env, [][2]string{{"Send it? [y/N] ", "n\n"}}, "send", "SHOP_KEY", c.place)
			must(t, strings.Contains(out, "can read it") && strings.Contains(out, c.when) && strings.Contains(out, c.login+" signs in there") && strings.Contains(out, "Nothing was sent") && v.at(c.key) == "", "no: %s", out)
			out = onTTY(t, s, s.home, env, [][2]string{{"Send it? [y/N] ", "y\n"}}, "send", "SHOP_KEY", c.place)
			must(t, strings.Contains(out, "Sent SHOP_KEY to "+c.full) && v.at(c.key) == keys[0], "send: %s", out)
			for _, l := range strings.Split(strings.TrimSpace(v.log), "\n") {
				must(t, strings.HasSuffix(l, " "+c.auth+login) || l == "protected=true", "login: %s", l)
			}
			out, _, _ = s.tw("", nil, "log", "--json")
			must(t, strings.Count(out, `sent: `) == 1 && strings.Contains(out, "sent: "+c.full), "log: %s", out)

			// Our own copy needs no second question, and a rotation replaces it.
			out, errb, code = s.tw("", env, "send", "SHOP_KEY", c.place, "--yes")
			must(t, code == 0 && !strings.Contains(out, "There already is"), "again: %s %s", out, errb)
			out, errb, code = s.tw(fresh(), env, "rotate", "SHOP_KEY", "--stdin")
			must(t, code == 0 && v.at(c.key) == keys[1] && strings.Contains(out, "Updated the copy in "+c.full) && strings.Contains(out, c.when), "rotate: %s %s", out, errb)

			// Somebody else's value stays.
			theirs := randomToken("their_", 30)
			v.do(func() { v.set(c.key, theirs) })
			_, errb, code = s.tw(fresh(), env, "rotate", "SHOP_KEY", "--stdin")
			must(t, code == 0 && v.at(c.key) == theirs && strings.Contains(errb, c.changed) && strings.Contains(errb, "--login "+c.login), "theirs: %s", errb)
			out, errb, code = s.tw("", env, "send", "SHOP_KEY", c.place, "--yes")
			must(t, code != 0 && v.at(c.key) == theirs && strings.Contains(out, "There already is a value") && strings.Contains(errb, "--force"), "overwrite: %s %s", out, errb)
			_, errb, code = s.tw("", env, "send", "SHOP_KEY", c.place, "--yes", "--force")
			must(t, code == 0 && v.at(c.key) == keys[2], "force: %s", errb)

			// Cut off: the rotation stands, the vendor's words don't show the key, and `send NAME` catches up.
			v.do(func() { v.failPut = 502 })
			_, errb, code = s.tw(fresh(), env, "rotate", "SHOP_KEY", "--stdin")
			must(t, code == 0 && v.at(c.key) == keys[2] && strings.Contains(errb, "can't tell whether the key arrived"), "502: %s", errb)
			v.do(func() { v.failPut = 0 })
			out, errb, code = s.tw("", env, "send", "SHOP_KEY")
			must(t, code == 0 && v.at(c.key) == keys[3], "catch up: %s %s", out, errb)

			// Deleted there: not put back.
			v.do(func() { delete(v.vals, c.key) })
			_, errb, _ = s.tw(fresh(), env, "rotate", "SHOP_KEY", "--stdin")
			must(t, v.at(c.key) == "" && strings.Contains(errb, "any more"), "deleted: %s", errb)
			_, errb, code = s.tw("", env, "send", "SHOP_KEY", "--forget", strings.Split(c.full, " (")[0])
			must(t, code == 0, "forget: %s", errb)
			for _, k := range append(keys, login) {
				must(t, !strings.Contains(strings.ReplaceAll(v.log, c.auth+login, ""), k), "a key in an address")
				s.assertNoLeak(k)
			}
			s.assertNoLeak(theirs)
		})
	}
}

// Places that share one date or version with other copies.
func TestSendSharedDates(t *testing.T) {
	s := newSandbox(t)
	v, env := newVendors(t, s)
	for _, n := range []string{"LIVE_KEY", "TEST_KEY", "NETLIFY_AUTH_TOKEN", "CLOUDFLARE_API_TOKEN"} {
		s.tw(randomToken("zz_", 36), nil, "add", n)
	}
	for _, c := range [][]string{{"LIVE_KEY", "netlify:shop", "--as", "PAY"}, {"TEST_KEY", "netlify:shop", "--as", "PAY", "--env", "deploy-preview"}, {"LIVE_KEY", "cloudflare:shop"}, {"TEST_KEY", "cloudflare:shop"}} {
		out, errb, code := s.tw("", env, append([]string{"send", "--yes"}, c...)...)
		must(t, code == 0, "%v: %s %s", c, out, errb)
	}
	live, test := randomToken("zz_", 36), randomToken("zz_", 36)
	out, errb, _ := s.tw(live, env, "rotate", "LIVE_KEY", "--stdin")
	must(t, strings.Count(out, "Updated the copy") == 2, "live: %s %s", out, errb)
	out, errb, _ = s.tw(test, env, "rotate", "TEST_KEY", "--stdin")
	must(t, strings.Count(out, "Updated the copy") == 2, "test: %s %s", out, errb)
	must(t, v.at("netlify PAY production") == live && v.at("netlify PAY deploy-preview") == test && v.at("cloudflare LIVE_KEY ") == live && v.at("cloudflare TEST_KEY ") == test, "values: %v", v.vals)

	// New code in the Worker: ocluso can't tell, so a person decides.
	v.do(func() { v.version++ })
	newest := randomToken("zz_", 36)
	_, errb, _ = s.tw(newest, env, "rotate", "LIVE_KEY", "--stdin")
	must(t, strings.Contains(errb, "can't tell whether somebody else changed it at Cloudflare") && v.at("cloudflare LIVE_KEY ") == live, "new code: %s", errb)
	out = onTTY(t, s, s.home, env, [][2]string{{"Replace it with the new LIVE_KEY? [y/N] ", "y\n"}}, "send", "LIVE_KEY")
	must(t, v.at("cloudflare LIVE_KEY ") == newest, "yes: %s", out)

	// One key's copy overwritten by another key is no longer the first one's.
	_, errb, code := s.tw("", env, "send", "TEST_KEY", "netlify:shop", "--as", "PAY", "--yes", "--force")
	must(t, code == 0, "take over: %s", errb)
	_, errb, _ = s.tw(randomToken("zz_", 36), env, "rotate", "LIVE_KEY", "--stdin")
	must(t, v.at("netlify PAY production") == test && strings.Contains(errb, "changed at Netlify"), "taken over: %s", errb)
}

func TestSendPlaceRules(t *testing.T) {
	s := newSandbox(t)
	v, env := newVendors(t, s)
	key, work := randomToken("zz_", 36), randomToken("glpat-", 30)
	s.tw(key, nil, "add", "SHOP_KEY")
	s.tw("short7!", nil, "add", "SHORT")
	s.tw(work, nil, "add", "GITLAB_WORK", "--provider", "gitlab", "--api-url", "https://git.corp.example")
	s.tw(randomToken("sk-proj-", 40), nil, "add", "OPENAI_API_KEY")
	fails := func(want string, args ...string) {
		t.Helper()
		out, errb, code := s.tw("", env, append([]string{"send", "--yes"}, args...)...)
		must(t, code != 0 && strings.Contains(errb, want), "%v: %s %s", args, out, errb)
	}
	// The token of one's own server goes only there.
	fails("needs a GitLab token", "SHOP_KEY", "gitlab:acme/shop")
	fails("is not a token for gitlab.com", "SHOP_KEY", "gitlab:acme/shop", "--login", "GITLAB_WORK")
	fails("needs a GitLab token", "SHOP_KEY", "gitlab:evil.example/acme/shop")
	fails("not a token for Vercel", "SHOP_KEY", "vercel:shop", "--login", "OPENAI_API_KEY")
	for _, p := range []string{"vercel:", "vercel:a/b/c", "vercel:../x", "gitlab:shop", "cloudflare:a/b", "netlify:a/b", "fly:a/b", "railway:shop/web", "supabase:shop", "supabase:abcdefghijklmnopqrsT", "heroku:shop"} {
		fails("", "SHOP_KEY", p)
	}
	fails("--env is production, preview or development", "SHOP_KEY", "vercel:shop", "--env", "prod")
	fails("no environments", "SHOP_KEY", "fly:shop", "--env", "prod")
	fails("--app is for GitHub", "SHOP_KEY", "fly:shop", "--app", "actions")
	fails("--login", "SHOP_KEY", "github:acme/shop", "--login", "GITLAB_WORK")
	fails("start with SUPABASE_", "SHOP_KEY", "supabase:abcdefghijklmnopqrst", "--as", "SUPABASE_X")
	must(t, v.log == "", "nothing may be asked: %s", v.log)
	out, errb, code := s.tw("", env, "send", "SHOP_KEY", "gitlab:git.corp.example/acme/shop", "--all-branches", "--env", "staging", "--yes")
	must(t, code == 0 && v.at("gitlab SHOP_KEY staging") == key && strings.Contains(out, "an internal GitLab project") && strings.Contains(out, "every branch") && strings.Contains(v.log, "protected=false"), "own server: %s %s", out, errb)
	must(t, !strings.Contains(v.log, " gitlab.com/"), "host: %s", v.log)
	fails("only for protected branches", "SHOP_KEY", "gitlab:git.corp.example/acme/shop", "--env", "staging", "--all-branches")
	fails("can't hide a key", "SHORT", "gitlab:git.corp.example/acme/shop")

	// Hidden at GitLab: no way to tell, so it stays.
	v.do(func() { v.hidden = true })
	_, errb, _ = s.tw(randomToken("zz_", 36), env, "rotate", "SHOP_KEY", "--stdin")
	must(t, v.at("gitlab SHOP_KEY staging") == key && strings.Contains(errb, "can't tell whether somebody else changed it at GitLab"), "hidden: %s", errb)

	// Readable variables are not filled with a key.
	s.tw(randomToken("", 24), nil, "add", "VERCEL_TOKEN")
	s.tw(randomToken("nfp_", 36), nil, "add", "NETLIFY_AUTH_TOKEN")
	v.do(func() {
		v.open = true
		v.set("vercel SHOP_KEY production", "x")
		v.set("netlify SHOP_KEY production", "x")
	})
	fails("can read", "SHOP_KEY", "vercel:shop", "--force")
	fails("can read", "SHOP_KEY", "netlify:shop", "--force")
	must(t, v.at("vercel SHOP_KEY production") == "x" && v.at("netlify SHOP_KEY production") == "x", "replaced")
	v.do(func() { v.open = false })

	// The vendor's date doesn't move: ocluso doesn't take the old one for its own.
	v.do(func() { v.slow = true; v.set("vercel SLOW production", "x") })
	out, errb, code = s.tw("", env, "send", "SHOP_KEY", "vercel:shop", "--as", "SLOW", "--yes", "--force")
	must(t, code == 0 && strings.Contains(out, "When in doubt, it asks you first"), "slow: %s %s", out, errb)
	was := v.at("vercel SLOW production")
	_, errb, _ = s.tw(randomToken("zz_", 36), env, "rotate", "SHOP_KEY", "--stdin")
	must(t, v.at("vercel SLOW production") == was && strings.Contains(errb, "can't tell whether somebody else changed it at Vercel"), "slow: %s", errb)
	out, _, _ = s.tw("", env, "send", "SHOP_KEY", "vercel:shop", "--as", "VITE_KEY", "--yes")
	must(t, strings.Contains(out, "CAREFUL"), "public name: %s", out)

	// Two tokens for one vendor: say which.
	s.tw(randomToken("", 24), nil, "add", "VERCEL_OTHER", "--provider", "vercel")
	fails("--login VERCEL_OTHER", "SHOP_KEY", "vercel:shop", "--as", "B")
	_, errb, code = s.tw("", env, "send", "SHOP_KEY", "vercel:shop", "--as", "B", "--yes", "--login", "VERCEL_TOKEN")
	must(t, code == 0, "login: %s", errb)

	// The list for a new computer takes the places along, and checks them.
	list := filepath.Join(s.root, "l.json")
	_, errb, code = s.tw("", env, "move", "--save", list)
	must(t, code == 0, "move: %s", errb)
	b, _ := os.ReadFile(list)
	n := newSandbox(t)
	out, _, _ = n.tw("", nil, "move", list, "--dry-run")
	must(t, strings.Contains(out, "it is also sent to vercel:acme/shop"), "move: %s", out)
	os.WriteFile(list, []byte(strings.ReplaceAll(string(b), "vercel:acme/shop", "vercel:acme/../shop")), 0o600)
	out, _, _ = n.tw("", nil, "move", list, "--dry-run")
	must(t, strings.Contains(out, "Left out: SHOP_KEY"), "tampered: %s", out)

	out, _, _ = s.tw("", nil, "_complete", "send", "SHOP_KEY", "v")
	must(t, strings.Contains(out, "vercel:acme/shop\n") && strings.Contains(out, "vercel:\t"), "completion: %s", out)
	s.assertNoLeak(key)
	s.assertNoLeak(work)
}
