// Command cdlock checks deploy workflows against the cdlock subset of
// GitHub Actions, transposes them to rookery policies and back, and refuses
// changes that widen a signed policy.
package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aflock-ai/cdlock/internal/check"
	"github.com/aflock-ai/cdlock/internal/diag"
	"github.com/aflock-ai/cdlock/internal/ocidigest"
	policy "github.com/aflock-ai/cdlock/internal/policyjson"
	"github.com/aflock-ai/cdlock/internal/refine"
	"github.com/aflock-ai/cdlock/internal/transpose"
	"github.com/aflock-ai/cdlock/internal/trust"
	"github.com/aflock-ai/cdlock/internal/workflow"
)

var version = "dev"

const usage = `cdlock: secure-by-default deploy workflows in GitHub Actions syntax

  cdlock check [-profile github|cdlock] [-format text|json|github] [-report FILE] PATH...
  cdlock transpose -to policy -expires RFC3339 [-trust-domain TD] [-approvers ENV=URI,URI]... [-threshold N] [-trust FILE] WORKFLOW
  cdlock transpose -to workflow POLICY
  cdlock refine -policy SIGNED [-format text|json] WORKFLOW
  cdlock digest IMAGE.tar
  cdlock trust [-environment NAME] [-repo OWNER/NAME [-owner-id ID -repo-id ID]] [-skip-non-trust] [-format text|json] ROLE.json...   (AWS role trust policy or get-role output)
  cdlock trust generate -repo OWNER/NAME [-owner-id ID -repo-id ID] -environment NAME -account ID [-format json|terraform|cloudformation]
  cdlock version

Exit status: 0 clean, 1 refused, 2 usage or I/O error.
`

type exit int

func main() {
	os.Exit(int(run(os.Args[1:], os.Stdout, os.Stderr)))
}

func run(args []string, stdout, stderr io.Writer) exit {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var err error
	code := exit(0)
	switch args[0] {
	case "check":
		code, err = cmdCheck(args[1:], stdout)
	case "transpose":
		code, err = cmdTranspose(args[1:], stdout)
	case "refine":
		code, err = cmdRefine(args[1:], stdout, stderr)
	case "digest":
		code, err = cmdDigest(args[1:], stdout)
	case "trust":
		code, err = cmdTrust(args[1:], stdout)
	case "version":
		fmt.Fprintln(stdout, version)
	case "-h", "--help", "help":
		fmt.Fprint(stdout, usage)
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}
	if err != nil {
		fmt.Fprintln(stderr, "cdlock:", err)
		return 2
	}
	return code
}

// files expands directories to the .yml and .yaml files directly inside them.
func files(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			out = append(out, p)
			continue
		}
		for _, pat := range []string{"*.yml", "*.yaml"} {
			m, _ := filepath.Glob(filepath.Join(p, pat))
			out = append(out, m...)
		}
	}
	sort.Strings(out)
	return out, nil
}

// maxWorkflow caps a workflow file; real ones are a few KiB.
const maxWorkflow = 1 << 20

func load(path string, prof check.Profile) (*workflow.Workflow, []diag.Finding, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxWorkflow+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxWorkflow {
		return nil, []diag.Finding{{Code: "yaml-too-large", Message: "workflow files are capped at 1 MiB", File: path, Line: 1}}, nil
	}
	w, fs := check.File(path, data, prof)
	return w, fs, nil
}

type report struct {
	Version  string         `json:"version"`
	Profile  string         `json:"profile"`
	Files    []string       `json:"files"`
	Findings []diag.Finding `json:"findings"`
	Refused  bool           `json:"refused"`
}

