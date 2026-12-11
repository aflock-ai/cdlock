package rookeryverify

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/aflock-ai/rookery/attestation/dsse"
)

func envelope(t *testing.T, subjectName, subjectDigest, commit string, verified bool) dsse.Envelope {
	t.Helper()
	st := map[string]any{
		"subject": []any{
			map[string]any{"name": subjectName, "digest": map[string]string{"sha256": subjectDigest}},
		},
		"predicate": map[string]any{"attestations": []any{
			map[string]any{"type": gitAttestation, "attestation": map[string]any{"commithash": commit, "commithashverified": verified}},
		}},
	}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	return dsse.Envelope{Payload: b}
}

func TestCommitsFromEnvelope(t *testing.T) {
	d := strings.Repeat("a", 64)
	c := strings.Repeat("b", 40)
	reg := "https://aflock.ai/attestations/oci/v0.1/registrydigest:ghcr.io/acme/api:v1@sha256:" + d
	cases := []struct {
		name string
		env  dsse.Envelope
		want string
	}{
		{"push collection with hardened git", envelope(t, reg, d, c, true), c},
		{"git commit not verified", envelope(t, reg, d, c, false), ""},
		{"digest is a product file, not a registry digest", envelope(t, "https://aflock.ai/attestations/product/v0.3/file:image.tar", d, c, true), ""},
		{"registry digest for another image", envelope(t, reg, strings.Repeat("c", 64), c, true), ""},
		{"commit is not 40 hex", envelope(t, reg, d, "main", true), ""},
		{"not JSON", dsse.Envelope{Payload: []byte("nope")}, ""},
	}
	for _, tc := range cases {
		if got := commitsFromEnvelope(tc.env, d); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
