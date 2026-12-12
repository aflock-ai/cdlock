package trust

import (
	"os"
	"reflect"
	"testing"

	"github.com/aflock-ai/cdlock/internal/diag"
)

func codes(t *testing.T, doc string, env string) []string {
	t.Helper()
	fs, err := CheckAWS("role.json", []byte(doc), Options{Environment: env})
	if err != nil {
		t.Fatal(err)
	}
	return diag.Codes(fs)
}

const fed = `"Principal": {"Federated": "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com"}, "Action": "sts:AssumeRoleWithWebIdentity"`

func TestCheckAWS(t *testing.T) {
	cases := []struct {
		name, doc, env string
		want           []string
	}{
		{"good", `{"Version":"2012-10-17","Statement":[{"Effect":"Allow",` + fed + `,"Condition":{"StringEquals":{
			"token.actions.githubusercontent.com:aud":"sts.amazonaws.com",
			"token.actions.githubusercontent.com:sub":"repo:acme/api:environment:production"}}}]}`, "production", nil},
		{"no conditions", `{"Statement":{"Effect":"Allow",` + fed + `}}`, "", []string{"trust-aud-missing", "trust-sub-missing"}},
		{"wildcard org", `{"Statement":[{"Effect":"Allow",` + fed + `,"Condition":{
			"StringEquals":{"token.actions.githubusercontent.com:aud":"sts.amazonaws.com"},
			"StringLike":{"token.actions.githubusercontent.com:sub":"repo:acme/*"}}}]}`, "", []string{"trust-sub-environment", "trust-sub-wildcard"}},
		{"branch not environment", `{"Statement":[{"Effect":"Allow",` + fed + `,"Condition":{"StringEquals":{
			"token.actions.githubusercontent.com:aud":"sts.amazonaws.com",
			"token.actions.githubusercontent.com:sub":"repo:acme/api:ref:refs/heads/main"}}}]}`, "", []string{"trust-sub-environment"}},
		{"wrong environment", `{"Statement":[{"Effect":"Allow",` + fed + `,"Condition":{"StringEquals":{
			"token.actions.githubusercontent.com:aud":"sts.amazonaws.com",
			"token.actions.githubusercontent.com:sub":"repo:acme/api:environment:staging"}}}]}`, "production", []string{"trust-sub-environment"}},
		{"sub list with a wildcard", `{"Statement":[{"Effect":"Allow",` + fed + `,"Condition":{
			"StringEquals":{"token.actions.githubusercontent.com:aud":["sts.amazonaws.com"]},
			"StringLike":{"token.actions.githubusercontent.com:sub":["repo:acme/api:environment:production","repo:acme/*:*"]}}}]}`, "", []string{"trust-sub-environment", "trust-sub-wildcard"}},
		{"aud via StringLike star", `{"Statement":[{"Effect":"Allow",` + fed + `,"Condition":{
			"StringLike":{"token.actions.githubusercontent.com:aud":"*","token.actions.githubusercontent.com:sub":"repo:acme/api:environment:production"}}}]}`, "", []string{"trust-aud-missing"}},
		{"get-role output, url-encoded", `{"Role":{"RoleName":"deploy","AssumeRolePolicyDocument":"%7B%22Statement%22%3A%5B%7B%22Effect%22%3A%22Allow%22%2C%22Principal%22%3A%7B%22Federated%22%3A%22arn%3Aaws%3Aiam%3A%3A1%3Aoidc-provider%2Ftoken.actions.githubusercontent.com%22%7D%2C%22Action%22%3A%22sts%3AAssumeRoleWithWebIdentity%22%7D%5D%7D"}}`, "", []string{"trust-aud-missing", "trust-sub-missing"}},
		{"not a github role", `{"Statement":[{"Effect":"Allow","Principal":{"Service":"ecs-tasks.amazonaws.com"},"Action":"sts:AssumeRole"}]}`, "", []string{"trust-no-github"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := codes(t, c.doc, c.env); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("codes = %v, want %v", got, c.want)
			}
		})
	}
}

func TestHardenedExampleTrustPolicy(t *testing.T) {
	data, err := os.ReadFile("../../examples/hardened-github/trust-policy.json")
	if err != nil {
		t.Fatal(err)
	}
	fs, err := CheckAWS("trust-policy.json", data, Options{Environment: "production"})
	if err != nil || len(fs) > 0 {
		t.Fatalf("example trust policy refused: %v %v", fs, err)
	}
}