func cmdCheck(args []string, stdout io.Writer) (exit, error) {
	fl := flag.NewFlagSet("check", flag.ContinueOnError)
	profile := fl.String("profile", "github", "rule set: github (default) or cdlock, the stricter subset transpose reads")
	format := fl.String("format", "text", "text, json or github (workflow annotations)")
	reportPath := fl.String("report", "", "also write the JSON report here")
	if err := fl.Parse(args); err != nil {
		return 2, err
	}
	prof := check.Profile(*profile)
	if prof != check.Cdlock && prof != check.GitHub {
		return 2, fmt.Errorf("unknown profile %q", *profile)
	}
	if fl.NArg() == 0 {
		return 2, errors.New("check needs at least one path")
	}
	paths, err := files(fl.Args())
	if err != nil {
		return 2, err
	}
	if len(paths) == 0 {
		return 2, errors.New("no .yml or .yaml files found")
	}
	r := report{Version: version, Profile: string(prof), Files: paths, Findings: []diag.Finding{}}
	for _, p := range paths {
		_, fs, err := load(p, prof)
		if err != nil {
			return 2, err
		}
		r.Findings = append(r.Findings, fs...)
	}
	r.Refused = len(r.Findings) > 0
	if *reportPath != "" {
		b, _ := json.MarshalIndent(r, "", "  ")
		if err := os.WriteFile(*reportPath, append(b, '\n'), 0o644); err != nil {
			return 2, err
		}
	}
	switch *format {
	case "json":
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Fprintln(stdout, string(b))
	case "github":
		for _, f := range r.Findings {
			fmt.Fprintf(stdout, "::error file=%s,line=%d,title=%s::%s\n", prop(f.File), f.Line, prop("cdlock "+f.Code), data(f.Message))
		}
		fmt.Fprintf(stdout, "cdlock: %d file(s), %d refusal(s)\n", len(paths), len(r.Findings))
	case "text":
		for _, f := range r.Findings {
			fmt.Fprintln(stdout, f)
		}
		fmt.Fprintf(stdout, "%d file(s), %d refusal(s)\n", len(paths), len(r.Findings))
	default:
		return 2, fmt.Errorf("unknown format %q", *format)
	}
	if r.Refused {
		return 1, nil
	}
	return 0, nil
}

