package rookeryverify

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/aflock-ai/rookery/attestation/archivista"
	"github.com/aflock-ai/rookery/attestation/dsse"
)

const (
	gitAttestation    = "https://aflock.ai/attestations/git/v0.1"
	registryDigestTag = "/oci/v0.1/registrydigest:"
	maxEnvelopes      = 16
	maxCommits        = 4
	maxEnvelopeBytes  = 8 << 20
)

var commitHexRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// commitsFromEnvelope returns the commit an image's own push collection
// names: the envelope must sign digest as an OCI registry digest and carry a
// hardened git attestation (commithashverified). The commit is only a search
// seed; the policy engine verifies the envelope and binds every collection it
// counts to the commit, so a forged value cannot make anything pass.
func commitsFromEnvelope(env dsse.Envelope, digest string) string {
	var st struct {
		Subject []struct {
			Name   string            `json:"name"`
			Digest map[string]string `json:"digest"`
		} `json:"subject"`
		Predicate struct {
			Attestations []struct {
				Type        string          `json:"type"`
				Attestation json.RawMessage `json:"attestation"`
			} `json:"attestations"`
		} `json:"predicate"`
	}
	if json.Unmarshal(env.Payload, &st) != nil {
		return ""
	}
	pushed := false
	for _, s := range st.Subject {
		if strings.Contains(s.Name, registryDigestTag) && s.Digest["sha256"] == digest {
			pushed = true
		}
	}
	if !pushed {
		return ""
	}
	for _, a := range st.Predicate.Attestations {
		if a.Type != gitAttestation {
			continue
		}
		var g struct {
			CommitHash         string `json:"commithash"`
			CommitHashVerified bool   `json:"commithashverified"`
		}
		if json.Unmarshal(a.Attestation, &g) == nil && g.CommitHashVerified && commitHexRe.MatchString(g.CommitHash) {
			return g.CommitHash
		}
	}
	return ""
}

// discoverCommits finds the commits the image's push collections name.
func discoverCommits(ctx context.Context, c *archivista.Client, digest string) ([]string, error) {
	gitoids, err := c.SearchGitoidsBySubjects(ctx, []string{digest}, nil)
	if err != nil {
		return nil, err
	}
	if len(gitoids) > maxEnvelopes {
		gitoids = gitoids[:maxEnvelopes]
	}
	seen := map[string]bool{}
	for _, g := range gitoids {
		env, err := c.DownloadBounded(ctx, g, maxEnvelopeBytes)
		if err != nil {
			continue
		}
		if commit := commitsFromEnvelope(env, digest); commit != "" {
			seen[commit] = true
		}
	}
	var out []string
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	if len(out) > maxCommits {
		out = out[:maxCommits]
	}
	return out, nil
}
