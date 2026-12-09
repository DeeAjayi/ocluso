package approve

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const token = "tok-0123456789"

func serve(t *testing.T, h http.HandlerFunc) *Server {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	s, err := Open(srv.URL+"/base/", token, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func wait(s *Server, q Request, d time.Duration) (Answer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	return s.Wait(ctx, q, time.Millisecond, func() {})
}

func TestApprovedAfterWaiting(t *testing.T) {
	q := Request{ID: NewID(), Device: "d", User: "u", Key: "DB_PROD", Agent: "claude-code", Program: "psql", At: "2026-12-09T10:00:00Z"}
	polls := 0
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("header: %v", r.Header)
		}
		state := "waiting"
		switch r.Method + r.URL.Path {
		case "POST/base/v1/requests":
			var got map[string]string
			b, _ := io.ReadAll(r.Body)
			if json.Unmarshal(b, &got) != nil || len(got) != 7 || got["key"] != "DB_PROD" || len(got["id"]) != 32 {
				t.Errorf("body: %s", b)
			}
		case "GET/base/v1/requests/" + q.ID:
			if polls++; polls < 4 { // a short break is no answer
				w.WriteHeader(503)
				return
			}
			state = "approved"
		default:
			t.Errorf("%s %s", r.Method, r.URL)
		}
		fmt.Fprintf(w, `{"id":%q,"state":%q,"by":"Ada","until":%q,"more":1}`, q.ID, state, map[bool]string{true: time.Now().Add(time.Minute).Format(time.RFC3339)}[state == "approved"])
	})
	if a, err := wait(s, q, 10*time.Second); err != nil || a.State != "approved" || a.By != "Ada" {
		t.Fatalf("%+v %v", a, err)
	}
}

func TestOnlyAClearYesCounts(t *testing.T) {
	later, before := time.Now().Add(time.Hour).Format(time.RFC3339), time.Now().Add(-time.Second).Format(time.RFC3339)
	for body, want := range map[string]string{
		`{"id":"0123","state":"approved","until":"` + later + `"}`: "another request",
		`{"state":"approved","until":"` + later + `"}`:             "another request",
		`{"id":"ID","state":"approved","until":"` + before + `"}`:  "clock",
		`{"id":"ID","state":"approved"}`:                           "until when",
		`{"id":"ID","state":"approved","until":"soon"}`:            "until when",
		`{"id":"ID","state":"yes","until":"` + later + `"}`:        "unknown",
		`{"id":"ID","state":["approved"],"until":"` + later + `"}`: "expects",
		`{"id":"ID","state":"approved","until":"` + later + `"} x`: "expects",
		`<html>sign in</html>`:                                     "expects",
		``:                                                         "expects",
		`{"id":"ID","state":"approved","until":"` + later + `","by":"` + strings.Repeat("a", maxAnswer) + `"}`: "too long",
	} {
		id := NewID()
		s := serve(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, strings.ReplaceAll(body, "ID", id)) })
		if a, err := wait(s, Request{ID: id}, 5*time.Second); err == nil || a.State == "approved" || !strings.Contains(err.Error(), want) {
			t.Errorf("%.80s: %+v %v", body, a, err)
		}
	}
	for code, want := range map[int]string{201: "201", 302: "redirect", 307: "redirect", 401: "approve_token", 404: "404", 409: "409", 429: "429", 500: "500"} {
		id, calls := NewID(), 0
		s := serve(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Location", "/base/v1/elsewhere")
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"id":%q,"state":"approved","until":%q}`, id, later)
		})
		_, err := wait(s, Request{ID: id}, 5*time.Second)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), token) || calls != 1 {
			t.Errorf("%d: %v, %d calls", code, err, calls)
		}
	}
}

func TestServerGoesAway(t *testing.T) {
	id, calls := NewID(), 0
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if calls++; calls > 1 {
			w.WriteHeader(502)
		}
		fmt.Fprintf(w, `{"id":%q,"state":"waiting"}`, id)
	})
	if _, err := wait(s, Request{ID: id}, 5*time.Second); err == nil || calls != 1+maxLost {
		t.Errorf("%v after %d calls", err, calls)
	}
	// Another certificate than the company's.
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	defer srv.Close()
	s, err := Open(srv.URL, token, nil)
	if err != nil {
		t.Skip(err)
	}
	if _, err := wait(s, Request{ID: id}, 5*time.Second); err == nil || !strings.Contains(err.Error(), "can't be reached") {
		t.Errorf("unknown certificate: %v", err)
	}
	if _, err := Open("http://approve.example.com", token, nil); err == nil {
		t.Error("http was accepted")
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"/bin/sh": "sh", "sh": "sh", "ghp_0123456789abcdef": "another program", "": "another program", "/bin/no such": "another program"} {
		if got := Program(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if Agent("claude-code") != "claude-code" || Agent("ghp_0123456789abcdef") != "another agent" {
		t.Error("agent")
	}
}
