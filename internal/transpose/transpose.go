// Package transpose maps a pullgate workflow to a rookery policy and back.
//
// ToPolicy puts every security-relevant fact in what verification evaluates:
// the pinned argv, action ref or verb inputs in Rego, and the runner class in
// the functionary. Everything else (names, needs, egress, env, ordering) rides
// in the documentation-only description fields so the round trip is lossless.
//
// Laws (tested): ToPolicy is deterministic, and
// Emit(FromPolicy(ToPolicy(w))) == Emit(w) for every valid workflow w.
package transpose

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aflock-ai/rookery/attestation/policy"
	metav1 "github.com/aflock-ai/rookery/attestation/policy/metav1"

	"github.com/aflock-ai/pullgate/internal/verbs"
	"github.com/aflock-ai/pullgate/internal/workflow"
)

// MetaPrefix marks a description pullgate wrote.
const MetaPrefix = "pullgate/v0.1 "

// Options shape the generated policy.
type Options struct {
	Expires     time.Time
	TrustDomain string
	// Approvers maps an environment to the SPIFFE URIs (or URI globs) of the
	// people who may sign its deploy intents. Unset environments get a
	// placeholder the signers must replace before signing.
	Approvers map[string][]string
	// Threshold is how many distinct approvers must sign. Default 2.
	Threshold int
	// Roots and TSAs are copied into the policy verbatim.
	Roots map[string]policy.Root
	TSAs  map[string]policy.Root
}

type workflowMeta struct {
	Name string            `json:"name,omitempty"`
	On   workflow.Triggers `json:"on"`
}

// stepMeta is the documentation-only annotation on each policy step.
type stepMeta struct {
	JobIndex  int            `json:"jobIndex"`
	StepIndex int            `json:"stepIndex"`
	Job       *workflow.Job  `json:"job"`
	Step      *workflow.Step `json:"step"`
}

// StepName is the policy step name for a workflow step.
func StepName(job, step string) string { return job + "." + step }

// ClassURI is the functionary URI for a runner class.
func ClassURI(td, runsOn string) string {
	return "spiffe://" + td + "/node-class/" + strings.TrimPrefix(runsOn, "pullgate/") + "/*"
}

// ApproverPlaceholder is the URI used when an environment has no approvers.
func ApproverPlaceholder(td, env string) string {
	return "spiffe://" + td + "/environment/" + env + "/approver/*"
}

// ToPolicy transposes a checked workflow. It refuses what it cannot pin.
func ToPolicy(w *workflow.Workflow, o Options) (*policy.Policy, error) {
	if o.TrustDomain == "" {
		o.TrustDomain = "platform.testifysec.com"
	}
	if o.Threshold == 0 {
		o.Threshold = 2
	}
	meta, _ := json.Marshal(workflowMeta{Name: w.Name, On: w.On})
	p := &policy.Policy{
		Description:          MetaPrefix + string(meta),
		Expires:              metav1.NewTime(o.Expires.UTC().Truncate(time.Second)),
		Roots:                o.Roots,
		TimestampAuthorities: o.TSAs,
		Steps:                map[string]policy.Step{},
	}
	if p.Roots == nil {
		p.Roots = map[string]policy.Root{"fulcio-root": {}}
	}
	if p.TimestampAuthorities == nil {
		p.TimestampAuthorities = map[string]policy.Root{"platform-tsa": {}}
	}
	producers := map[string]string{} // artifact -> producing step name
	for _, j := range w.Jobs {
		for _, s := range j.Steps {
			if v, ok := verbs.Lookup(s.Uses); ok && v.Produces != "" {
				producers[s.With[v.Produces]] = StepName(j.ID, s.ID)
			}
		}
	}
	for ji, j := range w.Jobs {
		jobAnn := *j
		jobAnn.Steps = nil
		for si, s := range j.Steps {
			name := StepName(j.ID, s.ID)
			if _, dup := p.Steps[name]; dup {
				return nil, fmt.Errorf("step name %s repeats", name)
			}
			ps, err := toStep(name, j, s, o)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			ann := *s
			ann.Run, ann.Shell = "", ""
			if verbs.IsVerbRef(s.Uses) {
				ann.With = nil
			}
			ann.Uses = ""
			m, _ := json.Marshal(stepMeta{JobIndex: ji, StepIndex: si, Job: &jobAnn, Step: &ann})
			ps.Description = MetaPrefix + string(m)
			ps.Title = s.Name
			if j.IsDeploy() {
				var from []string
				for _, a := range j.Consumes {
					if src, ok := producers[a]; ok && !contains(from, src) {
						from = append(from, src)
					}
				}
				sort.Strings(from)
				ps.ArtifactsFrom = from
			}
			p.Steps[name] = ps
		}
	}
	return p, nil
}

