//go:build !testkeyring

package agent

func ignoreParents() bool { return false }
