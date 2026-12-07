package cli

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/oladipupo/tokenward/internal/config"
	"github.com/oladipupo/tokenward/internal/rcscan"
)

// valueFromRC returns the value assigned at FILE:LINE, for `add --from-rc`.
// Only lines `scan-rc` reports can be read, so this is not a way to read
// arbitrary files. The file is never edited.
func valueFromRC(ref string) (string, error) {
	i := strings.LastIndexByte(ref, ':')
	if i < 0 {
		return "", usagef("--from-rc expects FILE:LINE as shown by `tokenward scan-rc`")
	}
	line, err := strconv.Atoi(ref[i+1:])
	if err != nil {
		return "", usagef("--from-rc expects FILE:LINE as shown by `tokenward scan-rc`")
	}
	for _, f := range rcscan.Scan(config.Home()) {
		if f.File != filepath.Clean(ref[:i]) || f.Line != line {
			continue
		}
		if f.Kind != "literal" {
			return "", fmt.Errorf("%s is set by a command, so there is no value to import", f.Name)
		}
		// The scanner is not a shell: refuse anything a shell would treat specially.
		if f.Trailing || strings.ContainsAny(f.Value, " \t$\\'\"`;&|<>()") {
			return "", fmt.Errorf("the value of %s uses shell syntax tokenward can't import; add it by hand", f.Name)
		}
		return f.Value, nil
	}
	return "", fmt.Errorf("no exported token at %s; the file may have changed (run `tokenward scan-rc`)", ref)
}
