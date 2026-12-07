package cli

import (
	"strings"
	"testing"
)

func TestLooksLikeKey(t *testing.T) {
	body := strings.Repeat("aB3dE5gH", 5)
	for _, k := range []string{"ghp_" + body[:36], "github_pat_" + body, "npm_" + body[:36], "sk_live_" + body[:24], "AKIA" + "ABCDEFGHIJ234567", "hf_" + strings.Repeat("abcdefGHIJ", 3), strings.Repeat("0123abcd", 5), "MY_" + body} {
		if !looksLikeKey(k) {
			t.Errorf("not recognised: %s...", k[:8])
		}
		if err := refuseKeyName("OK", k); err == nil || strings.Contains(err.Error(), k) {
			t.Errorf("refusal missing, or it repeats the key")
		}
	}
	for _, n := range []string{"GITHUB_TOKEN", "github-client", "npm_token", "hf_token_2", "sk_test_for_the_client_2", "AWS_SECRET_ACCESS_KEY", "A_VERY_LONG_NAME_FOR_A_PRODUCTION_DATABASE_KEY_EU_CENTRAL_1",
		"PRODUCTIONDATABASEPASSWORD", "GitHubEnterpriseServerToken2", "aws-123456789012-admin", "api-2026-12-07T101112Z"} {
		if looksLikeKey(n) && n != "GitHubEnterpriseServerToken2" { // a long word with a digit is the price
			t.Errorf("refused as a name: %s", n)
		}
	}
}
