package expr

import (
	"reflect"
	"testing"
)

func codes(ps []Problem) []string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Code)
	}
	return out
}

func TestValidate(t *testing.T) {
	cases := []struct {
		body  string
		ctx   Context
		codes []string
	}{
		{"needs.build.outputs.image", Context{}, nil},
		{"inputs.rollback_to != '' && success()", Context{}, nil},
		{"github.sha", Context{}, nil},
		{"steps.publish.outputs.digest", Context{}, nil},
		{"github.event.pull_request.title", Context{}, []string{"event-expression"}},
		{"github.head_ref", Context{}, []string{"event-expression"}},
		{"secrets.AWS_ROLE", Context{}, []string{"secrets-reference"}},
		{"secrets.AWS_ROLE", Context{AllowSecrets: true}, nil},
		{"toJSON(secrets)", Context{AllowSecrets: true}, []string{"expression-unknown", "secrets-reference"}},
		{"always()", Context{}, []string{"expression-unknown"}},
		{"format('{0}', github.event.issue.body)", Context{}, []string{"expression-unknown", "event-expression"}},
		{"matrix.os", Context{}, []string{"expression-unknown"}},
		{"github.event['pull_request']", Context{}, []string{"expression-syntax"}},
		{"(needs.a.result == 'success'", Context{}, []string{"expression-syntax"}},
		{"'it''s' == inputs.x", Context{}, nil},
	}
	for _, c := range cases {
		_, ps := Validate(c.body, c.ctx)
		if got := codes(ps); !reflect.DeepEqual(got, c.codes) {
			t.Errorf("Validate(%q) = %v, want %v", c.body, got, c.codes)
		}
	}
}

func TestFind(t *testing.T) {
	got := Find("a ${{ x }} b ${{y}} ${{ z")
	want := []string{" x ", "y", unterminated}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Find = %q, want %q", got, want)
	}
}
