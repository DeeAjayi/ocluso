package cli

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// With HTTP/2, GODEBUG=http2debug=2 makes Go print every header, so anyone
// able to start `ocluso check` could read the key it sends.
func TestChecksDoNotUseHTTP2(t *testing.T) {
	proto := 0
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { proto = r.ProtoMajor }))
	s.EnableHTTP2 = true
	s.StartTLS()
	defer s.Close()
	c := NewApp().HTTP
	c.Transport.(*http.Transport).TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	c.Transport.(*http.Transport).TLSClientConfig.NextProtos = nil
	r, err := c.Get(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if proto != 1 {
		t.Fatalf("HTTP/%d", proto)
	}
}
