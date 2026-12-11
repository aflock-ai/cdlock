// Package rookeryverify implements admit.Verifier with rookery's policy
// verifier: the policy envelope must verify under a configured key, and the
// image digest must satisfy every step of the policy with evidence read from
// Archivista.
package rookeryverify

import (
	"bytes"
	"context"
	"crypto"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/aflock-ai/rookery/attestation/archivista"
	"github.com/aflock-ai/rookery/attestation/cryptoutil"
	"github.com/aflock-ai/rookery/attestation/dsse"
	"github.com/aflock-ai/rookery/attestation/policy"
	"github.com/aflock-ai/rookery/attestation/slsa"
	"github.com/aflock-ai/rookery/attestation/source"
	"github.com/aflock-ai/rookery/attestation/workflow"

	// Registers the policyverify attestor workflow.Verify runs.
	_ "github.com/aflock-ai/rookery/plugins/attestors/policyverify"

	"github.com/aflock-ai/cdlock/internal/admit"
)

// Verifier holds the loaded policies, their keys and the evidence source.
type Verifier struct {
	policies  map[string]dsse.Envelope
	verifiers []cryptoutil.Verifier
	source    source.Sourcer
	client    *archivista.Client // for finding the commit an image was built from; nil when the source is injected
	timeout   time.Duration
}

// New loads every policy envelope and key named in cfg. A policy that does
// not parse is a startup error, not a runtime refusal: a verifier that
// cannot read its policy must not start.
func New(cfg admit.Config, src source.Sourcer) (*Verifier, error) {
	v := &Verifier{policies: map[string]dsse.Envelope{}, source: src, timeout: 10 * time.Second} // under the webhook's 15s timeout
	if len(cfg.PolicyKeys) == 0 {
		return nil, fmt.Errorf("no policyKeys: refusing to trust unsigned policies")
	}
	for _, path := range cfg.PolicyKeys {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		pv, err := cryptoutil.NewVerifierFromReader(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("policy key %s: %w", path, err)
		}
		v.verifiers = append(v.verifiers, pv)
	}
	for name, path := range cfg.Policies {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var env dsse.Envelope
		if err := json.Unmarshal(b, &env); err != nil {
			return nil, fmt.Errorf("policy %s: not a DSSE envelope: %w", name, err)
		}
		if len(env.Signatures) == 0 {
			return nil, fmt.Errorf("policy %s is unsigned", name)
		}
		if err := checkTrust(env.Payload); err != nil {
			return nil, fmt.Errorf("policy %s: %w", name, err)
		}
		v.policies[name] = env
	}
	if v.source == nil {
		// No fixed source: each verification gets its own Archivista source
		// (see sourceFor), built on this one client.
		if cfg.Archivista == "" {
			return nil, fmt.Errorf("no archivista URL to read evidence from")
		}
		var opts []archivista.Option
		if name := cfg.ArchivistaTokenEnv; name != "" && os.Getenv(name) != "" {
			opts = append(opts, archivista.WithAuthTokenSource(func() (string, error) {
				return strings.TrimSpace(os.Getenv(name)), nil
			}))
		} else if cfg.ArchivistaTokenFile != "" {
			f := cfg.ArchivistaTokenFile
			opts = append(opts, archivista.WithAuthTokenSource(func() (string, error) {
				b, err := os.ReadFile(f)
				return strings.TrimSpace(string(b)), err
			}))
		}
		v.client = archivista.New(cfg.Archivista, opts...)
	}
	return v, nil
}

// Verify checks digest (hex sha256) against the named policy. Admission
// knows only the image, so the commit it was built from is found from the
// image's own push collection and seeded too (see VerifyCommit); the image
// passes if it satisfies the policy for any such commit.
func (v *Verifier) Verify(ctx context.Context, policy, digest string) error {
	if v.client == nil {
		return v.VerifyCommit(ctx, policy, digest, "")
	}
	dctx, cancel := context.WithTimeout(ctx, v.timeout)
	commits, err := discoverCommits(dctx, v.client, digest)
	cancel()
	if err != nil || len(commits) == 0 {
		return v.VerifyCommit(ctx, policy, digest, "")
	}
	var errs []string
	for _, c := range commits {
		err := v.VerifyCommit(ctx, policy, digest, c)
		if err == nil {
			return nil
		}
		errs = append(errs, fmt.Sprintf("commit %s: %v", c[:12], err))
	}
	return fmt.Errorf("%s", strings.Join(errs, "; "))
}

// VerifyCommit checks digest against the named policy, also seeding the
// commit the artifact was built from. rookery searches only the seeds the
// caller gives (it never follows a collection's back-references), so a
// policy whose steps are linked by commit (build, scans, tests) needs the
// commit as a seed. Commit binding then counts a collection only if its git
// attestation names exactly that commit, so passing a different commit makes
// the artifact's own collections stop counting.
func (v *Verifier) VerifyCommit(ctx context.Context, policy, digest, commit string) error {
	env, ok := v.policies[policy]
	if !ok {
		return fmt.Errorf("policy %s is not loaded", policy)
	}
	ctx, cancel := context.WithTimeout(ctx, v.timeout)
	defer cancel()
	seeds := []cryptoutil.DigestSet{{cryptoutil.DigestValue{Hash: crypto.SHA256}: digest}}
	if root, err := singleProductRoot(digest); err == nil {
		seeds = append(seeds, cryptoutil.DigestSet{cryptoutil.DigestValue{Hash: crypto.SHA256}: root})
	}
	opts := []workflow.VerifyOption{workflow.VerifyWithCollectionSource(v.sourceFor())}
	if commit != "" {
		seeds = append(seeds, cryptoutil.DigestSet{cryptoutil.DigestValue{Hash: crypto.SHA1}: commit})
		opts = append(opts, workflow.VerifyWithCommitBinding(commit))
	}
	opts = append(opts, workflow.VerifyWithSubjectDigests(seeds))
	res, err := workflow.Verify(ctx, env, v.verifiers, opts...)
	if err != nil {
		return err
	}
	if res.VerificationSummary.VerificationResult != slsa.PassedVerificationResult {
		return fmt.Errorf("verification %s", res.VerificationSummary.VerificationResult)
	}
	return nil
}

// sourceFor returns the evidence source for one verification. An
// ArchivistaSource remembers every gitoid it has returned and excludes them
// from later searches, which is right within one verification and wrong
// across them: shared by a long-lived webhook, it let the first admission of
// an image find its build and made every later admission of the same image
// find nothing (measured: 0 of 12 admitted after the first, while a fresh
// process passed 12 of 12). So each verification gets a fresh source on the
// shared client. A source passed to New (tests) is used as is.
func (v *Verifier) sourceFor() source.Sourcer {
	if v.source != nil {
		return v.source
	}
	return source.NewArchivistaSource(v.client)
}

// checkTrust refuses a policy whose root or TSA certificates are not PEM. A
// transposed policy carries empty placeholders until the signer fills them;
// such a policy can never pass, so the verifier must not start with it.
func checkTrust(payload []byte) error {
	var p policy.Policy
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("payload is not a policy: %w", err)
	}
	for kind, roots := range map[string]map[string]policy.Root{"root": p.Roots, "timestamp authority": p.TimestampAuthorities} {
		for name, r := range roots {
			if b, _ := pem.Decode(r.Certificate); b == nil {
				return fmt.Errorf("%s %s has no PEM certificate (fill it with transpose -trust before signing)", kind, name)
			}
		}
	}
	return nil
}
