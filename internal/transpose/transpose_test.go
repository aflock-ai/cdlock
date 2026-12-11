package transpose

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aflock-ai/rookery/attestation"
	"github.com/aflock-ai/rookery/attestation/policy"
	"github.com/invopop/jsonschema"

	"github.com/aflock-ai/pullgate/internal/check"
	"github.com/aflock-ai/pullgate/internal/workflow"
)

var opts = Options{Expires: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)}

// corpus is every workflow that must pass the pullgate profile cleanly.
func corpus(t *testing.T) []string {
	t.Helper()
	a, _ := filepath.Glob("../../testdata/valid/*.yml")
	b, _ := filepath.Glob("../../examples/*/pullgate.yml")
	if len(a) == 0 {
		t.Fatal("no valid fixtures")
	}
	return append(a, b...)
}

func load(t *testing.T, path string) *workflow.Workflow {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w, fs := workflow.Parse(path, data)
	if w != nil {
		fs = append(fs, check.Workflow(w, check.Pullgate)...)
	}
	if len(fs) > 0 {
		t.Fatalf("%s is not clean: %v", path, fs)
	}
	return w
}

func toJSON(t *testing.T, p *policy.Policy) []byte {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestRoundTrip: Emit(FromPolicy(ToPolicy(w))) == Emit(w), through the policy's
// JSON encoding so base64 modules and doc fields survive the real wire form.
func TestRoundTrip(t *testing.T) {
	for _, f := range corpus(t) {
		t.Run(f, func(t *testing.T) {
			w := load(t, f)
			p, err := ToPolicy(w, opts)
			if err != nil {
				t.Fatal(err)
			}
			var back policy.Policy
			if err := json.Unmarshal(toJSON(t, p), &back); err != nil {
				t.Fatal(err)
			}
			w2, err := FromPolicy(&back)
			if err != nil {
				t.Fatal(err)
			}
			want, got := workflow.Emit(w), workflow.Emit(w2)
			if !bytes.Equal(want, got) {
				t.Fatalf("round trip differs\n--- want\n%s\n--- got\n%s", want, got)
			}
			// And the other direction is a fixed point.
			p2, err := ToPolicy(w2, opts)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(toJSON(t, p), toJSON(t, p2)) {
				t.Fatal("ToPolicy(FromPolicy(p)) != p")
			}
		})
	}
}

func TestDeterministic(t *testing.T) {
	w := load(t, "../../testdata/valid/full.yml")
	a, _ := ToPolicy(w, opts)
	b, _ := ToPolicy(w, opts)
	if !bytes.Equal(toJSON(t, a), toJSON(t, b)) {
		t.Fatal("ToPolicy is not deterministic")
	}
}

// fake is an attestor whose JSON is the predicate the Rego reads.
type fake struct {
	typ  string
	Body map[string]any
}

func (f fake) Name() string                              { return "fake" }
func (f fake) Type() string                              { return f.typ }
func (f fake) RunType() attestation.RunType              { return attestation.ExecuteRunType }
func (f fake) Attest(*attestation.AttestationContext) error { return nil }
func (f fake) Schema() *jsonschema.Schema                { return nil }
func (f fake) MarshalJSON() ([]byte, error)              { return json.Marshal(f.Body) }

func eval(t *testing.T, ps policy.Step, body map[string]any) error {
	t.Helper()
	a := ps.Attestations[0]
	return policy.EvaluateRegoPolicy(fake{a.Type, body}, a.RegoPolicies)
}

// TestRegoAgainstEngine runs each generated module through rookery's own Rego
// evaluator: the pinned evidence passes, any change to it is denied.
func TestRegoAgainstEngine(t *testing.T) {
	w := load(t, "../../testdata/valid/full.yml")
	p, err := ToPolicy(w, opts)
	if err != nil {
		t.Fatal(err)
	}
	test := p.Steps["build.test"]
	argv, _ := Argv("", "go test ./...\ngo vet ./...\n")
	ok := map[string]any{"cmd": argv, "exitcode": 0}
	if err := eval(t, test, ok); err != nil {
		t.Fatalf("pinned argv denied: %v", err)
	}
	for name, body := range map[string]map[string]any{
		"extra arg":   {"cmd": append(append([]string{}, argv...), "x"), "exitcode": 0},
		"other shell": {"cmd": []string{"sh", "-c", "go test ./..."}, "exitcode": 0},
		"failed":      {"cmd": argv, "exitcode": 1},
		"no cmd":      {"exitcode": 0},
	} {
		if eval(t, test, body) == nil {
			t.Errorf("run step admitted %s", name)
		}
	}

	co := p.Steps["build.checkout"]
	ref := "actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683"
	if err := eval(t, co, map[string]any{"actionref": ref, "exitcode": 0}); err != nil {
		t.Fatalf("pinned action denied: %v", err)
	}
	if eval(t, co, map[string]any{"actionref": "actions/checkout@v4", "exitcode": 0}) == nil {
		t.Error("action step admitted a tag ref")
	}

	pr := p.Steps["deploy.promote"]
	with := map[string]any{"manifests": "manifests", "target": "prod-us-east-1/api"}
	if err := eval(t, pr, map[string]any{"verb": "k8s-promote", "with": with, "result": "ok"}); err != nil {
		t.Fatalf("pinned verb denied: %v", err)
	}
	bad := map[string]any{"manifests": "manifests", "target": "prod-eu-west-1/api"}
	if eval(t, pr, map[string]any{"verb": "k8s-promote", "with": bad, "result": "ok"}) == nil {
		t.Error("verb step admitted a different target")
	}

	ap := p.Steps["deploy.approve"]
	if err := eval(t, ap, map[string]any{"environment": "production"}); err != nil {
		t.Fatalf("approve denied: %v", err)
	}
	if eval(t, ap, map[string]any{"environment": "staging"}) == nil {
		t.Error("approve admitted another environment's intent")
	}
	if got := ap.Functionaries[0].CertConstraint.URIs[0]; got != ApproverPlaceholder("platform.testifysec.com", "production") {
		t.Errorf("approver functionary = %s", got)
	}
	if got := p.Steps["deploy.promote"].ArtifactsFrom; len(got) != 2 {
		t.Errorf("deploy artifactsFrom = %v, want the two producing steps", got)
	}
}

// TestForeignStep: a hand-written step becomes a verify step.
func TestForeignStep(t *testing.T) {
	p := &policy.Policy{Steps: map[string]policy.Step{"code-review": {Name: "code-review"}}}
	w, err := FromPolicy(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Jobs) != 1 || w.Jobs[0].Steps[0].With["policy-step"] != "code-review" {
		t.Fatalf("foreign step not mapped to verify: %s", workflow.Emit(w))
	}
}