// Workflow-command escaping (GitHub's toolkit rules).
func data(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

func prop(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ";") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func cmdTranspose(args []string, stdout io.Writer) (exit, error) {
	fl := flag.NewFlagSet("transpose", flag.ContinueOnError)
	to := fl.String("to", "", "policy or workflow")
	expires := fl.String("expires", "", "policy expiry, RFC 3339 (required for -to policy)")
	td := fl.String("trust-domain", "platform.testifysec.com", "SPIFFE trust domain of runner and approver identities")
	threshold := fl.Int("threshold", 2, "approvals each deploy intent needs")
	trust := fl.String("trust", "", "JSON file with roots and timestampauthorities to copy in")
	var approvers multi
	fl.Var(&approvers, "approvers", "ENV=URI,URI: who may approve deploys to ENV (repeatable)")
	if err := fl.Parse(args); err != nil {
		return 2, err
	}
	if fl.NArg() != 1 {
		return 2, errors.New("transpose takes exactly one file")
	}
	in := fl.Arg(0)
	switch *to {
	case "policy":
		exp, err := time.Parse(time.RFC3339, *expires)
		if err != nil {
			return 2, fmt.Errorf("-expires: %w", err)
		}
		w, fs, err := load(in, check.Cdlock)
		if err != nil {
			return 2, err
		}
		if len(fs) > 0 {
			for _, f := range fs {
				fmt.Fprintln(os.Stderr, f)
			}
			return 1, nil
		}
		o := transpose.Options{Expires: exp, TrustDomain: *td, Threshold: *threshold, Approvers: map[string][]string{}}
		for _, a := range approvers {
			env, list, ok := strings.Cut(a, "=")
			if !ok || env == "" || list == "" {
				return 2, fmt.Errorf("-approvers %q: want ENV=URI,URI", a)
			}
			o.Approvers[env] = append(o.Approvers[env], strings.Split(list, ",")...)
		}
		if *trust != "" {
			b, err := os.ReadFile(*trust)
			if err != nil {
				return 2, err
			}
			var t struct {
				Roots map[string]policy.Root `json:"roots"`
				TSAs  map[string]policy.Root `json:"timestampauthorities"`
			}
			if err := json.Unmarshal(b, &t); err != nil {
				return 2, fmt.Errorf("-trust: %w", err)
			}
			o.Roots, o.TSAs = t.Roots, t.TSAs
		}
		p, err := transpose.ToPolicy(w, o)
		if err != nil {
			return 2, err
		}
		if *trust == "" {
			fmt.Fprintln(os.Stderr, "cdlock: no -trust file: the policy's root and TSA certificates are empty placeholders; fill them before signing, or nothing will verify")
		}
		b, _ := json.MarshalIndent(p, "", "  ")
		fmt.Fprintln(stdout, string(b))
	case "workflow":
		p, err := loadPolicy(in, io.Discard)
		if err != nil {
			return 2, err
		}
		w, err := transpose.FromPolicy(p)
		if err != nil {
			return 2, err
		}
		stdout.Write(workflow.Emit(w))
	default:
		return 2, errors.New("-to must be policy or workflow")
	}
	return 0, nil
}

// loadPolicy reads a policy as plain JSON or inside a DSSE envelope. It does
// not verify the envelope's signature; cilock verify does that.
func loadPolicy(path string, stderr io.Writer) (*policy.Policy, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var env struct {
		PayloadType string `json:"payloadType"`
		Payload     string `json:"payload"`
	}
	if json.Unmarshal(b, &env) == nil && env.Payload != "" {
		dec, err := base64.StdEncoding.DecodeString(env.Payload)
		if err != nil {
			return nil, fmt.Errorf("%s: envelope payload: %w", path, err)
		}
		fmt.Fprintf(stderr, "cdlock: read the policy out of a DSSE envelope without checking its signature; verify it with cilock before trusting this result\n")
		b = dec
	}
	var p policy.Policy
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &p, nil
}

func cmdRefine(args []string, stdout, stderr io.Writer) (exit, error) {
	fl := flag.NewFlagSet("refine", flag.ContinueOnError)
	signedPath := fl.String("policy", "", "the signed policy (JSON or DSSE envelope)")
	format := fl.String("format", "text", "text or json")
	td := fl.String("trust-domain", "platform.testifysec.com", "SPIFFE trust domain")
	if err := fl.Parse(args); err != nil {
		return 2, err
	}
	if *signedPath == "" || fl.NArg() != 1 {
		return 2, errors.New("refine needs -policy SIGNED and one workflow")
	}
	signed, err := loadPolicy(*signedPath, stderr)
	if err != nil {
		return 2, err
	}
	w, fs, err := load(fl.Arg(0), check.Cdlock)
	if err != nil {
		return 2, err
	}
	if len(fs) > 0 {
		for _, f := range fs {
			fmt.Fprintln(stdout, f)
		}
		return 1, nil
	}
	proposed, err := transpose.ToPolicy(w, transpose.Options{Expires: signed.Expires, TrustDomain: *td})
	if err != nil {
		return 2, err
	}
	cs := refine.Compare(proposed, signed)
	if *format == "json" {
		b, _ := json.MarshalIndent(map[string]any{"changes": cs, "refused": refine.Refused(cs)}, "", "  ")
		fmt.Fprintln(stdout, string(b))
	} else {
		if refine.Refused(cs) {
			fmt.Fprintf(stdout, "policy-widening: %s\n", fl.Arg(0))
		} else {
			fmt.Fprintf(stdout, "refines the signed policy: %s\n", fl.Arg(0))
		}
		for _, c := range cs {
			fmt.Fprintln(stdout, c)
		}
		if refine.Refused(cs) {
			fmt.Fprintln(stdout, "Re-sign required: the signed policy must grant these before this workflow runs.")
		}
	}
	if refine.Refused(cs) {
		return 1, nil
	}
	return 0, nil
}

// cmdDigest prints the registry digest of an OCI layout tarball: the value
// that ends up in repo@sha256:... and that the in-cluster verifier checks.
func cmdDigest(args []string, stdout io.Writer) (exit, error) {
	if len(args) != 1 {
		return 2, errors.New("digest takes one OCI layout tarball")
	}
	f, err := os.Open(args[0])
	if err != nil {
		return 2, err
	}
	defer f.Close()
	d, err := ocidigest.FromTar(f)
	if err != nil {
		return 1, fmt.Errorf("%s: %w", args[0], err)
	}
	fmt.Fprintln(stdout, d)
	return 0, nil
}

// cmdTrust lints AWS role trust policies that GitHub Actions assume with OIDC.
func cmdTrust(args []string, stdout io.Writer) (exit, error) {
	if len(args) > 0 && args[0] == "generate" {
		return cmdTrustGenerate(args[1:], stdout)
	}
	fl := flag.NewFlagSet("trust", flag.ContinueOnError)
	env := fl.String("environment", "", "the GitHub environment the role is for")
	repo := fl.String("repo", "", "OWNER/NAME whose jobs may assume the role")
	ownerID := fl.String("owner-id", "", "numeric owner id; an immutable subject (OWNER@ID/NAME@ID) must carry it")
	repoID := fl.String("repo-id", "", "numeric repository id; an immutable subject must carry it")
	skip := fl.Bool("skip-non-trust", false, "skip files with no Principal (permission policies) instead of refusing them")
	format := fl.String("format", "text", "text or json")
	if err := fl.Parse(args); err != nil {
		return 2, err
	}
	if fl.NArg() == 0 {
		return 2, errors.New("trust needs at least one trust policy file")
	}
	var all []diag.Finding
	checked := 0
	for _, p := range fl.Args() {
		b, err := os.ReadFile(p)
		if err != nil {
			return 2, err
		}
		if *skip && !trust.IsTrustPolicy(b) {
			if *format != "json" {
				fmt.Fprintf(stdout, "%s: skipped: no Principal, so not a trust policy\n", p)
			}
			continue
		}
		checked++
		fs, err := trust.CheckAWS(p, b, trust.Options{Environment: *env, Repo: *repo, OwnerID: *ownerID, RepoID: *repoID})
		if err != nil {
			return 2, err
		}
		all = append(all, fs...)
	}
	if *format == "json" {
		b, _ := json.MarshalIndent(map[string]any{"findings": all, "refused": len(all) > 0}, "", "  ")
		fmt.Fprintln(stdout, string(b))
	} else {
		for _, f := range all {
			fmt.Fprintln(stdout, f)
		}
		fmt.Fprintf(stdout, "%d polic(ies), %d refusal(s)\n", checked, len(all))
	}
	if checked == 0 {
		return 2, errors.New("no trust policy among the files given")
	}
	if len(all) > 0 {
		return 1, nil
	}
	return 0, nil
}

// cmdTrustGenerate writes the trust policy a deploy role should have.
func cmdTrustGenerate(args []string, stdout io.Writer) (exit, error) {
	fl := flag.NewFlagSet("trust generate", flag.ContinueOnError)
	repo := fl.String("repo", "", "OWNER/NAME of the repository that deploys")
	ownerID := fl.String("owner-id", "", "numeric owner id, for repositories with immutable OIDC subjects (created after 2026-07-15 or opted in)")
	repoID := fl.String("repo-id", "", "numeric repository id, with -owner-id")
	env := fl.String("environment", "", "the GitHub environment of the deploy job")
	account := fl.String("account", "", "12-digit AWS account id holding the GitHub OIDC provider")
	format := fl.String("format", "json", "json, terraform or cloudformation")
	if err := fl.Parse(args); err != nil {
		return 2, err
	}
	g := trust.Generate{Repo: *repo, Environment: *env, Account: *account, OwnerID: *ownerID, RepoID: *repoID}
	var out []byte
	var err error
	switch *format {
	case "json":
		out, err = g.JSON()
	case "terraform":
		out, err = g.Terraform()
	case "cloudformation":
		out, err = g.CloudFormation()
	default:
		return 2, fmt.Errorf("unknown format %q", *format)
	}
	if err != nil {
		return 2, err
	}
	stdout.Write(out)
	return 0, nil
}
