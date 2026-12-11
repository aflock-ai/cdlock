// Package gate checks a commit before the cdlock Action does anything else:
// optionally that a Pushgate verdict says the commit passed a named Pushgate
// release, and optionally that the commit's CI evidence satisfies a signed
// cilock CI policy. Both are evaluated by rookery's policy engine with the
// commit as the subject (sha1 of the commit id) and commit binding on, so a
// verdict or collection for any other commit cannot satisfy the gate.
package gate

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/aflock-ai/rookery/attestation/cryptoutil"
	"github.com/aflock-ai/rookery/attestation/dsse"
	"github.com/aflock-ai/rookery/attestation/policy"
	"github.com/aflock-ai/rookery/attestation/slsa"
	"github.com/aflock-ai/rookery/attestation/source"
	"github.com/aflock-ai/rookery/attestation/timestamp"
	"github.com/aflock-ai/rookery/attestation/workflow"
)

// PushgateCommitSubject is the subject-name prefix a Pushgate verdict uses
// for the commit it judged.
const PushgateCommitSubject = "https://pushgate.dev/v0.1/commithash:"

// PushgatePredicates are the Pushgate verdict versions a reader must accept
// (judge jade/factory/vsa-predicate-versions.json), newest first.
var PushgatePredicates = []string{
	"https://pushgate.dev/verification_summary/v0.7",
	"https://pushgate.dev/verification_summary/v0.6",
	"https://pushgate.dev/verification_summary/v0.5",
	"https://pushgate.dev/verification_summary/v0.4",
	"https://pushgate.dev/verification_summary/v0.3",
	"https://pushgate.dev/verification_summary/v0.2",
	"https://pushgate.dev/verification_summary/v0.1",
}

var (
	commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
	repoRe   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	idRe     = regexp.MustCompile(`^[0-9]+$`)
	uuidRe   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
	emailRe  = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)
)

// Trust is what the platform's discovery document says to trust.
type Trust struct {
	Archivista string
	// Fulcio roots (self-signed) and intermediates from trust_bundle_pem.
	Roots, Intermediates []*x509.Certificate
	// TSA chain from tsa_cert_chain_url.
	TSA []*x509.Certificate
	// SignerSAN and SignerIssuer identify the platform's verdict signer.
	SignerSAN, SignerIssuer string
	// UserIssuer is the issuer of people's signing certificates, which is
	// what signs a policy published with cilock policy publish.
	UserIssuer string
}

// Discover reads platform/.well-known/judge-configuration and the TSA chain
// it names. Everything must be https.
func Discover(ctx context.Context, hc *http.Client, platform string) (Trust, error) {
	var t Trust
	base, err := httpsURL(platform)
	if err != nil {
		return t, err
	}
	var d struct {
		Archivista string `json:"archivista_url"`
		Signing    *struct {
			TrustBundlePEM string `json:"trust_bundle_pem"`
			TSAChainURL    string `json:"tsa_cert_chain_url"`
			UserIssuer     string `json:"fulcio_oidc_issuer"`
			PlatformSigner *struct {
				SAN    string `json:"san"`
				Issuer string `json:"issuer"`
			} `json:"platform_signer"`
		} `json:"signing"`
	}
	b, err := get(ctx, hc, strings.TrimRight(base, "/")+"/.well-known/judge-configuration")
	if err != nil {
		return t, fmt.Errorf("discovery: %w", err)
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return t, fmt.Errorf("discovery document: %w", err)
	}
	if d.Signing == nil || d.Signing.PlatformSigner == nil {
		return t, fmt.Errorf("discovery document names no signing roots or platform signer")
	}
	if t.Archivista, err = httpsURL(d.Archivista); err != nil {
		return t, fmt.Errorf("archivista_url: %w", err)
	}
	certs, err := parseCerts([]byte(d.Signing.TrustBundlePEM))
	if err != nil || len(certs) == 0 {
		return t, fmt.Errorf("trust_bundle_pem: no certificates (%v)", err)
	}
	for _, c := range certs {
		if selfSigned(c) {
			t.Roots = append(t.Roots, c)
		} else {
			t.Intermediates = append(t.Intermediates, c)
		}
	}
	if len(t.Roots) == 0 {
		return t, fmt.Errorf("trust_bundle_pem has no root certificate")
	}
	tsaURL, err := httpsURL(d.Signing.TSAChainURL)
	if err != nil {
		return t, fmt.Errorf("tsa_cert_chain_url: %w", err)
	}
	tb, err := get(ctx, hc, tsaURL)
	if err != nil {
		return t, fmt.Errorf("TSA chain: %w", err)
	}
	if t.TSA, err = parseCerts(tb); err != nil || len(t.TSA) == 0 {
		return t, fmt.Errorf("TSA chain: no certificates (%v)", err)
	}
	t.SignerSAN, t.SignerIssuer = d.Signing.PlatformSigner.SAN, d.Signing.PlatformSigner.Issuer
	t.UserIssuer = d.Signing.UserIssuer
	if t.SignerSAN == "" || t.SignerIssuer == "" {
		return t, fmt.Errorf("discovery document names an empty platform signer")
	}
	return t, nil
}

