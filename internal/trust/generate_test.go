package trust

import (
	"strings"
	"testing"
)

// Every policy cdlock generates must pass cdlock's own lint for the same
// environment, and the Terraform and CloudFormation forms must carry the
// same conditions.
func TestGenerateLintsClean(t *testing.T) {
	for _, env := range []string{"production", "staging-eu"} {
		g := Generate{Repo: "acme/api", Environment: env, Account: "123456789012"}
		doc, err := g.JSON()
		if err != nil {
			t.Fatal(err)
		}
		fs, err := CheckAWS("generated.json", doc, Options{Environment: env, Repo: g.Repo})
		if err != nil || len(fs) > 0 {
			t.Fatalf("%s: generated policy refused: %v %v\n%s", env, fs, err, doc)
		}
		for _, form := range []func() ([]byte, error){g.Terraform, g.CloudFormation} {
			out, err := form()
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"repo:acme/api:environment:" + env, "sts.amazonaws.com", "token.actions.githubusercontent.com:sub", "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com"} {
				if !strings.Contains(string(out), want) {
					t.Fatalf("form missing %q:\n%s", want, out)
				}
			}
		}
	}
}

func TestGenerateRefusesBadInput(t *testing.T) {
	for _, g := range []Generate{
		{Repo: "acme", Environment: "production", Account: "123456789012"},
		{Repo: "acme/*", Environment: "production", Account: "123456789012"},
		{Repo: "acme/api", Environment: "", Account: "123456789012"},
		{Repo: "acme/api", Environment: "prod*", Account: "123456789012"},
		{Repo: "acme/api", Environment: "production", Account: "12345"},
	} {
		if _, err := g.JSON(); err == nil {
			t.Errorf("generated a policy for %+v", g)
		}
	}
}
