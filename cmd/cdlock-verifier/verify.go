package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/aflock-ai/cdlock/internal/admit"
	"github.com/aflock-ai/cdlock/internal/rookeryverify"
)

var (
	digestArgRe = regexp.MustCompile(`(?:^|@)sha256:([0-9a-f]{64})$`)
	commitArgRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// parseDigest accepts sha256:<hex> or repo@sha256:<hex> and returns the hex.
func parseDigest(s string) (string, error) {
	m := digestArgRe.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("%q is not sha256:<64 hex> or repo@sha256:<64 hex>; tags are not verified", s)
	}
	return m[1], nil
}

// discoverArchivista reads the platform's discovery document, the same one
// cilock uses, and returns its Archivista URL. Both must be https.
func discoverArchivista(ctx context.Context, hc *http.Client, platform string) (string, error) {
	if !strings.HasPrefix(platform, "https://") {
		return "", fmt.Errorf("platform URL %q must be https", platform)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(platform, "/")+"/.well-known/judge-configuration", nil)
	if err != nil {
		return "", err
	}
	res, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("discovery returned %s", res.Status)
	}
	var d struct {
		Archivista string `json:"archivista_url"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&d); err != nil {
		return "", fmt.Errorf("discovery document: %w", err)
	}
	if !strings.HasPrefix(d.Archivista, "https://") {
		return "", fmt.Errorf("discovery gave archivista_url %q, not https", d.Archivista)
	}
	return d.Archivista, nil
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// runVerify checks one artifact digest against a signed policy and exits.
// It is the GitHub Action's verify mode: the first step of a deploy job.
func runVerify(args []string) int {
	fl := flag.NewFlagSet("verify", flag.ContinueOnError)
	policy := fl.String("policy", "", "signed policy (DSSE envelope)")
	digest := fl.String("digest", "", "artifact digest: sha256:<hex> or repo@sha256:<hex>")
	platform := fl.String("platform-url", "https://platform.testifysec.com", "platform whose discovery document names Archivista")
	archivista := fl.String("archivista", "", "Archivista URL; overrides discovery")
	commit := fl.String("commit", "", "40-hex commit the artifact was built from; seeds steps linked by commit (build, scans, tests) and binds every collection to it")
	var keys multi
	fl.Var(&keys, "policy-key", "PEM public key the policy must be signed with (repeatable)")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	fail := func(code int, format string, a ...any) int {
		msg := fmt.Sprintf(format, a...)
		fmt.Printf("::error title=cdlock verify::%s\n", strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(msg))
		fmt.Fprintln(os.Stderr, "cdlock verify:", msg)
		return code
	}
	if *policy == "" || len(keys) == 0 || *digest == "" {
		return fail(2, "verify needs -policy, at least one -policy-key, and -digest")
	}
	hex, err := parseDigest(*digest)
	if err != nil {
		return fail(2, "%v", err)
	}
	if *commit != "" && !commitArgRe.MatchString(*commit) {
		return fail(2, "commit %q is not a 40-hex commit id", *commit)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	url := *archivista
	if url == "" {
		url, err = discoverArchivista(ctx, &http.Client{Timeout: 15 * time.Second}, *platform)
		if err != nil {
			return fail(2, "finding Archivista: %v", err)
		}
	}
	cfg := admit.Config{
		Policies:           map[string]string{"deploy": *policy},
		PolicyKeys:         keys,
		Archivista:         url,
		ArchivistaTokenEnv: "CDLOCK_ARCHIVISTA_TOKEN",
	}
	v, err := rookeryverify.New(cfg, nil)
	if err != nil {
		return fail(2, "loading the policy: %v", err)
	}
	verify := func() error {
		if *commit == "" {
			return v.Verify(ctx, "deploy", hex) // finds the commit from the image's push collection
		}
		return v.VerifyCommit(ctx, "deploy", hex, *commit)
	}
	if err := verify(); err != nil {
		return fail(1, "sha256:%s does not satisfy the signed policy: %v", hex, err)
	}
	fmt.Printf("cdlock verify: sha256:%s satisfies the signed policy\n", hex)
	return 0
}