// Pushgate pins the verdict a commit must carry.
type Pushgate struct {
	Commit       string // 40-hex commit id
	Repository   string // OWNER/NAME
	RepositoryID string // GitHub's numeric repository id
	Release      string // Pushgate policy release id (uuid)
	PolicyDigest string // optional: sha256 of that release's policy
	Tenant       string // optional: platform tenant id (uuid)
}

// Validate checks the inputs before anything is fetched: a malformed one is
// a usage error, not a refusal.
func (p Pushgate) Validate() error {
	switch {
	case !commitRe.MatchString(p.Commit):
		return fmt.Errorf("commit %q is not a 40-hex commit id", p.Commit)
	case !repoRe.MatchString(p.Repository):
		return fmt.Errorf("repository %q is not OWNER/NAME", p.Repository)
	case !idRe.MatchString(p.RepositoryID):
		return fmt.Errorf("repository id %q is not numeric", p.RepositoryID)
	case !uuidRe.MatchString(p.Release):
		return fmt.Errorf("pushgate release %q is not a release id (uuid)", p.Release)
	case p.PolicyDigest != "" && !sha256Re.MatchString(p.PolicyDigest):
		return fmt.Errorf("pushgate policy digest %q is not 64 hex", p.PolicyDigest)
	case p.Tenant != "" && !uuidRe.MatchString(p.Tenant):
		return fmt.Errorf("pushgate tenant %q is not a uuid", p.Tenant)
	}
	return nil
}

