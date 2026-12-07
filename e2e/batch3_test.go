package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const fakeAWS = `#!/bin/sh
[ -n "$AWS_PROFILE$AWS_ACCESS_KEY_ID" ] && { echo "environment leaked into aws" >&2; exit 9; }
case "$*" in
  *"--profile prod "*|*"--profile prod") ;;
  *) echo "Error when retrieving token from sso: Token has expired and refresh failed" >&2; exit 255;;
esac
echo '{"Version":1,"AccessKeyId":"ASIAFAKE","SecretAccessKey":"fake-secret-0123456789","SessionToken":"fake-session-0123456789","Expiration":"2030-01-01T00:00:00+00:00"}'
`

func TestAWSProfileToken(t *testing.T) {
	s := newSandbox(t)
	os.WriteFile(filepath.Join(s.fakebin, "aws"), []byte(fakeAWS), 0o755)
	os.WriteFile(filepath.Join(s.fakebin, "tf"), []byte("#!/bin/sh\necho \"id=$AWS_ACCESS_KEY_ID region=$AWS_REGION secret=$AWS_SECRET_ACCESS_KEY session=$AWS_SESSION_TOKEN\"\n"), 0o755)
	os.MkdirAll(filepath.Join(s.home, ".aws"), 0o700)
	os.WriteFile(filepath.Join(s.home, ".aws", "config"), []byte("[default]\nregion = us-east-1\n[profile prod]\nsso_session = corp\nregion=eu-west-1\n[profile dev]\nsso_session = corp\n[sso-session corp]\nsso_start_url = https://x\n"), 0o600)
	out, _, _ := s.tw("", nil, "aws-profiles", "--json")
	must(t, strings.Contains(out, `{"name":"prod","sso":true,"region":"eu-west-1","login":"prod"}`) && !strings.Contains(out, `"corp"`), "profiles: %s", out)

	_, _, code := s.tw("", nil, "add", "x", "--aws-profile", "nope")
	must(t, code != 0, "unknown profile accepted")
	_, _, code = s.tw("", []string{"CLAUDECODE=1"}, "add", "x", "--aws-profile", "prod")
	must(t, code != 0, "an agent added a profile")
	for _, p := range []string{"prod", "dev"} {
		_, errb, code := s.tw("", nil, "add", p+"-aws", "--aws-profile", p)
		must(t, code == 0, "add %s: %s", p, errb)
	}
	env := []string{"AWS_PROFILE=other"}
	out, errb, code := s.tw("", env, "run", "-t", "prod-aws", "--", "tf")
	must(t, code == 0 && strings.Contains(out, "id=ASIAFAKE region=eu-west-1 secret=[REDACTED:prod-aws] session=[REDACTED:prod-aws]"), "run: %s %s", out, errb)
	_, errb, code = s.tw("", nil, "run", "-t", "dev-aws", "--", "tf")
	must(t, code != 0 && strings.Contains(errb, "ocluso login dev-aws"), "ended session: %s", errb)
	_, errb, code = s.tw("", nil, "run", "-t", "prod-aws", "-t", "dev-aws", "--", "tf")
	must(t, code != 0 && strings.Contains(errb, "choose one"), "two profiles: %s", errb)
	s.tw("AKIAIOSFODNN7EXAMPLE", nil, "add", "AWS_ACCESS_KEY_ID")
	s.tw("wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", nil, "add", "AWS_SECRET_ACCESS_KEY", "--for", "tf")
	for _, order := range [][]string{{"prod-aws", "AWS_SECRET_ACCESS_KEY"}, {"AWS_SECRET_ACCESS_KEY", "prod-aws"}} {
		_, errb, code = s.tw("", nil, "run", "-t", order[0], "-t", order[1], "--", "tf")
		must(t, code != 0 && strings.Contains(errb, "choose one"), "profile and key: %s", errb)
	}
	_, errb, code = s.tw("", nil, "run", "-t", "prod-aws", "-t", "AWS_ACCESS_KEY_ID", "--", "tf")
	must(t, code != 0 && strings.Contains(errb, "choose one"), "profile and key ID mixed: %s", errb)
	for _, c := range [][]string{{"run", "-e", "FOO=prod-aws", "--", "tf"}, {"map", "prod-aws", "FOO"}} {
		_, _, code = s.tw("", nil, c...)
		must(t, code != 0, "%v succeeded", c)
	}
	out, _, _ = s.tw("", []string{"AWS_REGION=us-west-2", "AWS_PROFILE=dev"}, "run", "-t", "prod-aws", "--", "sh", "-c", "echo region=$AWS_REGION profile=$AWS_PROFILE.")
	must(t, strings.Contains(out, "region=us-west-2 profile=."), "environment: %s", out)

	// A binding never overrides credentials chosen for this command.
	s.tw("", nil, "add", "bound-aws", "--aws-profile", "prod", "--for", "tf2")
	os.WriteFile(filepath.Join(s.fakebin, "tf2"), []byte("#!/bin/sh\necho \"tf2 id=$AWS_ACCESS_KEY_ID profile=$AWS_PROFILE\"\n"), 0o755)
	path := "PATH=" + filepath.Join(s.home, ".config", "ocluso", "shims") + ":" + s.fakebin + ":" + filepath.Join(s.home, ".local", "bin") + ":/usr/bin:/bin"
	for env, want := range map[string]string{"X=1": "id=ASIAFAKE profile=", "AWS_PROFILE=dev": "id= profile=dev", "AWS_ACCESS_KEY_ID=OUTER": "id=OUTER", "OCLUSO_NO_INJECT=1": "id= profile="} {
		out, errb, _ = s.run(s.home, "", s.env(path, env), "/bin/sh", "-c", "tf2")
		must(t, strings.Contains(out, want), "%s: %s %s", env, out, errb)
	}
	_, errb, code = s.tw("", nil, "edit", "prod-aws", "--for", "tf")
	must(t, code != 0 && strings.Contains(errb, "already gets its AWS credentials"), "double binding: %s", errb)
	out, _, _ = s.tw("", nil, "check", "dev-aws")
	must(t, strings.Contains(out, "skipped") && strings.Contains(out, "has ended"), "check: %s", out)
	for _, c := range [][]string{{"rotate", "prod-aws", "--stdin"}, {"migrate", "--to", "nope"}} {
		_, _, code = s.tw("x", nil, c...)
		must(t, code != 0, "%v succeeded", c)
	}
	_, errb, code = s.tw("", nil, "rm", "prod-aws", "--yes")
	must(t, code == 0, "rm: %s", errb)
}

