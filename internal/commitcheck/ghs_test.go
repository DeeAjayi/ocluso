package commitcheck

import (
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func TestGitHubAppJWT(t *testing.T) {
	sig := make([]byte, 256)
	rand.Read(sig)
	b := base64.RawURLEncoding.EncodeToString
	key := "ghs_" + "2871903_" + b([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + b([]byte(`{"iss":"github","sub":"installation","exp":1800000000}`)) + "." + b(sig)
	for _, text := range []string{key, "GITHUB_TOKEN=" + key + "\n", `{"token": "` + key + `"}`} {
		got := NewFinder(nil).Keys([]byte(text))
		if len(got) != 1 {
			t.Errorf("found %d keys in %.30q", len(got), text)
		}
	}
	if len(NewFinder(nil).Keys([]byte("ghs_2871903_eyJ.eyJ.x"))) != 0 {
		t.Error("too short to be one")
	}
}
