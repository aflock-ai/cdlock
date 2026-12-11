package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aflock-ai/rookery/attestation/archivista"
	"github.com/aflock-ai/rookery/attestation/cryptoutil"
	"github.com/aflock-ai/rookery/attestation/source"

	"github.com/aflock-ai/cdlock/internal/gate"
)

// runGate checks the commit the Action runs on before the Action does
// anything else. Each check is optional; at least one must be asked for.
func runGate(args []string) int {
	fl := flag.NewFlagSet("gate", flag.ContinueOnError)
	commit := fl.String("commit", "", "40-hex commit id the gate is about")
	repo := fl.String("repo", "", "OWNER/NAME of the repository")
	repoID := fl.String("repo-id", "", "GitHub's numeric repository id")
	release := fl.String("pushgate-release", "", "require a PASSED Pushgate verdict for the commit under this release id")
	digest := fl.String("pushgate-policy-digest", "", "optional: sha256 of the release's policy")
	tenant := fl.String("pushgate-tenant", "", "optional: platform tenant id the verdict must come from")
	ciPolicy := fl.String("ci-policy", "", "require the commit's CI evidence to satisfy this signed cilock policy (DSSE envelope)")
	var keys, signers multi
	fl.Var(&keys, "ci-policy-key", "PEM public key the CI policy may be signed with (repeatable)")
	fl.Var(&signers, "ci-policy-signer", "email of a person who may have approved the CI policy with cilock policy publish (repeatable, or comma separated)")
	platform := fl.String("platform-url", "https://platform.testifysec.com", "platform whose discovery document names Archivista and the signing roots")
	archOverride := fl.String("archivista", "", "Archivista URL; overrides discovery")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	fail := func(code int, format string, a ...any) int {
		msg := fmt.Sprintf(format, a...)
		fmt.Printf("::error title=cdlock gate::%s\n", strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(msg))
		fmt.Fprintln(os.Stderr, "cdlock gate:", msg)
		return code
	}
	if *release == "" && *ciPolicy == "" {
		return fail(2, "gate needs -pushgate-release, -ci-policy, or both")
	}
	if *release != "" {
		p := gate.Pushgate{Commit: *commit, Repository: *repo, RepositoryID: *repoID, Release: *release, PolicyDigest: *digest, Tenant: *tenant}
		if err := p.Validate(); err != nil {
			return fail(2, "%v", err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	trust, err := gate.Discover(ctx, &http.Client{Timeout: 15 * time.Second}, *platform)
	if err != nil {
		return fail(2, "reading the platform's trust roots: %v", err)
	}
	if *archOverride != "" {
		trust.Archivista = *archOverride
	}
	var opts []archivista.Option
	if tok := strings.TrimSpace(os.Getenv("CDLOCK_ARCHIVISTA_TOKEN")); tok != "" {
		opts = append(opts, archivista.WithAuthTokenSource(func() (string, error) { return tok, nil }))
	}
	client := archivista.New(trust.Archivista, opts...)
	src := func() source.Sourcer { return source.NewArchivistaSource(client) }

	if *release != "" {
		p := gate.Pushgate{Commit: *commit, Repository: *repo, RepositoryID: *repoID, Release: *release, PolicyDigest: *digest, Tenant: *tenant}
		if err := gate.VerifyPushgate(ctx, p, trust, src); err != nil {
			return fail(1, "%v", err)
		}
		fmt.Printf("cdlock gate: commit %s passed Pushgate release %s\n", *commit, *release)
	}
	if *ciPolicy != "" {
		b, err := os.ReadFile(*ciPolicy)
		if err != nil {
			return fail(2, "reading the CI policy: %v", err)
		}
		var c gate.CIPolicy
		if err := json.Unmarshal(b, &c.Envelope); err != nil {
			return fail(2, "the CI policy is not a DSSE envelope: %v", err)
		}
		for _, k := range keys {
			kb, err := os.ReadFile(k)
			if err != nil {
				return fail(2, "reading CI policy key: %v", err)
			}
			v, err := cryptoutil.NewVerifierFromReader(bytes.NewReader(kb))
			if err != nil {
				return fail(2, "CI policy key %s: %v", k, err)
			}
			c.Keys = append(c.Keys, v)
		}
		for _, s := range signers {
			for _, e := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
				c.Signers = append(c.Signers, e)
			}
		}
		if err := gate.VerifyCIPolicy(ctx, *commit, c, trust, src); err != nil {
			return fail(1, "commit %s does not satisfy the CI policy: %v", *commit, err)
		}
		fmt.Printf("cdlock gate: commit %s satisfies the CI policy\n", *commit)
	}
	return 0
}