func TestGitLabRotatesItself(t *testing.T) {
	s := newSandbox(t)
	cur, fail := "glpat-old-0123456789", false
	var mu sync.Mutex
	set := func(v bool) { mu.Lock(); fail = v; mu.Unlock() }
	now := func() string { mu.Lock(); defer mu.Unlock(); return cur }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("PRIVATE-TOKEN") != cur {
			w.WriteHeader(401)
			return
		}
		if r.Method == "POST" {
			if fail {
				w.WriteHeader(403)
				return
			}
			cur = "glpat-new-0123456789"
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"token":%q}`, cur)
			return
		}
		fmt.Fprint(w, `{"name":"ci","active":true,"expires_at":"2030-01-01"}`)
	}))
	defer srv.Close()
	old := cur
	_, errb, code := s.tw(old, nil, "add", "K", "--provider", "gitlab", "--api-url", srv.URL)
	must(t, code == 0, "add: %s", errb)
	_, _, code = s.tw("", []string{"CODEX_CI=1"}, "rotate", "K", "--auto", "--yes")
	must(t, code != 0 && now() == old, "an agent rotated it")
	_, _, code = s.tw("", nil, "rotate", "K", "--auto")
	must(t, code != 0 && now() == old, "rotated without confirmation")
	set(true)
	_, errb, code = s.tw("", nil, "rotate", "K", "--auto", "--yes")
	must(t, code != 0 && strings.Contains(errb, "self_rotate") && s.holds("K", old), "refusal: %s", errb)
	set(false)
	out, errb, code := s.tw("", nil, "rotate", "K", "--auto", "--yes")
	must(t, code == 0 && s.holds("K", "glpat-new-0123456789"), "rotate: %s %s", out, errb)
	s.assertNoLeak("glpat-new-0123456789")
}

func TestImportFiles(t *testing.T) {
	s := newSandbox(t)
	w := func(p, c string) string {
		p = filepath.Join(s.home, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(c), 0o600)
		return p
	}
	stripe := randomToken("sk_test_", 30)
	envFile := w("app/.env", "# c\nPORT=3000\nSTRIPE_KEY='"+stripe+"' # live\nexport DB_PASSWORD=\"a b/c=d1234\"\nAPI_KEY=$OTHER\nFOO_TOKEN=your-token-here\nNEXT_PUBLIC_KEY=abcdefghijk\nSHORT_TOKEN=abc\nAPI_KEY_2=old-value-1234\nAPI_KEY_2=new-value-1234\n")
	npmrc := w(".npmrc", "//registry.npmjs.org/:_authToken=npm_0123456789abcdef\n//npm.corp.io/x/:_authToken=${CORP}\n")
	aws := w(".aws/credentials", "[default]\naws_access_key_id = AKIAABCDEFGHIJKLMNOP\naws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCY0123456789\n[tmp]\naws_access_key_id = ASIAABCDEFGHIJKLMNOP\naws_secret_access_key=aaaaaaaaaaaaaaaaaaaa\naws_session_token = zzzzzzzzzzzz\n")
	_, _, code := s.tw("", []string{"CLAUDECODE=1"}, "import", envFile, "--dry-run")
	must(t, code != 0, "an agent imported")
	out, errb, code := s.tw("", nil, "import", envFile, npmrc, aws, "--dry-run", "--json")
	must(t, code == 0, "dry run: %s", errb)
	var d struct {
		Items []struct{ Name, Action, Provider, Reason string }
	}
	json.Unmarshal([]byte(out), &d)
	got := map[string]string{}
	for _, i := range d.Items {
		if i.Reason == "replaced by line 10" {
			continue
		}
		got[i.Name] = strings.TrimSpace(i.Action + " " + i.Provider)
	}
	want := map[string]string{"STRIPE_KEY": "import stripe", "DB_PASSWORD": "import", "API_KEY": "skip", "FOO_TOKEN": "skip", "SHORT_TOKEN": "skip", "API_KEY_2": "import", "NPM_TOKEN": "import npm", "NPM_TOKEN_NPM_CORP_IO": "skip",
		"AWS_ACCESS_KEY_ID": "import aws", "AWS_SECRET_ACCESS_KEY": "import aws", "AWS_ACCESS_KEY_ID_TMP": "skip", "AWS_SECRET_ACCESS_KEY_TMP": "skip"}
	must(t, fmt.Sprint(got) == fmt.Sprint(want), "got  %v\nwant %v", got, want)
	_, _, code = s.tw("", nil, "import", envFile)
	must(t, code != 0, "imported without confirmation")
	_, errb, code = s.tw("", nil, "import", envFile, "--only", "STRIPE_KEY", "--yes")
	must(t, code == 0, "import: %s", errb)
	out, _, _ = s.tw("", []string{"WANT=" + sha(stripe)}, "run", "-t", "STRIPE_KEY", "--", "sh", "-c", strings.ReplaceAll(matchScript, "$K", "$STRIPE_KEY"))
	must(t, strings.Contains(out, "MATCH"), "wrong value")
	lj, _, _ := s.tw("", nil, "list", "--json")
	must(t, !strings.Contains(lj, "DB_PASSWORD"), "--only ignored")
	for _, o := range s.outputs {
		must(t, !strings.Contains(o, stripe), "value printed")
	}
}
