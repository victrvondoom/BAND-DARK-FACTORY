package guard

import (
	"strings"
	"testing"

	"github.com/victrvondoom/band-dark-factory/internal/attest"
)

var key = []byte("0123456789abcdef0123456789abcdef")

func tok(t *testing.T, wo int, sha string) string {
	s, err := attest.Sign(key, attest.Payload{WO: wo, SHA: sha, Darkness: 4, ClearedBy: "ledger", Gates: []string{"scope"}})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestGuard(t *testing.T) {
	sha := "abcdef1234567890"
	good := PR{Number: 1, Branch: "band/wo-7-fix", HeadSHA: sha, Body: "Band-Work-Order: WO-7\n\n" + attest.Prefix + tok(t, 7, sha)}
	if v := Evaluate(key, good); !v.Pass {
		t.Fatalf("good blocked: %+v", v)
	}
	cases := map[string]PR{
		"no attestation": {Number: 2, Branch: "band/wo-7", HeadSHA: sha},
		"new commit":     {Number: 3, Branch: "band/wo-7", HeadSHA: "ffff", Body: attest.Prefix + tok(t, 7, sha)},
		"other order":    {Number: 4, Branch: "band/wo-8", HeadSHA: sha, Body: attest.Prefix + tok(t, 7, sha)},
		"forged":         {Number: 5, Branch: "band/wo-7", HeadSHA: sha, Body: attest.Prefix + strings.Replace(tok(t, 7, sha), "e", "f", 1)},
	}
	for name, pr := range cases {
		if v := Evaluate(key, pr); v.Pass {
			t.Fatalf("%s passed: %+v", name, v)
		}
	}
	if v := Evaluate(key, PR{Number: 6, HeadSHA: sha}); !v.Pass {
		t.Fatal("human PR without an order must pass")
	}
	// A token in a comment counts too.
	if v := Evaluate(key, PR{Branch: "band/wo-7", HeadSHA: sha, Comments: []string{"cleared\n" + attest.Prefix + tok(t, 7, sha)}}); !v.Pass {
		t.Fatal("comment attestation ignored")
	}
}
