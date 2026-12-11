package transpose

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Attestation types the generated policy requires.
const (
	CommandRunV02   = "https://aflock.ai/attestations/command-run/v0.2"
	GitHubActionV02 = "https://aflock.ai/attestations/github-action/v0.2"
	// VerbV01 and IntentV01 are new predicate types the pullgate runner emits;
	// docs/attestations.md specifies them.
	VerbV01   = "https://aflock.ai/attestations/pullgate-verb/v0.1"
	IntentV01 = "https://aflock.ai/attestations/deploy-intent/v0.1"
)

// Module names. FromPolicy recognises a step by these.
const (
	modRun     = "pullgate-run"
	modAction  = "pullgate-action"
	modVerb    = "pullgate-verb"
	modApprove = "pullgate-approve"
)

var pkgRe = regexp.MustCompile(`[^a-z0-9_]`)

func pkgName(step string) string {
	return "pullgate_" + pkgRe.ReplaceAllString(strings.ToLower(step), "_")
}

// lit renders v as a one-line JSON literal, which Rego reads as the same value.
func lit(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}

// runModule pins the whole argv in the shape rookery's pinned-argv recogniser
// reads (judge docs/design/custom-policy-refusal-remedy.md section 3a): one
// deny rule compares input.cmd with a constant list, the others cannot tell
// one command from another.
func runModule(step string, argv []string) []byte {
	return []byte(fmt.Sprintf(`package %s

expected := %s

readable_cmd { is_array(input.cmd) }

readable_exit { is_number(input.exitcode) }

deny[msg] {
	not readable_cmd
	msg := "unreadable evidence: command-run has no cmd argv"
}

deny[msg] {
	readable_cmd
	input.cmd != expected
	msg := sprintf("ran %%v, the step requires %%v", [input.cmd, expected])
}

deny[msg] {
	not readable_exit
	msg := "unreadable evidence: command-run has no numeric exitcode"
}

deny[msg] {
	readable_exit
	input.exitcode != 0
	msg := sprintf("command exited %%v, not 0", [input.exitcode])
}
`, pkgName(step), lit(argv)))
}

func actionModule(step, ref string) []byte {
	return []byte(fmt.Sprintf(`package %s

expected := %s

readable_ref { is_string(input.actionref) }

readable_exit { is_number(input.exitcode) }

deny[msg] {
	not readable_ref
	msg := "unreadable evidence: github-action has no actionref"
}

deny[msg] {
	readable_ref
	input.actionref != expected
	msg := sprintf("ran %%v, the step requires %%v", [input.actionref, expected])
}

deny[msg] {
	not readable_exit
	msg := "unreadable evidence: github-action has no numeric exitcode"
}

deny[msg] {
	readable_exit
	input.exitcode != 0
	msg := sprintf("action exited %%v, not 0", [input.exitcode])
}
`, pkgName(step), lit(ref)))
}

// verbSpec is what a verb step pins: the verb and its with: as written.
type verbSpec struct {
	Verb string            `json:"verb"`
	With map[string]string `json:"with"`
}

func verbModule(step string, v verbSpec) []byte {
	if v.With == nil {
		v.With = map[string]string{}
	}
	return []byte(fmt.Sprintf(`package %s

expected := %s

readable { is_string(input.verb); is_object(input.with) }

deny[msg] {
	not readable
	msg := "unreadable evidence: pullgate-verb has no verb or with"
}

deny[msg] {
	readable
	input.verb != expected.verb
	msg := sprintf("ran verb %%v, the step requires %%v", [input.verb, expected.verb])
}

deny[msg] {
	readable
	input.with != expected.with
	msg := sprintf("verb inputs %%v, the step requires %%v", [input.with, expected.with])
}

deny[msg] {
	input.result != "ok"
	msg := sprintf("verb result %%v, not ok", [input.result])
}
`, pkgName(step), lit(v)))
}

func approveModule(step, env string) []byte {
	return []byte(fmt.Sprintf(`package %s

expected := %s

deny[msg] {
	input.environment != expected
	msg := sprintf("intent is for environment %%v, the step requires %%v", [input.environment, expected])
}
`, pkgName(step), lit(env)))
}

var expectedRe = regexp.MustCompile(`(?m)^expected := (.+)$`)

// expectedOf extracts and decodes the expected constant of a generated module.
func expectedOf(module []byte, into any) error {
	m := expectedRe.FindSubmatch(module)
	if m == nil {
		return fmt.Errorf("module has no expected constant")
	}
	return json.Unmarshal(m[1], into)
}

// Argv returns the argv a run step executes under shell.
func Argv(shell, script string) ([]string, error) {
	switch shell {
	case "", "bash":
		return []string{"bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script}, nil
	case "sh":
		return []string{"sh", "-e", "-c", script}, nil
	}
	return nil, fmt.Errorf("shell %q is not supported; use bash or sh", shell)
}

// scriptOf inverts Argv.
func scriptOf(argv []string) (shell, script string, ok bool) {
	n := len(argv)
	if n == 7 && argv[0] == "bash" && strings.Join(argv[1:6], " ") == "--noprofile --norc -eo pipefail -c" {
		return "", argv[6], true
	}
	if n == 4 && argv[0] == "sh" && argv[1] == "-e" && argv[2] == "-c" {
		return "sh", argv[3], true
	}
	return "", "", false
}
