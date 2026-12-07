package sources

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	vaultID = "cfqtakqiutfhiewomztljx4woy"
	itemID  = "t2vz6kmdjbyzeacq6peknhl4k3"
	link    = "https://start.1password.com/open/i?a=ABCDEFGHIJKLMNOPQRSTUVWXYZ&v=" + vaultID + "&i=" + itemID + "&h=acme.1password.com"
)

func opField(id, typ, label, section, value string) string {
	sec := ""
	ref := "op://Engineering/ITEM/" + label
	if section != "" {
		sec = `"section":{"id":"sec1","label":"` + section + `"},`
		ref = "op://Engineering/ITEM/" + section + "/" + label
	}
	return fmt.Sprintf(`{"id":%q,%s"type":%q,"label":%q,"value":%q,"reference":%q}`, id, sec, typ, label, value, ref)
}

func opJSON(id, title, category string, fields ...string) string {
	return fmt.Sprintf(`{"id":%q,"title":%q,"category":%q,"vault":{"id":%q,"name":"Engineering"},"fields":[%s]}`, id, title, category, vaultID,
		strings.ReplaceAll(strings.Join(fields, ","), "/ITEM/", "/"+title+"/"))
}

// fakeOP answers `op item list` and `op item get` from files.
func fakeOP(t *testing.T, items ...string) (Options, func() string) {
	t.Helper()
	data := t.TempDir()
	var short []string
	for _, x := range items { // a list has no fields
		short = append(short, x[:strings.Index(x, `,"fields"`)]+"}")
	}
	os.WriteFile(filepath.Join(data, "list"), []byte("["+strings.Join(short, ",")+"]"), 0o600)
	os.WriteFile(filepath.Join(data, "get"), []byte(strings.Join(items, "\n")), 0o600)
	return tool(t, "op", `echo x >> '`+data+`/runs'
[ "$2" = list ] && exec /bin/cat '`+data+`/list'
[ "$3" = - ] && /bin/cat > '`+data+`/stdin'
exec /bin/cat '`+data+`/get'`)
}

func TestPrivateLink(t *testing.T) {
	o, argv := fakeOP(t, opJSON(itemID, "Stripe", "API_CREDENTIAL", opField("username", "STRING", "username", "", "me"), opField("credential", "CONCEALED", "credential", "", secret), opField("x", "CONCEALED", "empty", "", "")))
	it, err := Locate(link, o)
	if err != nil {
		t.Fatal(err)
	}
	if want := "item|get|" + itemID + "|--vault|" + vaultID + "|--account|acme.1password.com|--format|json"; argv() != want {
		t.Fatal(argv())
	}
	f, sure := it.Pick("STRIPE_KEY")
	if want := "op://" + vaultID + "/" + itemID + "/credential?account=acme.1password.com"; !sure || f.Ref != want || len(it.Fields) != 2 {
		t.Fatalf("%+v %v", it, sure)
	}
	if strings.Contains(fmt.Sprintf("%#v", it), secret) {
		t.Fatal("the value was kept")
	}
	if _, err := Locate("op://Engineering/Stripe", o); err != nil || argv() != "item|get|Stripe|--vault|Engineering|--format|json" {
		t.Fatal(err, argv())
	}
}

func TestLinksThatAreNotUsed(t *testing.T) {
	o, argv := fakeOP(t, opJSON(itemID, "x", "LOGIN", opField("a", "CONCEALED", "a", "", secret)))
	for l, says := range map[string]string{
		"https://share.1password.com/s#abcdefgh":                                    "share link",
		"https://share.1password.eu/s#abcdefgh":                                     "share link",
		"https://start.1password.com/open/i?a=ABCDEFGHIJKLMNOPQRSTUVWXYZ":           "in quotes",
		strings.Replace(link, "https", "http", 1):                                   "not a 1Password link",
		strings.Replace(link, "start.1password.com", "start.1password.com.evil", 1): "not a 1Password link",
		strings.Replace(link, "start.1password.com", "evil1password.com", 1):        "not a 1Password link",
		strings.Replace(link, "start.", "me:pw@start.", 1):                          "not a 1Password link",
		strings.Replace(link, ".com/", ".com:444/", 1):                              "not a 1Password link",
		strings.Replace(link, "/open/i", "/signin", 1):                              "not the link of an item",
		strings.Replace(link, "h=acme.1password.com", "h=evil.com", 1):              "does not point to",
		strings.Replace(link, "h=acme.1password.com", "h=--debug", 1):               "does not point to",
		strings.Replace(link, itemID, "--reveal", 1):                                "in quotes",
		"onepassword://view-item/?i=x":                                              "not a 1Password link",
		"op://-x/y":                                                                 "example",
		"https://github.com/x":                                                      "not a 1Password link",
		"https://start.1password.com/open/i?" + strings.Repeat("a", 2000):           "not a 1Password link",
	} {
		if !IsItem(l) {
			t.Errorf("%s is not seen as an item", l)
		}
		if _, err := Locate(l, o); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v", l, err)
		}
	}
	if argv() != "" {
		t.Fatal("op was started:", argv())
	}
	if _, err := Locate(strings.Replace(link, itemID, strings.Repeat("z", 26), 1), o); err == nil {
		t.Fatal("took another item than the link's")
	}
}

