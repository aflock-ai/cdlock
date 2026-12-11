package check

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aflock-ai/cdlock/internal/diag"
	"github.com/aflock-ai/cdlock/internal/workflow"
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
	w, fs := workflow.Parse(path, data)
	if w != nil {
		fs = append(fs, Workflow(w, prof)...)
	}
	diag.Sort(fs)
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
