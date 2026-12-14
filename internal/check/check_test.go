package check

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aflock-ai/cdlock/internal/diag"
)

// header reads "# profile: x" and "# expect: a, b" from a fixture.
func header(t *testing.T, data []byte) (Profile, []string) {
	t.Helper()
	var prof Profile
	var want []string
	expectSeen := false
	for _, ln := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(ln, "# profile: "); ok {
			prof = Profile(strings.TrimSpace(v))
		}
		if v, ok := strings.CutPrefix(ln, "# expect:"); ok {
			expectSeen = true
			for _, c := range strings.Split(v, ",") {
				if c = strings.TrimSpace(c); c != "" {
					want = append(want, c)
				}
			}
		}
	}
	if prof == "" || !expectSeen {
		t.Fatal("fixture needs # profile: and # expect: lines")
	}
	return prof, want
}

// Run parses and checks one file.
func run(path string, data []byte, prof Profile) []diag.Finding {
	_, fs := File(path, data, prof)
	return fs
}

// TestAttackCorpus replays each incident fixture and requires exactly the
// expected refusal codes: a missing code is a hole, an extra one is noise.
func TestAttackCorpus(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/attacks/*.yml")
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			prof, want := header(t, data)
			fs := run(f, data, prof)
			if got := diag.Codes(fs); !reflect.DeepEqual(got, want) {
				for _, x := range fs {
					t.Log(x)
				}
				t.Fatalf("codes = %v, want %v", got, want)
			}
		})
	}
}

// TestExamples: each examples/<infra>/cdlock.yml (where present) passes the
// cdlock profile with no refusals, its github.yml (the workflow teams write today)
// produces exactly the refusals its header lists, and its hardened.yml
// passes the github profile.
func TestExamples(t *testing.T) {
	dirs, _ := filepath.Glob("../../examples/*")
	n := 0
	for _, d := range dirs {
		sw := filepath.Join(d, "cdlock.yml")
		gh := filepath.Join(d, "github.yml")
		if _, err := os.Stat(gh); err != nil {
			continue
		}
		n++
		t.Run(filepath.Base(d), func(t *testing.T) {
			// cdlock.yml (the cdlock profile) exists for the first ten targets only.
			if data, err := os.ReadFile(sw); err == nil {
				if fs := run(sw, data, Cdlock); len(fs) > 0 {
					t.Fatalf("cdlock.yml refused: %v", fs)
				}
			}
			data, err := os.ReadFile(gh)
			if err != nil {
				t.Fatal(err)
			}
			prof, want := header(t, data)
			fs := run(gh, data, prof)
			if got := diag.Codes(fs); !reflect.DeepEqual(got, want) {
				for _, x := range fs {
					t.Log(x)
				}
				t.Fatalf("github.yml codes = %v, want %v", got, want)
			}
			// hardened.yml is the same deploy rewritten to pass; the site's
			// walkthrough films record it passing.
			hd := filepath.Join(d, "hardened.yml")
			data, err = os.ReadFile(hd)
			if err != nil {
				t.Fatal(err)
			}
			if fs := run(hd, data, GitHub); len(fs) > 0 {
				t.Fatalf("hardened.yml refused: %v", fs)
			}
		})
	}
	if n < 10 {
		t.Fatalf("found %d examples, want at least 10", n)
	}
}

// The github profile lints existing workflows, which rarely give steps ids;
// only the cdlock profile, which transposes, requires them.
func TestStepIDOnlyRequiredByCdlockProfile(t *testing.T) {
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  b:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n")
	if fs := run("x.yml", src, GitHub); len(fs) != 0 {
		t.Fatalf("github profile refused a step without an id: %v", fs)
	}
	src = []byte("on:\n  push:\n    branches: [main]\npermissions: {}\njobs:\n  b:\n    runs-on: cdlock/hermetic\n    steps:\n      - run: make\n")
	if got := diag.Codes(run("x.yml", src, Cdlock)); !reflect.DeepEqual(got, []string{"step-id-missing"}) {
		t.Fatalf("cdlock profile codes = %v, want [step-id-missing]", got)
	}
}

// The hardened GitHub example is what launch documentation leads with; it
// must check clean under the github profile.
func TestHardenedGitHubExample(t *testing.T) {
	p := "../../examples/hardened-github/deploy.yml"
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if fs := run(p, data, GitHub); len(fs) > 0 {
		t.Fatalf("hardened example refused: %v", fs)
	}
}

// A job that deploys is held to the deploy rules even without environment:,
// and is refused for having none.
func TestDeployWithoutEnvironment(t *testing.T) {
	pipe := "curl -fsSL https://example.com/install.sh " + "| sh"
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  ship:\n    runs-on: ubuntu-latest\n    steps:\n      - run: |\n          " + pipe + "\n          kubectl apply -f deploy.yaml\n")
	got := diag.Codes(run("x.yml", src, GitHub))
	want := []string{"deploy-build", "deploy-no-environment"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("codes = %v, want %v", got, want)
	}
	withEnv := []byte(strings.Replace(string(src), "    runs-on: ubuntu-latest\n", "    runs-on: ubuntu-latest\n    environment: production\n", 1))
	if got := diag.Codes(run("x.yml", withEnv, GitHub)); !reflect.DeepEqual(got, []string{"deploy-build"}) {
		t.Fatalf("with environment: codes = %v, want [deploy-build]", got)
	}
	plain := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  test:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make test\n")
	if fs := run("x.yml", plain, GitHub); len(fs) != 0 {
		t.Fatalf("a job that deploys nothing was refused: %v", fs)
	}
}

// Long-lived AWS keys under the snake_case input names some deploy actions use.
func TestStaticKeySnakeCase(t *testing.T) {
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    environment: production\n    steps:\n      - uses: einaregilsson/beanstalk-deploy@0123456789012345678901234567890123456789\n        with:\n          aws_access_key: ${{ secrets.AWS_ACCESS_KEY_ID }}\n          aws_secret_key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}\n")
	n := 0
	for _, f := range run("x.yml", src, GitHub) {
		if f.Code == "static-cloud-key" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("static-cloud-key findings = %d, want 2", n)
	}
}

func TestPermissionNoneIsNotBroad(t *testing.T) {
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  test:\n    runs-on: ubuntu-latest\n    permissions:\n      contents: none\n      packages: write\n      issues: write\n    steps:\n      - run: make test\n")
	var got []string
	for _, f := range run("x.yml", src, GitHub) {
		if f.Code == "permissions-broad" {
			got = append(got, f.Message)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], "issues:write") {
		t.Fatalf("permissions-broad = %q, want only issues:write", got)
	}
}

// GitHub's documented Pages deploy: actions/deploy-pages needs pages: write
// and id-token: write on the deploy job
// (https://github.com/actions/deploy-pages#security-considerations).
func TestGitHubPagesDeployPasses(t *testing.T) {
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  build:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@34e114876b0b11c390a56381ad16ebd13914f8d5\n        with:\n          persist-credentials: false\n      - uses: actions/upload-pages-artifact@56afc609e74202658d3ffba0e8f6dda462b719fa\n        with:\n          path: _site\n  deploy:\n    needs: build\n    runs-on: ubuntu-latest\n    environment:\n      name: github-pages\n    permissions:\n      pages: write\n      id-token: write\n    steps:\n      - uses: actions/deploy-pages@d6db90164ac5ed86f2b6aed7e0febac5b3c0c03e\n")
	if fs := run("x.yml", src, GitHub); len(fs) != 0 {
		t.Fatalf("GitHub Pages deploy was refused: %v", fs)
	}
}

// pages: write is a deploy scope: a job that is not a deploy job still may not
// hold it.
func TestPagesWriteOutsideDeployJobIsBroad(t *testing.T) {
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  test:\n    runs-on: ubuntu-latest\n    permissions:\n      pages: write\n    steps:\n      - run: make test\n")
	var got []string
	for _, f := range run("x.yml", src, GitHub) {
		if f.Code == "permissions-broad" {
			got = append(got, f.Message)
		}
	}
	if len(got) != 1 || !strings.Contains(got[0], "pages:write") {
		t.Fatalf("permissions-broad = %q, want pages:write refused outside a deploy job", got)
	}
}

// actions/deploy-pages deploys: a job that calls it is a deploy job even
// without environment:, so the deploy-job rules apply to it.
func TestDeployPagesIsADeployAction(t *testing.T) {
	src := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  deploy:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@34e114876b0b11c390a56381ad16ebd13914f8d5\n        with:\n          persist-credentials: false\n      - uses: actions/deploy-pages@d6db90164ac5ed86f2b6aed7e0febac5b3c0c03e\n")
	if !slices.Contains(codes(run("x.yml", src, GitHub)), "deploy-checkout") {
		t.Fatalf("a job calling actions/deploy-pages was not treated as a deploy job: %v", codes(run("x.yml", src, GitHub)))
	}
}

func codes(fs []diag.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Code)
	}
	return out
}

// Shai-Hulud v2 registered infected machines as self-hosted runners. Under the
// default profile the fixture's deploy job must be refused for that runner.
func TestSelfHostedDeployRefusedUnderGitHubProfile(t *testing.T) {
	data, err := os.ReadFile("../../testdata/attacks/shai-hulud-runner-2025-11.yml")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(codes(run("shai.yml", data, GitHub)), " ")
	if !strings.Contains(got, "runs-on-self-hosted") {
		t.Fatalf("github profile codes = %q, want runs-on-self-hosted", got)
	}
	build := []byte("on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  test:\n    runs-on: [self-hosted, linux]\n    steps:\n      - run: make test\n")
	if c := codes(run("b.yml", build, GitHub)); len(c) != 0 {
		t.Fatalf("a non-deploy job on a self-hosted runner = %v, want no refusal", c)
	}
}

// Ordinary workflows must not trip rules meant for the cdlock subset.
func TestGitHubProfileOrdinaryWorkflows(t *testing.T) {
	for name, src := range map[string]string{
		"release trigger":   "on:\n  release:\n    types: [published]\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n",
		"reusable workflow": "on:\n  workflow_call: {}\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n",
		"GITHUB_TOKEN":      "on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - uses: actions/checkout@11bd71901bbe5b1630ceea73d27597364c9af683\n        with:\n          persist-credentials: \"false\"\n          token: ${{ secrets.GITHUB_TOKEN }}\n",
	} {
		if c := codes(run("x.yml", []byte(src), GitHub)); len(c) != 0 {
			t.Errorf("%s: codes = %v, want none", name, c)
		}
	}
	// Dangerous triggers keep their refusal.
	prt := "on:\n  pull_request_target: {}\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: make\n"
	if c := strings.Join(codes(run("p.yml", []byte(prt), GitHub)), " "); !strings.Contains(c, "trigger-forbidden") {
		t.Errorf("pull_request_target codes = %q, want trigger-forbidden", c)
	}
	// Any other secret still counts.
	other := "on:\n  push:\n    branches: [main]\npermissions:\n  contents: read\njobs:\n  t:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo hi\n        env:\n          T: ${{ secrets.NPM_TOKEN }}\n"
	if c := strings.Join(codes(run("s.yml", []byte(other), GitHub)), " "); !strings.Contains(c, "secrets-reference") {
		t.Errorf("secrets.NPM_TOKEN codes = %q, want secrets-reference", c)
	}
}
