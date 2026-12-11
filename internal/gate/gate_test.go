package gate

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/invopop/jsonschema"

	"github.com/aflock-ai/rookery/attestation"
	rpolicy "github.com/aflock-ai/rookery/attestation/policy"
)

func testCA(t *testing.T, cn string) *x509.Certificate {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return c
}

func testTrust(t *testing.T) Trust {
	return Trust{
		Archivista: "https://platform.example/archivista",
		Roots:      []*x509.Certificate{testCA(t, "fulcio")},
		TSA:        []*x509.Certificate{testCA(t, "tsa")},
		SignerSAN:  "judge-internal@testifysec.com", SignerIssuer: "https://platform.example/fulcio/oidc",
	}
}

var good = Pushgate{
	Commit:       "ef211576a0e1c2d3b4a5f60718293a4b5c6d7e8f",
	Repository:   "testifysec/judge",
	RepositoryID: "648234269",
	Release:      "6a4e31bc-a182-4cdf-a909-c4419377c802",
	PolicyDigest: "d961fab5526bb584a8411ec6dddb56e0f6692e46cb0c29204b017e5b1a20c736",
	Tenant:       "bb84a7e4-9ce3-434b-a0c6-d9e6e247ec16",
}

func verdict() map[string]any {
	return map[string]any{
		"verificationResult": "PASSED",
		"commit":             good.Commit,
		"repository":         "github.com/testifysec/judge",
		"repository_id":      "648234269",
		"tenant":             good.Tenant,
		"policy": map[string]any{
			"uri":    "https://pushgate.dev/policy/release/" + good.Release,
			"digest": map[string]any{"sha256": good.PolicyDigest},
		},
	}
}

type fake struct {
	typ  string
	Body map[string]any
}

func (f fake) Name() string                                 { return "fake" }
func (f fake) Type() string                                 { return f.typ }
func (f fake) RunType() attestation.RunType                 { return attestation.ExecuteRunType }
func (f fake) Attest(*attestation.AttestationContext) error { return nil }
func (f fake) Schema() *jsonschema.Schema                   { return nil }
func (f fake) MarshalJSON() ([]byte, error)                 { return json.Marshal(f.Body) }

// TestPushgateRego runs the generated Rego through rookery's evaluator: the
// pinned verdict passes, and changing any pinned field is denied.
func TestPushgateRego(t *testing.T) {
	p, err := PushgatePolicy(good, testTrust(t), PushgatePredicates[2])
	if err != nil {
		t.Fatal(err)
	}
	ext := p.ExternalAttestations["pushgate-verdict"]
	eval := func(v map[string]any) error {
		return rpolicy.EvaluateRegoPolicy(fake{ext.PredicateType, v}, ext.RegoPolicies)
	}
	if err := eval(verdict()); err != nil {
		t.Fatalf("pinned verdict refused: %v", err)
	}
	upper := verdict()
	upper["repository"] = "github.com/TestifySec/Judge"
	if err := eval(upper); err != nil {
		t.Errorf("repository case should not matter: %v", err)
	}
	mut := map[string]func(map[string]any){
		"FAILED":        func(v map[string]any) { v["verificationResult"] = "FAILED" },
		"commit":        func(v map[string]any) { v["commit"] = strings.Repeat("a", 40) },
		"repository":    func(v map[string]any) { v["repository"] = "github.com/testifysec/judge-fork" },
		"repository_id": func(v map[string]any) { v["repository_id"] = "1" },
		"release": func(v map[string]any) {
			v["policy"].(map[string]any)["uri"] = "https://pushgate.dev/policy/evidence-assertions"
		},
		"digest": func(v map[string]any) {
			v["policy"].(map[string]any)["digest"] = map[string]any{"sha256": strings.Repeat("0", 64)}
		},
		"tenant":    func(v map[string]any) { v["tenant"] = "00000000-0000-0000-0000-000000000000" },
		"no policy": func(v map[string]any) { delete(v, "policy") },
	}
	for name, m := range mut {
		v := verdict()
		m(v)
		if err := eval(v); err == nil {
			t.Errorf("%s: changed verdict was admitted", name)
		}
	}
}

