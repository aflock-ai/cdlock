package rookeryverify

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aflock-ai/rookery/attestation/cryptoutil"
	"github.com/aflock-ai/rookery/attestation/dsse"
	"github.com/aflock-ai/rookery/attestation/policy"
	"github.com/aflock-ai/rookery/attestation/source"

	"github.com/aflock-ai/cdlock/internal/admit"
	pj "github.com/aflock-ai/cdlock/internal/policyjson"
	"github.com/aflock-ai/cdlock/internal/transpose"
	"github.com/aflock-ai/cdlock/internal/workflow"
)

const digest = "3333333333333333333333333333333333333333333333333333333333333333"

type key struct {
	signer cryptoutil.Signer
	pemPub []byte
}

func newKey(t *testing.T) key {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(pub)
	return key{cryptoutil.NewED25519Signer(priv), pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})}
}

// selfSignedCA returns a PEM CA certificate standing in for the platform's
// Fulcio and TSA roots.
func selfSignedCA(t *testing.T) []byte {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

// signedPolicy transposes the repository's kubernetes example and signs it.
func signedPolicy(t *testing.T, k key) []byte {
	return signedPolicyTrust(t, k, true)
}

func signedPolicyTrust(t *testing.T, k key, trust bool) []byte {
	t.Helper()
	data, err := os.ReadFile("../../examples/kubernetes/cdlock.yml")
	if err != nil {
		t.Fatal(err)
	}
	w, fs := workflow.Parse("cdlock.yml", data)
	if len(fs) > 0 {
		t.Fatal(fs)
	}
	o := transpose.Options{Expires: time.Now().Add(24 * time.Hour)}
	if trust {
		ca := selfSignedCA(t)
		o.Roots = map[string]pj.Root{"fulcio-root": {Certificate: ca}}
		o.TSAs = map[string]pj.Root{"platform-tsa": {Certificate: ca}}
	}
	p, err := transpose.ToPolicy(w, o)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(p)
	env, err := dsse.Sign(policy.PolicyPredicate, bytes.NewReader(body), dsse.SignWithSigners(k.signer))
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(env)
	return out
}

func config(t *testing.T, policyEnv []byte, keys ...key) admit.Config {
	t.Helper()
	dir := t.TempDir()
	cfg := admit.Config{Policies: map[string]string{}}
	if policyEnv != nil {
		pp := filepath.Join(dir, "policy.json")
		os.WriteFile(pp, policyEnv, 0o600)
		cfg.Policies["deploy-api"] = pp
	}
	for i, k := range keys {
		kp := filepath.Join(dir, "key"+string(rune('a'+i))+".pem")
		os.WriteFile(kp, k.pemPub, 0o600)
		cfg.PolicyKeys = append(cfg.PolicyKeys, kp)
	}
	return cfg
}

func TestStartupRefusals(t *testing.T) {
	k := newKey(t)
	if _, err := New(config(t, signedPolicy(t, k)), source.NewMemorySource()); err == nil {
		t.Error("started with no policy keys")
	}
	unsigned, _ := json.Marshal(dsse.Envelope{PayloadType: policy.PolicyPredicate, Payload: []byte("{}")})
	if _, err := New(config(t, unsigned, k), source.NewMemorySource()); err == nil || !strings.Contains(err.Error(), "unsigned") {
		t.Errorf("started with an unsigned policy: %v", err)
	}
	if _, err := New(config(t, []byte("not json"), k), source.NewMemorySource()); err == nil {
		t.Error("started with an unreadable policy")
	}
	if _, err := New(config(t, signedPolicyTrust(t, k, false), k), source.NewMemorySource()); err == nil || !strings.Contains(err.Error(), "no PEM certificate") {
		t.Errorf("started with placeholder trust roots: %v", err)
	}
}

func TestVerifyRefusals(t *testing.T) {
	signer, other := newKey(t), newKey(t)
	ctx := context.Background()

	wrongKey, err := New(config(t, signedPolicy(t, signer), other), source.NewMemorySource())
	if err != nil {
		t.Fatal(err)
	}
	errWrong := wrongKey.Verify(ctx, "deploy-api", digest)
	if errWrong == nil {
		t.Fatal("policy signed by an untrusted key verified")
	}

	rightKey, err := New(config(t, signedPolicy(t, signer), signer), source.NewMemorySource())
	if err != nil {
		t.Fatal(err)
	}
	errNoEvidence := rightKey.Verify(ctx, "deploy-api", digest)
	if errNoEvidence == nil {
		t.Fatal("digest with no evidence verified")
	}
	if strings.Contains(errNoEvidence.Error(), "signature") || strings.Contains(errNoEvidence.Error(), "pem") {
		t.Fatalf("no-evidence refusal is about the policy, not the evidence: %v", errNoEvidence)
	}
	if errWrong.Error() == errNoEvidence.Error() {
		t.Fatalf("both refusals read the same (%v); the signature check is not distinguishing keys", errWrong)
	}
	if err := rightKey.Verify(ctx, "other-policy", digest); err == nil {
		t.Fatal("unknown policy verified")
	}
	t.Logf("wrong key: %v", errWrong)
	t.Logf("no evidence: %v", errNoEvidence)
}