func TestPickAndChoose(t *testing.T) {
	it := Item{Title: "Stripe", Fields: []Field{{Label: "test key", Concealed: true, Ref: "1"}, {Label: "live key", Section: "Prod", Concealed: true, Ref: "2"}, {Label: "Account ID", Ref: "3"}}}
	for n, want := range map[string]string{"TEST_KEY": "1", "ACCOUNT-ID": "3", "STRIPE_KEY": ""} {
		f, sure := it.Pick(n)
		if sure != (want != "") || sure && f.Ref != want {
			t.Errorf("%s: %+v %v", n, f, sure)
		}
	}
	for n, want := range map[string]string{"Prod/live key": "2", "live_key": "2", "test key": "1"} {
		if f, err := it.Choose(n); err != nil || f.Ref != want {
			t.Errorf("%s: %v", n, err)
		}
	}
	if _, err := it.Choose("nope"); err == nil || !strings.Contains(err.Error(), "test key, Prod/live key") {
		t.Fatal(err)
	}
}

func id(n int) string { return fmt.Sprintf("%026d", n) }

func TestFindInVault(t *testing.T) {
	items := []string{
		opJSON(id(1), "STRIPE_SECRET_KEY", "API_CREDENTIAL", opField("credential", "CONCEALED", "credential", "", secret)),
		opJSON(id(2), "App", "LOGIN", opField("f1", "CONCEALED", "Sentry DSN", "", secret), opField("f2", "STRING", "account id", "s p", "123")),
		opJSON(id(3), "GitHub", "LOGIN", opField("password", "CONCEALED", "password", "", secret), opField("f3", "CONCEALED", "token", "", secret)),
		opJSON(id(4), "Twice", "LOGIN", opField("f4", "CONCEALED", "DUP_KEY", "", secret)),
		opJSON(id(5), "Twice", "LOGIN", opField("f5", "CONCEALED", "dup key", "", secret), opField("f6", "CONCEALED", "only-here", "", secret)),
		opJSON(id(6), "Two Fields", "LOGIN", opField("f7", "CONCEALED", "one", "", secret), opField("f8", "CONCEALED", "two", "", secret)),
		opJSON(id(7), "R&D key", "LOGIN", opField("f9", "CONCEALED", "x", "", secret)),
		opJSON(id(8), "VISA_CARD", "CREDIT_CARD", opField("f10", "CONCEALED", "number", "", secret)),
	}
	get := append([]string{}, items[:7]...) // the card is not asked for
	for i := 100; i < 500; i++ {
		x := opJSON(id(i), fmt.Sprint("Other ", i), "LOGIN", opField("password", "CONCEALED", "password", "", secret+strings.Repeat("x", 5000)))
		items, get = append(items, x), append(get, x)
	}
	o, _ := fakeOP(t, items...)
	bin := strings.Split(os.Getenv("PATH"), ":")[0]
	b, _ := os.ReadFile(filepath.Join(bin, "op"))
	data := strings.Split(strings.Split(string(b), "echo x >> '")[1], "/runs'")[0]
	os.WriteFile(filepath.Join(data, "get"), []byte(strings.Join(get, "\n")), 0o600)

	m, err := Find("Engineering", []string{"STRIPE_SECRET_KEY", "SENTRY_DSN", "ACCOUNT_ID", "GITHUB_TOKEN", "DUP_KEY", "ONLY_HERE", "TWO_FIELDS", "R&D_KEY", "VISA_CARD", "PASSWORD", "NOPE", "NOPE"}, o)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, x := range m.Found {
		got[x.Name] = x.Ref
		if _, err := Parse(x.Ref); err != nil {
			t.Error(x.Ref, err)
		}
	}
	if want := map[string]string{"STRIPE_SECRET_KEY": "op://Engineering/STRIPE_SECRET_KEY/credential", "SENTRY_DSN": "op://Engineering/App/Sentry DSN", "ACCOUNT_ID": "op://Engineering/App/s p/account id",
		"GITHUB_TOKEN": "op://Engineering/GitHub/token", "ONLY_HERE": "op://" + vaultID + "/" + id(5) + "/f6", "R&D_KEY": "op://" + vaultID + "/" + id(7) + "/f9"}; !reflect.DeepEqual(got, want) {
		t.Errorf("found %v", got)
	}
	if len(m.Ambiguous) != 2 || len(m.Ambiguous["DUP_KEY"]) != 2 || len(m.Ambiguous["TWO_FIELDS"]) != 2 {
		t.Errorf("ambiguous %v", m.Ambiguous)
	}
	if !reflect.DeepEqual(m.Missing, []string{"NOPE", "PASSWORD", "VISA_CARD"}) {
		t.Errorf("missing %v", m.Missing)
	}
	if strings.Contains(fmt.Sprintf("%#v", m), secret) {
		t.Error("a value was kept")
	}
	runs, _ := os.ReadFile(filepath.Join(data, "runs"))
	in, _ := os.ReadFile(filepath.Join(data, "stdin"))
	if len(runs) != 4 || strings.Contains(string(in), id(8)) || !strings.Contains(string(in), id(499)) {
		t.Errorf("started %d times", len(runs)/2)
	}
}

