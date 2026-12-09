package broker

import (
	"encoding/base64"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

func quietLog() *log.Logger { return log.New(io.Discard, "", 0) }

// gitGateway is a loopback reverse proxy for git-over-HTTPS. git is pointed at
// it with `url.<base>.insteadOf https://<host>/`; the gateway attaches HTTP
// Basic auth with the real token and forwards to the one allowlisted host over
// verified TLS. The token never reaches the git process.
//
// Like the HTTP gateway it listens on loopback, so another process on this
// machine can use it while it is open; the host allowlist still bounds where
// the token can go, and the gateway closes when the caller disconnects.
type gitGateway struct {
	srv  *http.Server
	addr string
	reqs atomic.Int64
	errs atomic.Int64
}

// startGitGateway opens the listener. base is the upstream (https://host in
// production) and tr its transport (standin.Transport in production, an
// httptest client in tests), so the host pinning and TLS policy live in one
// place and the gateway stays testable.
func startGitGateway(gitUser, token string, base *url.URL, tr *http.Transport) (*gitGateway, error) {
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, errors.New("token can't be sent as an HTTP header")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	g := &gitGateway{addr: l.Addr().String()}
	cred := "Basic " + base64.StdEncoding.EncodeToString([]byte(gitUser+":"+token))
	proxy := &httputil.ReverseProxy{
		Transport: tr,
		ErrorLog:  quietLog(),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = base.Scheme, base.Host, base.Host
			r.Out.URL.Path = strings.TrimRight(base.Path, "/") + r.In.URL.Path
			r.Out.Header.Set("Authorization", cred)
			r.Out.Header.Set("Accept-Encoding", "identity")
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode >= 400 {
				g.errs.Add(1)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			g.errs.Add(1)
			http.Error(w, "ocluso: could not reach "+base.Host, http.StatusBadGateway)
		},
	}
	g.srv = &http.Server{Handler: g.guard(proxy), ReadHeaderTimeout: 30 * time.Second, MaxHeaderBytes: 1 << 20, ErrorLog: quietLog()}
	g.srv.Protocols = new(http.Protocols)
	g.srv.Protocols.SetHTTP1(true)
	go g.srv.Serve(l)
	return g, nil
}

// guard lets only a local git client through: not a browser, not a proxy-style
// request, and only to this gateway's own address.
func (g *gitGateway) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != g.addr || len(r.Header["Origin"]) > 0 || len(r.Header["Sec-Fetch-Site"]) > 0 ||
			r.Method == http.MethodConnect || r.Method == http.MethodTrace || r.URL.Host != "" || r.URL.Scheme != "" {
			w.Header().Set("Connection", "close")
			http.Error(w, "ocluso: this address is only for the git command it was made for", http.StatusForbidden)
			return
		}
		g.reqs.Add(1)
		next.ServeHTTP(w, r)
	})
}

func (g *gitGateway) baseURL() string                { return "http://" + g.addr + "/" }
func (g *gitGateway) close()                         { g.srv.Close() }
func (g *gitGateway) stats() (reqs, errs, red int64) { return g.reqs.Load(), g.errs.Load(), 0 }