// PushgatePolicy is the policy a verdict of one predicate version must
// satisfy: signed by the platform verdict signer under the platform roots,
// PASSED, for this commit, repository and release.
func PushgatePolicy(p Pushgate, t Trust, predicateType string) (policy.Policy, error) {
	var out policy.Policy
	if err := p.Validate(); err != nil {
		return out, err
	}
	lit := func(s string) string { b, _ := json.Marshal(s); return string(b) } // a JSON string is a Rego string
	rules := []string{
		"package cdlock_pushgate_gate",
		`deny[msg] { input.verificationResult != "PASSED"; msg := sprintf("verdict is %v, not PASSED", [input.verificationResult]) }`,
		fmt.Sprintf(`deny[msg] { input.commit != %s; msg := sprintf("verdict is for commit %%v", [input.commit]) }`, lit(p.Commit)),
		fmt.Sprintf(`deny[msg] { lower(input.repository) != %s; msg := sprintf("verdict is for repository %%v", [input.repository]) }`, lit("github.com/"+strings.ToLower(p.Repository))),
		fmt.Sprintf(`deny[msg] { input.repository_id != %s; msg := sprintf("verdict is for repository id %%v", [input.repository_id]) }`, lit(p.RepositoryID)),
		fmt.Sprintf(`deny[msg] { input.policy.uri != %s; msg := sprintf("verdict is for policy %%v, not the required release", [input.policy.uri]) }`, lit("https://pushgate.dev/policy/release/"+p.Release)),
	}
	if p.PolicyDigest != "" {
		rules = append(rules, fmt.Sprintf(`deny[msg] { input.policy.digest.sha256 != %s; msg := "verdict is for another revision of the release" }`, lit(p.PolicyDigest)))
	}
	if p.Tenant != "" {
		rules = append(rules, fmt.Sprintf(`deny[msg] { input.tenant != %s; msg := sprintf("verdict is from tenant %%v", [input.tenant]) }`, lit(p.Tenant)))
	}
	doc := map[string]any{
		"expires":              time.Now().Add(time.Hour).UTC().Format(time.RFC3339),
		"roots":                map[string]any{"platform-fulcio": root(t.Roots, t.Intermediates)},
		"timestampauthorities": map[string]any{"platform-tsa": root(rootsOf(t.TSA), nonRootsOf(t.TSA))},
		"steps":                map[string]any{},
		"externalAttestations": map[string]any{
			"pushgate-verdict": map[string]any{
				"name":          "pushgate-verdict",
				"predicateType": predicateType,
				"commitSubject": PushgateCommitSubject,
				"required":      true,
				"functionaries": []any{map[string]any{
					"type": "root",
					"certConstraint": map[string]any{
						"commonname": "*", "dnsnames": []string{"*"}, "organizations": []string{"*"}, "uris": []string{"*"},
						"emails":     []string{t.SignerSAN},
						"roots":      []string{"platform-fulcio"},
						"extensions": map[string]string{"issuer": t.SignerIssuer},
					},
				}},
				"regopolicies": []any{map[string]any{"name": "cdlock-pushgate-gate", "module": []byte(strings.Join(rules, "\n") + "\n")}},
			},
		},
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return out, fmt.Errorf("building the Pushgate policy: %w", err)
	}
	return out, nil
}

