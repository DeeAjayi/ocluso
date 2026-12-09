package e2e

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// secretAPI is as much of a Kubernetes API as the real kubectl needs for Secrets.
type secretAPI struct {
	sync.Mutex
	secrets map[string]map[string]any // "namespace/name"
	n       int
	race    func(m map[string]any) // somebody is quicker than the next patch
	log     []string
}

func (c *secretAPI) write(m map[string]any, manager string, keys ...string) {
	c.n++
	meta := m["metadata"].(map[string]any)
	meta["resourceVersion"] = fmt.Sprint(c.n)
	old, _ := meta["managedFields"].([]any)
	var left []any
	for _, e := range old { // whoever wrote a value last owns it
		d := e.(map[string]any)["fieldsV1"].(map[string]any)["f:data"].(map[string]any)
		for _, k := range keys {
			delete(d, "f:"+k)
		}
		if len(d) > 0 {
			left = append(left, e)
		}
	}
	mine := map[string]any{}
	for _, k := range keys {
		mine["f:"+k] = map[string]any{}
	}
	meta["managedFields"] = append(left, map[string]any{"manager": manager, "operation": "Update", "fieldsType": "FieldsV1", "fieldsV1": map[string]any{"f:data": mine}})
}

func (c *secretAPI) set(id, key, value, manager string) {
	c.Lock()
	defer c.Unlock()
	m := c.secrets[id]
	if m == nil {
		_, name, _ := strings.Cut(id, "/")
		m = map[string]any{"apiVersion": "v1", "kind": "Secret", "type": "Opaque", "metadata": map[string]any{"name": name, "uid": "u-" + name}, "data": map[string]any{}}
		c.secrets[id] = m
	}
	m["data"].(map[string]any)[key] = base64.StdEncoding.EncodeToString([]byte(value))
	c.write(m, manager, key)
}

func (c *secretAPI) get(id, key string) string {
	c.Lock()
	defer c.Unlock()
	if c.secrets[id] == nil {
		return ""
	}
	s, _ := c.secrets[id]["data"].(map[string]any)[key].(string)
	b, _ := base64.StdEncoding.DecodeString(s)
	return string(b)
}

func (c *secretAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.Lock()
	defer c.Unlock()
	answer := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	fail := func(code int, reason string) {
		answer(code, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "reason": reason, "message": reason, "code": code})
	}
	body, _ := io.ReadAll(r.Body)
	c.log = append(c.log, r.Method+" "+r.URL.String())
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/api":
		answer(200, map[string]any{"kind": "APIVersions", "versions": []string{"v1"}})
		return
	case r.URL.Path == "/apis":
		answer(200, map[string]any{"kind": "APIGroupList", "apiVersion": "v1", "groups": []any{}})
		return
	case r.URL.Path == "/api/v1":
		answer(200, map[string]any{"kind": "APIResourceList", "groupVersion": "v1", "resources": []any{map[string]any{"name": "secrets", "singularName": "secret", "namespaced": true, "kind": "Secret", "verbs": []string{"create", "get", "patch"}}}})
		return
	case len(p) < 5 || p[4] != "secrets":
		fail(404, "NotFound")
		return
	}
	manager := r.URL.Query().Get("fieldManager")
	if r.Method == "POST" {
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		meta := m["metadata"].(map[string]any)
		meta["uid"] = "u-new"
		var keys []string
		for k := range m["data"].(map[string]any) {
			keys = append(keys, k)
		}
		c.write(m, manager, keys...)
		c.secrets[p[3]+"/"+meta["name"].(string)] = m
		answer(201, m)
		return
	}
	m := c.secrets[p[3]+"/"+p[5]]
	if m == nil {
		fail(404, "NotFound")
		return
	}
	if r.Method == "PATCH" {
		if c.race != nil {
			c.race(m)
			c.race = nil
		}
		var ops []struct {
			Op, Path string
			Value    any
		}
		_ = json.Unmarshal(body, &ops)
		meta, data := m["metadata"].(map[string]any), m["data"].(map[string]any)
		for _, o := range ops {
			switch {
			case o.Op == "test" && meta[strings.TrimPrefix(o.Path, "/metadata/")] != o.Value:
				fail(422, "Invalid")
				return
			case o.Op == "add" && strings.HasPrefix(o.Path, "/data/"):
				key := strings.TrimPrefix(o.Path, "/data/")
				data[key] = o.Value
				c.write(m, manager, key)
			}
		}
	}
	answer(200, m)
}

