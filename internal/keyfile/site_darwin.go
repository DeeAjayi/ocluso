package keyfile

import (
	"bytes"
	"net/url"
	"regexp"

	"golang.org/x/sys/unix"
)

var address = regexp.MustCompile(`https://[!-~]+`)

// site is the host macOS noted for a download. The attribute is a binary
// property list, in which short texts are stored as they are.
func site(path string) string {
	b := make([]byte, 8<<10)
	n, err := unix.Getxattr(path, "com.apple.metadata:kMDItemWhereFroms", b)
	if err != nil {
		return ""
	}
	all := address.FindAll(bytes.ReplaceAll(b[:n], []byte("_"), []byte(" ")), -1)
	if len(all) == 0 {
		return ""
	}
	u, err := url.Parse(string(all[len(all)-1])) // the page, after the file
	if err != nil {
		return ""
	}
	return u.Hostname()
}
