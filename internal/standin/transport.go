package standin

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// testUpstream is set only in test builds (see testupstream.go): where to
// connect instead, and which certificates to trust there.
var testUpstream func() (addr string, roots *x509.CertPool)

// testProxyOff ignores HTTPS_PROXY in tests that set it for the child.
var testProxyOff bool

// Transport returns the connection settings of the listener, for others that
// send something confidential: verified TLS that no variable can weaken, the
// user's proxy, no HTTP/2.
func Transport(ca []byte) (*http.Transport, error) { return transport(ca) }

// DialTLS connects to host:port in the same way, without a proxy.
func DialTLS(ctx context.Context, addr string, ca []byte) (*tls.Conn, error) {
	tr, err := transport(ca)
	if err != nil {
		return nil, err
	}
	c, err := tr.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	cfg := tr.TLSClientConfig.Clone()
	cfg.ServerName, _, _ = net.SplitHostPort(addr)
	t := tls.Client(c, cfg)
	if err := t.HandshakeContext(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return t, nil
}

// transport trusts the system's certificates and those in ca.
func transport(ca []byte) (*http.Transport, error) {
	roots, err := systemRoots()
	if err != nil {
		return nil, err
	}
	if len(ca) > 0 {
		if roots == nil { // macOS: the system's, and then these
			if roots, err = x509.SystemCertPool(); err != nil {
				return nil, err
			}
		}
		if !roots.AppendCertsFromPEM(ca) {
			return nil, errors.New("the certificate file holds no certificate")
		}
	}
	d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	dial := d.DialContext
	if testUpstream != nil {
		if addr, r := testUpstream(); addr != "" {
			roots = r
			dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
				return d.DialContext(ctx, network, addr)
			}
		}
	}
	return &http.Transport{
		Proxy:               upstreamProxy,
		DialContext:         dial,
		TLSClientConfig:     &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 30 * time.Second,
		IdleConnTimeout:     90 * time.Second,
		MaxIdleConnsPerHost: 16,
		DisableCompression:  true,
		// No HTTP/2: GODEBUG=http2debug=2 would print every header, key included.
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	}, nil
}

// systemRoots returns the certificates this machine trusts. Go would also
// take them from SSL_CERT_FILE and SSL_CERT_DIR, and whoever sets those,
// together with a proxy, could read the key. macOS asks the system instead
// (nil), which no variable changes.
func systemRoots() (*x509.CertPool, error) {
	if runtime.GOOS == "darwin" {
		return nil, nil
	}
	return rootsFrom([]string{"/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt", "/etc/ssl/ca-bundle.pem", "/etc/pki/tls/cacert.pem",
		"/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem", "/etc/ssl/cert.pem", "/usr/local/share/certs/ca-root-nss.crt", "/etc/openssl/certs/ca-certificates.crt"},
		[]string{"/etc/ssl/certs", "/etc/pki/tls/certs", "/etc/openssl/certs"})
}

func rootsFrom(files, dirs []string) (*x509.CertPool, error) {
	pool := x509.NewCertPool()
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && pool.AppendCertsFromPEM(b) {
			return pool, nil
		}
	}
	ok := false
	for _, d := range dirs {
		es, _ := filepath.Glob(filepath.Join(d, "*"))
		for _, f := range es {
			if b, err := os.ReadFile(f); err == nil && pool.AppendCertsFromPEM(b) {
				ok = true
			}
		}
	}
	if !ok {
		return nil, errors.New("this system's certificates were not found; install the ca-certificates package")
	}
	return pool, nil
}