func classFunctionary(o Options, runsOn string) policy.Functionary {
	return uriFunctionary(ClassURI(o.TrustDomain, runsOn))
}

func uriFunctionary(uri string) policy.Functionary {
	return policy.Functionary{
		Type: "root",
		CertConstraint: policy.CertConstraint{
			CommonName:    "*",
			DNSNames:      []string{"*"},
			Emails:        []string{"*"},
			Organizations: []string{"*"},
			URIs:          []string{uri},
			Roots:         []string{"fulcio-root"},
		},
	}
}

func toStep(name string, j *workflow.Job, s *workflow.Step, o Options) (policy.Step, error) {
	ps := policy.Step{Name: name}
	att := func(typ, mod string, module []byte) {
		ps.Attestations = []policy.Attestation{{Type: typ, RegoPolicies: []policy.RegoPolicy{{Name: mod, Module: module}}}}
	}
	switch {
	case s.Run != "":
		argv, err := Argv(s.Shell, s.Run)
		if err != nil {
			return ps, err
		}
		ps.Functionaries = []policy.Functionary{classFunctionary(o, j.RunsOn)}
		att(CommandRunV02, modRun, runModule(name, argv))
	case verbs.IsVerbRef(s.Uses):
		v, ok := verbs.Lookup(s.Uses)
		if !ok {
			return ps, fmt.Errorf("unknown verb %s", s.Uses)
		}
		if v.Name == "approve" {
			uris := o.Approvers[j.Environment]
			if len(uris) == 0 {
				uris = []string{ApproverPlaceholder(o.TrustDomain, j.Environment)}
			}
			for _, u := range uris {
				ps.Functionaries = append(ps.Functionaries, uriFunctionary(u))
			}
			ps.Threshold = o.Threshold
			if ps.Threshold > len(uris) {
				// A single glob functionary cannot be counted twice; the
				// signers raise this when they list real approvers.
				ps.Threshold = len(uris)
			}
			att(IntentV01, modApprove, approveModule(name, j.Environment))
			return ps, nil
		}
		ps.Functionaries = []policy.Functionary{classFunctionary(o, j.RunsOn)}
		with := map[string]string{}
		for k, val := range s.With {
			with[k] = val
		}
		att(VerbV01, modVerb, verbModule(name, verbSpec{Verb: v.Name, With: with}))
	default:
		ps.Functionaries = []policy.Functionary{classFunctionary(o, j.RunsOn)}
		att(GitHubActionV02, modAction, actionModule(name, s.Uses))
	}
	return ps, nil
}