func TestCheckAWSRepo(t *testing.T) {
	doc := func(sub string) []byte {
		return []byte(`{"Statement":[{"Effect":"Allow",` + fed + `,"Condition":{"StringEquals":{
			"token.actions.githubusercontent.com:aud":"sts.amazonaws.com",
			"token.actions.githubusercontent.com:sub":"` + sub + `"}}}]}`)
	}
	cases := []struct {
		sub, repo string
		want      []string
	}{
		{"repo:acme/api:environment:production", "acme/api", nil},
		{"repo:Acme/API:environment:production", "acme/api", nil},
		{"repo:other/x:environment:production", "acme/api", []string{"trust-sub-repo"}},
		{"repo:acme/api-evil:environment:production", "acme/api", []string{"trust-sub-repo"}},
		{"repo:other/x:environment:production", "", nil},
	}
	for _, c := range cases {
		fs, err := CheckAWS("role.json", doc(c.sub), Options{Environment: "production", Repo: c.repo})
		if err != nil {
			t.Fatal(err)
		}
		if got := diag.Codes(fs); !reflect.DeepEqual(got, c.want) {
			t.Errorf("sub %q repo %q: got %v, want %v", c.sub, c.repo, got, c.want)
		}
	}
}

func TestIsTrustPolicy(t *testing.T) {
	perm, err := os.ReadFile("../../examples/hardened-github/permissions-policy.json")
	if err != nil {
		t.Fatal(err)
	}
	if IsTrustPolicy(perm) {
		t.Error("the hardened example's permission policy was taken for a trust policy")
	}
	tp, err := os.ReadFile("../../examples/hardened-github/trust-policy.json")
	if err != nil {
		t.Fatal(err)
	}
	if !IsTrustPolicy(tp) {
		t.Error("the hardened example's trust policy was not recognised")
	}
}

// GitHub repositories created after 2026-07-15 (or opted in) get immutable
// subjects: repo:OWNER@OWNER_ID/NAME@REPO_ID:... Both forms must lint, and an
// immutable subject must carry the ids it is checked against.
func TestImmutableSubject(t *testing.T) {
	doc := func(sub string) []byte {
		return []byte(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Federated":"arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com"},"Action":"sts:AssumeRoleWithWebIdentity","Condition":{"StringEquals":{"token.actions.githubusercontent.com:aud":"sts.amazonaws.com","token.actions.githubusercontent.com:sub":"` + sub + `"}}}]}`)
	}
	o := Options{Environment: "production", Repo: "aflock-ai/cdlock", OwnerID: "201", RepoID: "1492080903"}
	for _, c := range []struct {
		sub  string
		want []string
	}{
		{"repo:aflock-ai@201/cdlock@1492080903:environment:production", nil},
		{"repo:aflock-ai/cdlock:environment:production", nil},
		{"repo:aflock-ai@201/cdlock@999:environment:production", []string{"trust-sub-repo"}},
		{"repo:aflock-ai@202/cdlock@1492080903:environment:production", []string{"trust-sub-repo"}},
		{"repo:aflock-ai@201/cdlock:environment:production", []string{"trust-sub-repo"}},
		{"repo:other@201/cdlock@1492080903:environment:production", []string{"trust-sub-repo"}},
		{"repo:aflock-ai@x/cdlock@1492080903:environment:production", []string{"trust-sub-repo"}},
	} {
		fs, err := CheckAWS("r.json", doc(c.sub), o)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, f := range fs {
			got = append(got, f.Code)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: codes = %v, want %v", c.sub, got, c.want)
		}
	}
}

func TestGenerateImmutableSubject(t *testing.T) {
	g := Generate{Repo: "aflock-ai/cdlock", Environment: "production", Account: "123456789012", OwnerID: "201", RepoID: "1492080903"}
	b, err := g.JSON()
	if err != nil {
		t.Fatal(err)
	}
	fs, err := CheckAWS("g.json", b, Options{Environment: "production", Repo: "aflock-ai/cdlock", OwnerID: "201", RepoID: "1492080903"})
	if err != nil || len(fs) != 0 {
		t.Fatalf("generated immutable policy: findings %v, err %v", fs, err)
	}
	if !reflect.DeepEqual(g.subject(), "repo:aflock-ai@201/cdlock@1492080903:environment:production") {
		t.Fatalf("subject = %q", g.subject())
	}
	for _, bad := range []Generate{
		{Repo: "a/b", Environment: "p", Account: "123456789012", OwnerID: "1"},
		{Repo: "a/b", Environment: "p", Account: "123456789012", OwnerID: "x", RepoID: "2"},
	} {
		if _, err := bad.JSON(); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}
