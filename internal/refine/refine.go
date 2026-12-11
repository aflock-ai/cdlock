// Package refine decides whether a proposed policy (the transposition of a
// workflow change) is allowed by the signed policy.
//
// Allowed means two things: the proposal grants no more capability, and it
// requires no less evidence. A change that only removes capability lands; one
// that adds capability or drops a required step is refused, and the list of
// changes is what a reviewer reads before re-signing.
package refine

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aflock-ai/rookery/attestation/policy"

	"github.com/aflock-ai/pullgate/internal/transpose"
	"github.com/aflock-ai/pullgate/internal/workflow"
)

// Kind of change.
const (
	Missing   = "missing"   // a step the signed policy requires is gone
	Widening  = "widening"  // more capability than the signed policy grants
	Narrowing = "narrowing" // less capability; allowed
)

// Change is one difference.
type Change struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Detail  string `json:"detail"`
}

func (c Change) String() string {
	mark := map[string]string{Missing: "-", Widening: "+", Narrowing: "~"}[c.Kind]
	return fmt.Sprintf("  %s %-10s %s: %s", mark, c.Kind, c.Subject, c.Detail)
}

// Refused reports whether any change blocks the proposal.
func Refused(cs []Change) bool {
	for _, c := range cs {
		if c.Kind != Narrowing {
			return true
		}
	}
	return false
}

type stepView struct {
	module string // module name: what kind of step
	pin    string // the expected constant, as written
	class  string
	job    string
}

type jobView struct {
	egress []string
	env    string
}

var (
	expectedRe = regexp.MustCompile(`(?m)^expected := (.+)$`)
	classRe    = regexp.MustCompile(`/node-class/([a-z0-9-]+)/\*$`)
)

func view(p *policy.Policy) (map[string]stepView, map[string]jobView) {
	steps := map[string]stepView{}
	jobs := map[string]jobView{}
	for name, ps := range p.Steps {
		v := stepView{module: "foreign"}
		if len(ps.Attestations) == 1 && len(ps.Attestations[0].RegoPolicies) == 1 {
			r := ps.Attestations[0].RegoPolicies[0]
			v.module = r.Name
			if m := expectedRe.FindSubmatch(r.Module); m != nil {
				v.pin = string(m[1])
			}
		}
		if v.module != "pullgate-approve" && len(ps.Functionaries) == 1 && len(ps.Functionaries[0].CertConstraint.URIs) == 1 {
			if m := classRe.FindStringSubmatch(ps.Functionaries[0].CertConstraint.URIs[0]); m != nil {
				v.class = m[1]
			}
		}
		if d, ok := strings.CutPrefix(ps.Description, transpose.MetaPrefix); ok {
			var meta struct {
				Job *workflow.Job `json:"job"`
			}
			if json.Unmarshal([]byte(d), &meta) == nil && meta.Job != nil {
				v.job = meta.Job.ID
				jobs[meta.Job.ID] = jobView{egress: meta.Job.Egress, env: meta.Job.Environment}
			}
		}
		steps[name] = v
	}
	return steps, jobs
}

// classRank orders build runner classes by isolation; higher is stronger.
var classRank = map[string]int{"build": 1, "hermetic": 2}

// Compare lists how proposed differs from signed.
func Compare(proposed, signed *policy.Policy) []Change {
	ps, pj := view(proposed)
	ss, sj := view(signed)
	var out []Change
	add := func(kind, subject, format string, a ...any) {
		out = append(out, Change{kind, subject, fmt.Sprintf(format, a...)})
	}
	for name, p := range ps {
		s, ok := ss[name]
		if !ok {
			add(Widening, name, "new step (%s %s)", p.module, short(p.pin))
			continue
		}
		if p.module != s.module {
			add(Widening, name, "step kind %s, signed %s", p.module, s.module)
			continue
		}
		if p.module != "pullgate-approve" && p.pin != s.pin {
			for _, d := range pinDiff(p.module, s.pin, p.pin) {
				add(Widening, name, "%s", d)
			}
		}
		if p.class != s.class {
			kind := Widening
			if classRank[p.class] > classRank[s.class] && classRank[s.class] > 0 {
				kind = Narrowing
			}
			add(kind, name, "runner class %s, signed %s", p.class, s.class)
		}
	}
	for name := range ss {
		if _, ok := ps[name]; !ok {
			add(Missing, name, "the signed policy requires this step's evidence")
		}
	}
	for id, p := range pj {
		s, ok := sj[id]
		if !ok {
			continue // a new job shows up as new steps
		}
		for _, h := range p.egress {
			if !contains(s.egress, h) {
				add(Widening, "job "+id, "egress %s", h)
			}
		}
		for _, h := range s.egress {
			if !contains(p.egress, h) {
				add(Narrowing, "job "+id, "no longer reaches %s", h)
			}
		}
		if p.env != s.env {
			add(Widening, "job "+id, "environment %q, signed %q", p.env, s.env)
		}
	}
	order := map[string]int{Missing: 0, Widening: 1, Narrowing: 2}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if order[a.Kind] != order[b.Kind] {
			return order[a.Kind] < order[b.Kind]
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Detail < b.Detail
	})
	return out
}

func short(s string) string {
	s = strings.ReplaceAll(s, `\n`, " ")
	if len(s) > 72 {
		return s[:69] + "..."
	}
	return s
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// pinDiff says what changed between two pins in reviewer terms: the script,
// the action ref, or the verb inputs that differ.
func pinDiff(module, signed, proposed string) []string {
	switch module {
	case "pullgate-run":
		var a, b []string
		if json.Unmarshal([]byte(signed), &a) == nil && json.Unmarshal([]byte(proposed), &b) == nil && len(a) > 0 && len(b) > 0 {
			return []string{fmt.Sprintf("script %q, signed %q", b[len(b)-1], a[len(a)-1])}
		}
	case "pullgate-action":
		var a, b string
		if json.Unmarshal([]byte(signed), &a) == nil && json.Unmarshal([]byte(proposed), &b) == nil {
			return []string{fmt.Sprintf("action %s, signed %s", b, a)}
		}
	case "pullgate-verb":
		type spec struct {
			Verb string            `json:"verb"`
			With map[string]string `json:"with"`
		}
		var a, b spec
		if json.Unmarshal([]byte(signed), &a) == nil && json.Unmarshal([]byte(proposed), &b) == nil {
			var out []string
			if a.Verb != b.Verb {
				out = append(out, fmt.Sprintf("verb %s, signed %s", b.Verb, a.Verb))
			}
			keys := map[string]bool{}
			for k := range a.With {
				keys[k] = true
			}
			for k := range b.With {
				keys[k] = true
			}
			var ks []string
			for k := range keys {
				ks = append(ks, k)
			}
			sort.Strings(ks)
			for _, k := range ks {
				if a.With[k] != b.With[k] {
					out = append(out, fmt.Sprintf("with.%s: %q, signed %q", k, b.With[k], a.With[k]))
				}
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	return []string{fmt.Sprintf("pin %s, signed %s", short(proposed), short(signed))}
}
