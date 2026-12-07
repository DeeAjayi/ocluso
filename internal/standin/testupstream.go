//go:build testkeyring

package standin

// This file is compiled ONLY with `-tags testkeyring`: the end-to-end tests
// point the listener at a fake provider on this machine. In release builds
// nothing in the environment can change where a key goes or who is trusted.

import (
	"crypto/x509"
	"os"
)

func init() {
	testUpstream = func() (string, *x509.CertPool) {
		addr := os.Getenv("OCLUSO_TEST_UPSTREAM")
		testProxyOff = addr != ""
		pool := x509.NewCertPool()
		if b, err := os.ReadFile(os.Getenv("OCLUSO_TEST_UPSTREAM_CA")); err == nil {
			pool.AppendCertsFromPEM(b)
		}
		return addr, pool
	}
}