// VerifyPushgate passes when a verdict of any accepted version satisfies
// PushgatePolicy. The policy is built here from the inputs and the
// discovered roots, so it is signed with a key that exists only for this
// call; trust comes from the roots and signer identity inside it.
// newSource gives each verification its own evidence source: an
// ArchivistaSource excludes every gitoid it has already returned, so one
// shared across verifications (or across predicate versions) can hide
// evidence from the next.
func VerifyPushgate(ctx context.Context, p Pushgate, t Trust, newSource func() source.Sourcer) error {
	var errs []string
	for _, pt := range PushgatePredicates {
		pol, err := PushgatePolicy(p, t, pt)
		if err != nil {
			return err
		}
		env, verifier, err := signEphemeral(pol)
		if err != nil {
			return err
		}
		err = run(ctx, env, []cryptoutil.Verifier{verifier}, p.Commit, newSource())
		if err == nil {
			return nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", pt[strings.LastIndex(pt, "/")+1:], err))
	}
	return fmt.Errorf("no Pushgate verdict for commit %s passed release %s (%s)", p.Commit, p.Release, strings.Join(errs, "; "))
}

// CIPolicy is a signed cilock CI policy and who may have signed it: PEM
// public keys, or the emails of the people who approved it with cilock
// policy publish (keyless, under the platform roots).
type CIPolicy struct {
	Envelope dsse.Envelope
	Keys     []cryptoutil.Verifier
	Signers  []string
}

// VerifyCIPolicy passes when the commit's CI evidence satisfies the policy.
func VerifyCIPolicy(ctx context.Context, commit string, c CIPolicy, t Trust, newSource func() source.Sourcer) error {
	if !commitRe.MatchString(commit) {
		return fmt.Errorf("commit %q is not a 40-hex commit id", commit)
	}
	if len(c.Envelope.Signatures) == 0 {
		return fmt.Errorf("the CI policy is unsigned")
	}
	if len(c.Keys) == 0 && len(c.Signers) == 0 {
		return fmt.Errorf("the CI policy needs a key or a signer email to verify against")
	}
	for _, e := range c.Signers {
		if !emailRe.MatchString(e) {
			return fmt.Errorf("signer %q is not an email", e)
		}
	}
	var opts []workflow.VerifyOption
	if len(c.Signers) > 0 {
		tsa := []timestamp.TimestampVerifier{timestamp.NewVerifier(timestamp.VerifyWithCerts(t.TSA))}
		opts = append(opts,
			workflow.VerifyWithPolicyCARoots(t.Roots),
			workflow.VerifyWithPolicyCAIntermediates(t.Intermediates),
			workflow.VerifyWithPolicyTimestampAuthorities(tsa),
			workflow.VerifyWithPolicyCertConstraints("*", []string{"*"}, c.Signers, []string{"*"}, []string{"*"}),
		)
	}
	return run(ctx, c.Envelope, c.Keys, commit, newSource(), opts...)
}

func run(ctx context.Context, env dsse.Envelope, verifiers []cryptoutil.Verifier, commit string, src source.Sourcer, extra ...workflow.VerifyOption) error {
	subject := cryptoutil.DigestSet{cryptoutil.DigestValue{Hash: crypto.SHA1}: commit}
	opts := append([]workflow.VerifyOption{
		workflow.VerifyWithSubjectDigests([]cryptoutil.DigestSet{subject}),
		workflow.VerifyWithCommitBinding(commit),
		workflow.VerifyWithCollectionSource(src),
	}, extra...)
	res, err := workflow.Verify(ctx, env, verifiers, opts...)
	if err != nil {
		return err
	}
	if res.VerificationSummary.VerificationResult != slsa.PassedVerificationResult {
		return fmt.Errorf("verification %s", res.VerificationSummary.VerificationResult)
	}
	return nil
}

func signEphemeral(p policy.Policy) (dsse.Envelope, cryptoutil.Verifier, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return dsse.Envelope{}, nil, err
	}
	s := cryptoutil.NewECDSASigner(key, crypto.SHA256)
	v, err := s.Verifier()
	if err != nil {
		return dsse.Envelope{}, nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return dsse.Envelope{}, nil, err
	}
	env, err := dsse.Sign(policy.PolicyPredicate, bytes.NewReader(b), dsse.SignWithSigners(s))
	return env, v, err
}

func root(roots, intermediates []*x509.Certificate) map[string]any {
	r := map[string]any{"certificate": pemOf(roots[0])}
	var im [][]byte
	for _, c := range roots[1:] {
		im = append(im, pemOf(c))
	}
	for _, c := range intermediates {
		im = append(im, pemOf(c))
	}
	if len(im) > 0 {
		r["intermediates"] = im
	}
	return r
}

func rootsOf(cs []*x509.Certificate) []*x509.Certificate {
	var out []*x509.Certificate
	for _, c := range cs {
		if selfSigned(c) {
			out = append(out, c)
		}
	}
	if len(out) == 0 && len(cs) > 0 {
		out = cs[len(cs)-1:] // a chain without its root: trust its last certificate
	}
	return out
}

func nonRootsOf(cs []*x509.Certificate) []*x509.Certificate {
	var out []*x509.Certificate
	for _, c := range cs {
		if !selfSigned(c) {
			out = append(out, c)
		}
	}
	return out
}

func selfSigned(c *x509.Certificate) bool {
	return bytes.Equal(c.RawSubject, c.RawIssuer) && c.CheckSignatureFrom(c) == nil
}

func pemOf(c *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
}

func parseCerts(b []byte) ([]*x509.Certificate, error) {
	var out []*x509.Certificate
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			return out, nil
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
}

func httpsURL(s string) (string, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", fmt.Errorf("%q is not an https URL", s)
	}
	return s, nil
}

func get(ctx context.Context, hc *http.Client, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned %s", u, res.Status)
	}
	return io.ReadAll(io.LimitReader(res.Body, 1<<20))
}