// FromPolicy rebuilds a workflow. Steps pullgate wrote come back exactly;
// any other step becomes a pullgate/verify step in a policy-evidence job,
// because a workflow can check that evidence but cannot produce it.
func FromPolicy(p *policy.Policy) (*workflow.Workflow, error) {
	w := &workflow.Workflow{}
	if d, ok := strings.CutPrefix(p.Description, MetaPrefix); ok {
		var m workflowMeta
		if err := json.Unmarshal([]byte(d), &m); err != nil {
			return nil, fmt.Errorf("policy description: %w", err)
		}
		w.Name, w.On = m.Name, m.On
	}
	type placed struct {
		meta stepMeta
		step *workflow.Step
	}
	jobs := map[int]*workflow.Job{}
	jobAnn := map[int]string{}
	var steps []placed
	var foreign []string
	names := make([]string, 0, len(p.Steps))
	for n := range p.Steps {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		ps := p.Steps[n]
		d, ok := strings.CutPrefix(ps.Description, MetaPrefix)
		if !ok {
			foreign = append(foreign, n)
			continue
		}
		var m stepMeta
		if err := json.Unmarshal([]byte(d), &m); err != nil || m.Job == nil || m.Step == nil {
			return nil, fmt.Errorf("step %s: unreadable pullgate annotation", n)
		}
		s := m.Step
		if err := fromStep(ps, s); err != nil {
			return nil, fmt.Errorf("step %s: %w", n, err)
		}
		if want := StepName(m.Job.ID, s.ID); want != n {
			return nil, fmt.Errorf("step %s: annotation names %s", n, want)
		}
		ja, _ := json.Marshal(m.Job)
		if prev, seen := jobAnn[m.JobIndex]; seen && prev != string(ja) {
			return nil, fmt.Errorf("step %s: job annotation disagrees with another step of job %s", n, m.Job.ID)
		}
		jobAnn[m.JobIndex] = string(ja)
		if jobs[m.JobIndex] == nil {
			j := *m.Job
			jobs[m.JobIndex] = &j
		}
		steps = append(steps, placed{m, s})
	}
	sort.Slice(steps, func(a, b int) bool {
		x, y := steps[a].meta, steps[b].meta
		if x.JobIndex != y.JobIndex {
			return x.JobIndex < y.JobIndex
		}
		return x.StepIndex < y.StepIndex
	})
	for _, s := range steps {
		j := jobs[s.meta.JobIndex]
		j.Steps = append(j.Steps, s.step)
	}
	idx := make([]int, 0, len(jobs))
	for i := range jobs {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		w.Jobs = append(w.Jobs, jobs[i])
	}
	if len(foreign) > 0 {
		j := &workflow.Job{ID: "policy-evidence", RunsOn: "pullgate/deploy", Environment: "policy"}
		for i, n := range foreign {
			j.Steps = append(j.Steps, &workflow.Step{
				ID: fmt.Sprintf("evidence-%d", i+1), Name: n, Uses: "pullgate/verify",
				With: map[string]string{"policy-step": n},
			})
		}
		w.Jobs = append(w.Jobs, j)
	}
	return w, nil
}

func fromStep(ps policy.Step, s *workflow.Step) error {
	if len(ps.Attestations) != 1 || len(ps.Attestations[0].RegoPolicies) != 1 {
		return fmt.Errorf("not a pullgate-generated step (expected one attestation with one module)")
	}
	a := ps.Attestations[0]
	r := a.RegoPolicies[0]
	switch r.Name {
	case modRun:
		var argv []string
		if err := expectedOf(r.Module, &argv); err != nil {
			return err
		}
		shell, script, ok := scriptOf(argv)
		if !ok {
			return fmt.Errorf("pinned argv %q is not a pullgate run step", argv)
		}
		s.Shell, s.Run = shell, script
	case modAction:
		var ref string
		if err := expectedOf(r.Module, &ref); err != nil {
			return err
		}
		s.Uses = ref
	case modVerb:
		var v verbSpec
		if err := expectedOf(r.Module, &v); err != nil {
			return err
		}
		s.Uses = "pullgate/" + v.Verb
		if len(v.With) > 0 {
			s.With = v.With
		}
	case modApprove:
		s.Uses = "pullgate/approve"
	default:
		return fmt.Errorf("module %s is not one pullgate writes", r.Name)
	}
	return nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
