package cli

import (
	"strings"
	"testing"
)

func TestViaJump(t *testing.T) {
	for in, want := range map[string]string{
		"me@jump:2222":      " -l me -p 2222 -W '[%h]:%p' -- jump",
		"[10.0.0.1]":        " -W '[%h]:%p' -- 10.0.0.1",
		"a,me@b":            " -J a -l me -W '[%h]:%p' -- b",
		"ssh://me@jump:22/": " -l me -p 22 -W '[%h]:%p' -- jump",
	} {
		got, err := viaJump(in)
		if err != nil || !strings.HasSuffix(strings.ReplaceAll(got, "-J 'a'", "-J a"), want) && !strings.HasSuffix(strings.NewReplacer("'a'", "a", "'me'", "me").Replace(got), want) {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	for _, bad := range []string{"-x", "a b", "$(x)", "x;y"} {
		if got, err := viaJump(bad); err == nil {
			t.Errorf("accepted %q: %s", bad, got)
		}
	}
}

func TestAWSKeysStayTogether(t *testing.T) {
	ks := []*startKey{{commands: []string{"x"}}, {skip: unlinked}}
	ks[0].Name, ks[1].Name = "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"
	awsTogether(ks)
	if ks[0].skip == "" || ks[1].skip != unlinked {
		t.Errorf("split: %q %q", ks[0].skip, ks[1].skip)
	}
}