func TestFindWithOneUnreadableItem(t *testing.T) {
	a, b := opJSON(id(1), "Good", "LOGIN", opField("f1", "CONCEALED", "MY_KEY", "", secret)), opJSON(id(2), "Locked away", "LOGIN", opField("f2", "CONCEALED", "x", "", secret))
	short := func(x string) string { return x[:strings.Index(x, `,"fields"`)] + "}" }
	o, _ := tool(t, "op", `if [ "$2" = list ]; then echo '[`+short(a)+","+short(b)+`]'; exit; fi
echo '`+a+`'; echo "[ERROR] (403) Forbidden: You don't have permission" >&2; exit 1`)
	m, err := Find("V", []string{"MY_KEY"}, o)
	if err != nil || len(m.Found) != 1 || !reflect.DeepEqual(m.Unread, []string{"Locked away"}) {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestFindFailures(t *testing.T) {
	o, _ := tool(t, "op", "exit 0")
	if m, err := Find("Empty", []string{"A"}, o); err != nil || len(m.Missing) != 1 {
		t.Fatal(m, err)
	}
	for _, v := range []string{"", "-x", "a\x1b[31m", "x?account=evil.com"} {
		if _, err := Find(v, nil, o); err == nil {
			t.Errorf("vault %q accepted", v)
		}
	}
	for script, says := range map[string]string{
		`echo '[ERROR] "X" isn'"'"'t a vault in this account.' >&2; exit 1`: "no such vault",
		"echo '[ERROR] odd " + secret + "' >&2; exit 1":                     "op vault list",
		`printf '[{"id":"a"},{"id":'`:                                       "expected form",
		"echo hello":                                                        "expected form",
		"echo '[ERROR] You are not currently signed in' >&2; exit 1":        "Unlock the 1Password app",
	} {
		o, _ := tool(t, "op", script)
		if _, err := Find("X", []string{"A"}, o); err == nil || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v", script, err)
		}
	}
}

func TestReady(t *testing.T) {
	t.Setenv("OP_SERVICE_ACCOUNT_TOKEN", "")
	for _, c := range []struct {
		name, bin, script string
		background        bool
		want              string
		asks              bool
		fix               string
	}{
		{"none", "other", "", false, NotInstalled, false, "1password"},
		{"background", "op", "exit 0", true, Unknown, false, "op signin"},
		{"signed in", "op", "exit 0", false, Usable, false, ""},
		{"app connected", "op", `[ "$1" = whoami ] && exit 1; echo '[{"url":"acme.1password.com"}]'`, false, Usable, true, ""},
		{"app not connected", "op", `[ "$1" = whoami ] && exit 1; echo '[]'`, false, SignedOut, false, "Integrate with 1Password CLI"},
	} {
		o, argv := tool(t, c.bin, c.script)
		got := Ready("op", c.background, o)
		if got.Status != c.want || got.Asks != c.asks || !strings.Contains(got.Fix, c.fix) || (got.Fix == "") != (c.want == Usable) {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.background && argv() != "" {
			t.Error("the background check started op")
		}
	}
	o, argv := tool(t, "vault", "exit 1")
	if got := Ready("vault", false, o); got.Status != Unknown || argv() != "" {
		t.Errorf("%+v", got)
	}
	if o, _ := tool(t, "op", "/bin/sleep 30"); true {
		o.Timeout = 500 * time.Millisecond
		start := time.Now()
		if got := Ready("op", false, o); got.Status != Unknown || time.Since(start) > 10*time.Second {
			t.Errorf("%+v", got)
		}
	}
}
