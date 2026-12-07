package standin

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// How much of a request is held in memory to look at it as a whole. The
// largest JSON request Anthropic takes is 32 MB; uploads can be far larger.
var (
	maxJSON  = 64 << 20
	maxOther = 16 << 20
)

// check looks for keys in a request before any of it is sent. It replaces
// them, or answers with a refusal and returns false. The header that signs
// the request in is not looked at.
func (s *Server) check(w http.ResponseWriter, r *http.Request) bool {
	c := s.o.Check()
	if c == nil {
		refuse(w, http.StatusBadGateway, "stored keys could not be read, so requests can't be checked for them. Run the command again")
		return false
	}
	found := func(names []string) bool { // whether the request may go on
		if len(names) == 0 {
			return true
		}
		s.count(func(x *Stats) {
			if x.Names == nil {
				x.Names = map[string]int64{}
			}
			for _, n := range names {
				x.Found++
				x.Names[n]++
			}
		})
		if s.o.Block {
			refuse(w, http.StatusBadRequest, "not sent, because it contains "+list(names)+". Take that out and try again")
		}
		return !s.o.Block
	}
	// An address can't be changed without changing what it means.
	where := r.URL.EscapedPath() + "?" + r.URL.RawQuery
	_, names := c.Text([]byte(where), false)
	if u, err := url.QueryUnescape(where); err == nil && len(names) == 0 {
		_, names = c.Text([]byte(u), false)
	}
	if len(names) > 0 {
		found(names)
		if !s.o.Block {
			refuse(w, http.StatusBadRequest, "not sent, because its address contains "+list(names))
		}
		return false
	}
	for k, vs := range r.Header {
		if k == "Authorization" || k == "X-Api-Key" || k == "X-Goog-Api-Key" {
			continue
		}
		for i, v := range vs {
			out, names := c.Text([]byte(v), false)
			if !found(names) {
				return false
			}
			vs[i] = string(out)
		}
	}
	if r.Header.Get("Upgrade") != "" {
		if s.o.Block {
			refuse(w, http.StatusBadRequest, "WebSockets can't be checked for keys, so they are not allowed here")
			return false
		}
		s.count(func(x *Stats) { x.Unchecked++ })
		return true
	}
	return s.checkBody(w, r, found)
}

func (s *Server) checkBody(w http.ResponseWriter, r *http.Request, found func([]string) bool) bool {
	if r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return true
	}
	c := s.o.Check()
	src := io.Reader(r.Body)
	switch enc := strings.ToLower(strings.TrimSpace(strings.Join(r.Header["Content-Encoding"], ","))); enc {
	case "", "identity":
	case "gzip":
		z, err := gzip.NewReader(src)
		if err != nil {
			refuse(w, http.StatusBadRequest, "the request is not valid gzip")
			return false
		}
		src = z
		r.Header.Del("Content-Encoding")
		r.Header.Del("Content-Length") // it counted the packed bytes
		r.ContentLength = -1
	default:
		refuse(w, http.StatusUnsupportedMediaType, "the request is compressed in a way ocluso can't check for keys. Send it uncompressed")
		return false
	}
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	isJSON := typ == "" || typ == "application/json" || strings.HasSuffix(typ, "+json") || strings.HasPrefix(typ, "text/")
	limit := maxOther
	if isJSON {
		limit = maxJSON
	}
	body, err := io.ReadAll(io.LimitReader(src, int64(limit)+1))
	if err != nil {
		var tooSlow interface{ Timeout() bool }
		if !errors.As(err, &tooSlow) {
			refuse(w, http.StatusBadRequest, "the request ended early")
		}
		return false
	}
	if len(body) > limit {
		if isJSON || s.o.Block {
			refuse(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("the request is larger than the %d MB ocluso can check for keys", limit>>20))
			return false
		}
		// A large upload: look for stored keys while it goes by. The mask is
		// as long as the key, so the file keeps its size.
		all := newMasker(io.MultiReader(bytes.NewReader(body), src), c.Forms())
		if m, ok := all.(*masker); ok {
			m.patient = true
			m.hit = func() { found([]string{"a stored key"}) }
		}
		r.Body = struct {
			io.Reader
			io.Closer
		}{all, r.Body}
		return true
	}
	out, names, ok := []byte(nil), []string(nil), false
	if isJSON {
		out, names, ok = c.JSON(body)
	}
	if !ok { // files, forms, broken JSON: keep every length as it is
		out, names = c.Text(body, true)
	}
	if !found(names) {
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(out))
	r.ContentLength = int64(len(out))
	r.TransferEncoding = nil
	r.Header.Set("Content-Length", fmt.Sprint(len(out)))
	return true
}

func list(names []string) string {
	set := map[string]bool{}
	for _, n := range names {
		set[n] = true
	}
	var out []string
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}