func TestSendToKubernetes(t *testing.T) {
	bin, err := exec.LookPath("kubectl")
	if err != nil {
		t.Skip("no kubectl")
	}
	s := newSandbox(t)
	if real, err := filepath.EvalSymlinks(bin); err == nil {
		bin = real
	}
	// The real kubectl, with its arguments written down.
	args := filepath.Join(s.root, "args")
	os.WriteFile(filepath.Join(s.fakebin, "kubectl"), []byte("#!/bin/sh\necho \"$*\" >> '"+args+"'\nexec '"+bin+"' \"$@\"\n"), 0o755)
	c, other := &secretAPI{secrets: map[string]map[string]any{}}, &secretAPI{secrets: map[string]map[string]any{}}
	srv, srv2 := httptest.NewServer(c), httptest.NewServer(other)
	defer srv.Close()
	defer srv2.Close()
	const ctx = "arn:aws:eks:eu-west-1:1:cluster/shop"
	conf := func(server, more string) {
		s.put(".kube/config", `{"apiVersion":"v1","kind":"Config","current-context":"`+ctx+`","clusters":[{"name":"c","cluster":{"server":"`+server+`"`+more+`}}],"contexts":[{"name":"`+ctx+`","context":{"cluster":"c","user":"u"}}],"users":[{"name":"u","user":{"token":"x"}}]}`)
	}
	conf(srv.URL, "")
	env := []string{"KUBECONFIG=" + filepath.Join(s.home, ".kube", "config")}
	key := randomToken("zz_", 36)
	s.tw(key, nil, "add", "DB_PASSWORD")
	const to = "k8s:" + ctx + "/shop/db"
	send := func(a ...string) (string, int) {
		out, errb, code := s.tw("", env, append([]string{"send", "DB_PASSWORD"}, a...)...)
		return out + errb, code
	}

	_, errb, code := s.tw("", append(env, "CLAUDECODE=1"), "send", "DB_PASSWORD", to, "--yes")
	must(t, code != 0 && strings.Contains(errb, "not available to AI agents"), "agent: %s", errb)
	out, code := send(to, "--dry-run")
	must(t, code == 0 && strings.Contains(out, srv.URL) && strings.Contains(out, "will be created") && len(c.secrets) == 0, "preview: %s", out)
	out, code = send("k8s:shop/db", "--yes")
	must(t, code != 0 && strings.Contains(out, "name the context"), "the current context, unseen: %s", out)
	for _, bad := range []string{"k8s:db", "k8s:-x/shop/db", "k8s:" + ctx + "/Shop/db", "k8s:" + ctx + "/shop/--all", "k8s:nope/shop/db"} {
		out, code = send(bad, "--yes")
		must(t, code != 0, "%s: %s", bad, out)
	}

	// New, then next to a value that stays.
	out, code = send(to, "--yes")
	must(t, code == 0 && c.get("shop/db", "DB_PASSWORD") == key && strings.Contains(out, "rollout restart"), "create: %s %v", out, c.log)
	c.set("shop/app", "HOST", "db.example", "kubectl-create")
	out, code = send("k8s:"+ctx+"/shop/app", "--as", "password", "--yes")
	must(t, code == 0 && c.get("shop/app", "password") == key && c.get("shop/app", "HOST") == "db.example", "patch: %s %v", out, c.log)
	b, _ := json.Marshal(c.secrets)
	must(t, !strings.Contains(string(b), "last-applied"), "a second copy in an annotation")

	// Somebody else's value needs more than --yes.
	c.set("shop/theirs", "DB_PASSWORD", "theirs", "kubectl-edit")
	out, code = send("k8s:"+ctx+"/shop/theirs", "--yes")
	must(t, code != 0 && strings.Contains(out, "--force") && c.get("shop/theirs", "DB_PASSWORD") == "theirs", "overwrite: %s", out)

	// Replacing the key replaces the copies. Another value next to it may have changed.
	c.set("shop/app", "HOST", "db2.example", "kubectl-edit")
	key2 := randomToken("zz_", 36)
	out, errb, code = s.tw(key2, env, "rotate", "DB_PASSWORD", "--stdin")
	must(t, code == 0 && c.get("shop/db", "DB_PASSWORD") == key2 && c.get("shop/app", "password") == key2 && c.get("shop/app", "HOST") == "db2.example", "rotate: %s%s", out, errb)

	// Not one that somebody changed, not in a race, and not in another cluster.
	c.set("shop/app", "password", "theirs", "kubectl-edit")
	c.race = func(m map[string]any) { c.write(m, "kubectl-edit", "OTHER") }
	key3 := randomToken("zz_", 36)
	out, errb, code = s.tw(key3, env, "rotate", "DB_PASSWORD", "--stdin")
	must(t, code == 0 && c.get("shop/app", "password") == "theirs" && strings.Contains(errb, "somebody else changed it") && c.get("shop/db", "DB_PASSWORD") == key2, "left alone: %s%s", out, errb)
	conf(srv2.URL, "")
	other.set("shop/db", "DB_PASSWORD", "other", "kubectl-edit")
	out, code = send()
	must(t, code != 0 && strings.Contains(out, "stands for another cluster now") && other.get("shop/db", "DB_PASSWORD") == "other" && len(other.log) == 0, "another cluster: %s %v", out, other.log)
	conf(srv.URL, "")
	send()
	must(t, c.get("shop/db", "DB_PASSWORD") == key3, "catch up")

	// What something else manages, or a server nobody checks.
	for mark, who := range map[string]string{"argocd.argoproj.io/instance": "Argo CD", "app.kubernetes.io/managed-by": "Helm"} {
		c.set("shop/gitops", "X", "x", "x")
		c.secrets["shop/gitops"]["metadata"].(map[string]any)["labels"] = map[string]any{mark: "Helm"}
		out, code = send("k8s:"+ctx+"/shop/gitops", "--yes", "--force")
		must(t, code != 0 && strings.Contains(out, who) && c.get("shop/gitops", "DB_PASSWORD") == "", "%s: %s", who, out)
	}
	for server, more := range map[string]string{"http://cluster.example": "", "https://cluster.example": `,"insecure-skip-tls-verify":true`} {
		conf(server, more)
		out, code = send(to, "--yes")
		must(t, code != 0 && strings.Contains(out, "doesn't check which server answers"), "%s: %s", server, out)
	}
	conf(srv.URL, "")
	out, code = send("--forget", to, "--as", "DB_PASSWORD")
	must(t, code == 0, "forget: %s", out)

	// Nothing on disk and nothing in kubectl's arguments.
	for _, v := range []string{key, key2, key3} {
		enc := base64.StdEncoding.EncodeToString([]byte(v))
		must(t, !strings.Contains(text(args), v) && !strings.Contains(text(args), enc), "an argument of kubectl")
		s.assertNoLeak(v)
	}
}
