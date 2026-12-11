// Package trust lints cloud trust policies that let GitHub Actions assume a
// deploy role through OIDC. A stolen workflow token is only as limited as
// the role's trust policy, and the common mistakes are a missing or
// wildcard subject and a missing audience.
//
// v0.1 reads AWS IAM role trust policies: a policy document, or the output
// of `aws iam get-role`.
package trust

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/aflock-ai/cdlock/internal/diag"
)

const issuer = "token.actions.githubusercontent.com"

// Options narrow what a deploy role must pin.
type Options struct {
	// Environment, when set, is the GitHub environment the role is for; the
	// subject must name exactly it.
	Environment string
}

// CheckAWS lints one AWS trust policy.
func CheckAWS(file string, data []byte, o Options) ([]diag.Finding, error) {
	doc, err := policyDoc(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	var fs []diag.Finding
	refuse := func(code, format string, a ...any) {
		fs = append(fs, diag.Finding{Code: code, Message: fmt.Sprintf(format, a...), File: file, Line: 1})
	}
	found := false
	for i, st := range list(doc["Statement"]) {
		m, ok := st.(map[string]any)
		if !ok || m["Effect"] != "Allow" || !hasString(m["Action"], "sts:AssumeRoleWithWebIdentity") || !federatedGitHub(m["Principal"]) {
			continue
		}
		found = true
		aud, sub := conditionValues(m["Condition"])
		where := fmt.Sprintf("statement %d", i+1)
		if !exactly(aud, "sts.amazonaws.com") {
			refuse("trust-aud-missing", "%s: require %s:aud to equal sts.amazonaws.com", where, issuer)
		}
		if len(sub) == 0 {
			refuse("trust-sub-missing", "%s: no %s:sub condition, so any repository on GitHub can assume this role", where, issuer)
			continue
		}
		wild, noEnv := false, false
		for _, v := range sub {
			if v.like && strings.ContainsAny(v.value, "*?") {
				wild = true
			}
			if !pinsEnvironment(v.value, o.Environment) {
				noEnv = true
			}
		}
		if wild {
			refuse("trust-sub-wildcard", "%s: a wildcard subject lets other repositories, branches or pull requests assume this role", where)
		}
		if noEnv {
			want := "a GitHub environment"
			if o.Environment != "" {
				want = "environment " + o.Environment
			}
			refuse("trust-sub-environment", "%s: the subject must pin %s (repo:OWNER/REPO:environment:NAME), so only a reviewed deploy job can assume it", where, want)
		}
	}
	if !found {
		refuse("trust-no-github", "no statement lets GitHub Actions assume this role with OIDC")
	}
	diag.Sort(fs)
	return fs, nil
}

type condValue struct {
	value string
	like  bool
}

// conditionValues returns the aud and sub values across every condition
// operator, noting which came from a pattern-matching operator.
func conditionValues(c any) (aud []condValue, sub []condValue) {
	ops, _ := c.(map[string]any)
	for op, body := range ops {
		like := strings.Contains(op, "Like")
		keys, _ := body.(map[string]any)
		for k, v := range keys {
			for _, s := range strs(v) {
				switch k {
				case issuer + ":aud":
					aud = append(aud, condValue{s, like})
				case issuer + ":sub":
					sub = append(sub, condValue{s, like})
				}
			}
		}
	}
	return aud, sub
}

func exactly(vs []condValue, want string) bool {
	if len(vs) == 0 {
		return false
	}
	for _, v := range vs {
		if v.value != want {
			return false
		}
	}
	return true
}

func pinsEnvironment(sub, env string) bool {
	i := strings.Index(sub, ":environment:")
	if i < 0 {
		return false
	}
	name := sub[i+len(":environment:"):]
	if strings.ContainsAny(name, "*?") || name == "" {
		return false
	}
	return env == "" || name == env
}

func federatedGitHub(p any) bool {
	m, _ := p.(map[string]any)
	for _, f := range strs(m["Federated"]) {
		if strings.HasSuffix(f, issuer) {
			return true
		}
	}
	return false
}

func hasString(v any, want string) bool {
	for _, s := range strs(v) {
		if s == want {
			return true
		}
	}
	return false
}

func strs(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, x := range t {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func list(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	if v != nil {
		return []any{v}
	}
	return nil
}

// policyDoc accepts a policy document or `aws iam get-role` output, whose
// AssumeRolePolicyDocument may be an object or URL-encoded JSON.
func policyDoc(data []byte) (map[string]any, error) {
	var top map[string]any
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}
	role, ok := top["Role"].(map[string]any)
	if !ok {
		return top, nil
	}
	switch d := role["AssumeRolePolicyDocument"].(type) {
	case map[string]any:
		return d, nil
	case string:
		raw, err := url.QueryUnescape(d)
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			return nil, fmt.Errorf("AssumeRolePolicyDocument: %w", err)
		}
		return doc, nil
	}
	return nil, fmt.Errorf("Role has no AssumeRolePolicyDocument")
}