// TestPushgatePolicyShape pins what the engine relies on: the commit
// subject opt-in, the signer identity and issuer, and the roots it names.
func TestPushgatePolicyShape(t *testing.T) {
	tr := testTrust(t)
	p, err := PushgatePolicy(good, tr, PushgatePredicates[0])
	if err != nil {
		t.Fatal(err)
	}
	ext := p.ExternalAttestations["pushgate-verdict"]
	if ext.CommitSubject != PushgateCommitSubject || !ext.Required || ext.PredicateType != PushgatePredicates[0] {
		t.Errorf("external: %+v", ext)
	}
	if len(ext.Functionaries) != 1 {
		t.Fatalf("functionaries: %+v", ext.Functionaries)
	}
	cc := ext.Functionaries[0].CertConstraint
	if fmt.Sprint(cc.Emails) != "[judge-internal@testifysec.com]" || cc.Extensions.Issuer != tr.SignerIssuer || fmt.Sprint(cc.Roots) != "[platform-fulcio]" {
		t.Errorf("signer constraint: %+v", cc)
	}
	if _, ok := p.Roots["platform-fulcio"]; !ok {
		t.Error("no platform-fulcio root")
	}
	if _, ok := p.TimestampAuthorities["platform-tsa"]; !ok {
		t.Error("no platform-tsa timestamp authority")
	}
	if len(p.Steps) != 0 {
		t.Errorf("steps: %v", p.Steps)
	}
	if _, _, err := signEphemeral(p); err != nil {
		t.Fatal(err)
	}
}

// TestPushgateInputs refuses inputs that are not what they claim, which is
// also what keeps them from being spliced into the Rego.
func TestPushgateInputs(t *testing.T) {
	bad := map[string]func(*Pushgate){
		"short commit":     func(p *Pushgate) { p.Commit = "ef21157" },
		"quote in repo":    func(p *Pushgate) { p.Repository = `a"; true; "/b` },
		"repo no slash":    func(p *Pushgate) { p.Repository = "judge" },
		"repo id text":     func(p *Pushgate) { p.RepositoryID = "abc" },
		"release name":     func(p *Pushgate) { p.Release = "judge-local-ring" },
		"digest length":    func(p *Pushgate) { p.PolicyDigest = "d961" },
		"tenant not id":    func(p *Pushgate) { p.Tenant = "testifysec" },
		"commit uppercase": func(p *Pushgate) { p.Commit = strings.ToUpper(good.Commit) },
	}
	for name, m := range bad {
		p := good
		m(&p)
		if _, err := PushgatePolicy(p, testTrust(t), PushgatePredicates[0]); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	opt := good
	opt.PolicyDigest, opt.Tenant = "", ""
	if _, err := PushgatePolicy(opt, testTrust(t), PushgatePredicates[0]); err != nil {
		t.Errorf("digest and tenant are optional: %v", err)
	}
}

func TestVerifyCIPolicyInputs(t *testing.T) {
	ctx := context.Background()
	if err := VerifyCIPolicy(ctx, "nope", CIPolicy{}, testTrust(t), nil); err == nil {
		t.Error("bad commit accepted")
	}
	if err := VerifyCIPolicy(ctx, good.Commit, CIPolicy{}, testTrust(t), nil); err == nil || !strings.Contains(err.Error(), "unsigned") {
		t.Errorf("unsigned policy: %v", err)
	}
}

// TestDiscover reads the trust roots the way the gate does, and refuses
// anything that is not https.
func TestDiscover(t *testing.T) {
	root, tsa := testCA(t, "fulcio"), testCA(t, "tsa")
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/judge-configuration":
			json.NewEncoder(w).Encode(map[string]any{
				"archivista_url": srv.URL + "/archivista",
				"signing": map[string]any{
					"trust_bundle_pem":   string(pemOf(root)),
					"tsa_cert_chain_url": srv.URL + "/tsa",
					"fulcio_oidc_issuer": srv.URL + "/fulcio/oidc",
					"platform_signer":    map[string]string{"san": "judge-internal@testifysec.com", "issuer": srv.URL + "/fulcio/oidc"},
				},
			})
		case "/tsa":
			w.Write(pemOf(tsa))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	tr, err := Discover(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.Roots) != 1 || len(tr.TSA) != 1 || tr.SignerSAN != "judge-internal@testifysec.com" || tr.Archivista != srv.URL+"/archivista" {
		t.Errorf("trust: %+v", tr)
	}
	if _, err := Discover(context.Background(), srv.Client(), strings.Replace(srv.URL, "https", "http", 1)); err == nil {
		t.Error("http platform accepted")
	}
}
