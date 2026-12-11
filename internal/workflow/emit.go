package workflow

import (
	"bytes"
	"sort"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Emit writes w in canonical form: fixed key order, sorted maps, permissions
// always {}. Canonical form is what the round-trip law compares:
// Emit(Parse(f)) == Emit(FromPolicy(ToPolicy(Parse(f)))).
func Emit(w *Workflow) []byte {
	root := mapping()
	if w.Name != "" {
		put(root, "name", str(w.Name))
	}
	put(root, "on", emitOn(w.On))
	put(root, "permissions", mapping())
	jobs := mapping()
	for _, j := range w.Jobs {
		put(jobs, j.ID, emitJob(j))
	}
	put(root, "jobs", jobs)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode(root)
	_ = enc.Close()
	return buf.Bytes()
}

func emitOn(t Triggers) *yaml.Node {
	on := mapping()
	filter := func(f *Filter) *yaml.Node {
		m := mapping()
		if len(f.Branches) > 0 {
			put(m, "branches", flow(f.Branches))
		}
		if len(f.Tags) > 0 {
			put(m, "tags", flow(f.Tags))
		}
		if len(f.Paths) > 0 {
			put(m, "paths", flow(f.Paths))
		}
		return m
	}
	if t.Push != nil {
		put(on, "push", filter(t.Push))
	}
	if t.PullRequest != nil {
		put(on, "pull_request", filter(t.PullRequest))
	}
	if d := t.WorkflowDispatch; d != nil {
		wd := mapping()
		if len(d.Inputs) > 0 {
			ins := mapping()
			for _, in := range d.Inputs {
				m := mapping()
				if in.Description != "" {
					put(m, "description", str(in.Description))
				}
				put(m, "type", str(in.Type))
				if in.Required {
					put(m, "required", boolean(true))
				}
				if in.Default != "" {
					put(m, "default", str(in.Default))
				}
				if len(in.Options) > 0 {
					put(m, "options", flow(in.Options))
				}
				put(ins, in.Name, m)
			}
			put(wd, "inputs", ins)
		}
		put(on, "workflow_dispatch", wd)
	}
	if len(t.Schedule) > 0 {
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		for _, c := range t.Schedule {
			m := mapping()
			put(m, "cron", str(c))
			seq.Content = append(seq.Content, m)
		}
		put(on, "schedule", seq)
	}
	return on
}

func emitJob(j *Job) *yaml.Node {
	m := mapping()
	if j.Name != "" {
		put(m, "name", str(j.Name))
	}
	if len(j.Needs) > 0 {
		put(m, "needs", flow(j.Needs))
	}
	put(m, "runs-on", str(j.RunsOn))
	if j.Environment != "" {
		put(m, "environment", str(j.Environment))
	}
	if j.If != "" {
		put(m, "if", str(j.If))
	}
	if len(j.Egress) > 0 {
		put(m, "egress", flow(j.Egress))
	}
	if len(j.Produces) > 0 || len(j.Consumes) > 0 {
		a := mapping()
		if len(j.Produces) > 0 {
			put(a, "produces", flow(j.Produces))
		}
		if len(j.Consumes) > 0 {
			put(a, "consumes", flow(j.Consumes))
		}
		put(m, "artifacts", a)
	}
	if j.TimeoutMinutes > 0 {
		put(m, "timeout-minutes", integer(j.TimeoutMinutes))
	}
	if c := j.Concurrency; c != nil {
		cm := mapping()
		put(cm, "group", str(c.Group))
		put(cm, "cancel-in-progress", boolean(c.CancelInProgress))
		put(m, "concurrency", cm)
	}
	if len(j.Outputs) > 0 {
		put(m, "outputs", sortedMap(j.Outputs))
	}
	if len(j.Env) > 0 {
		put(m, "env", sortedMap(j.Env))
	}
	if j.ContinueOnError {
		put(m, "continue-on-error", boolean(true))
	}
	steps := &yaml.Node{Kind: yaml.SequenceNode}
	for _, s := range j.Steps {
		steps.Content = append(steps.Content, emitStep(s))
	}
	put(m, "steps", steps)
	return m
}

func emitStep(s *Step) *yaml.Node {
	m := mapping()
	put(m, "id", str(s.ID))
	if s.Name != "" {
		put(m, "name", str(s.Name))
	}
	if s.If != "" {
		put(m, "if", str(s.If))
	}
	if s.Uses != "" {
		put(m, "uses", str(s.Uses))
	} else {
		put(m, "run", str(s.Run))
	}
	if s.Shell != "" && s.Shell != "bash" {
		put(m, "shell", str(s.Shell))
	}
	if s.WorkingDirectory != "" {
		put(m, "working-directory", str(s.WorkingDirectory))
	}
	if len(s.With) > 0 {
		put(m, "with", sortedMap(s.With))
	}
	if len(s.Env) > 0 {
		put(m, "env", sortedMap(s.Env))
	}
	if s.ContinueOnError {
		put(m, "continue-on-error", boolean(true))
	}
	if s.TimeoutMinutes > 0 {
		put(m, "timeout-minutes", integer(s.TimeoutMinutes))
	}
	return m
}

func mapping() *yaml.Node { return &yaml.Node{Kind: yaml.MappingNode} }

func put(m *yaml.Node, k string, v *yaml.Node) {
	m.Content = append(m.Content, str(k), v)
}

func str(s string) *yaml.Node {
	n := &yaml.Node{}
	n.SetString(s)
	return n
}

func boolean(b bool) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(b)}
}

func integer(i int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(i)}
}

func flow(xs []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, x := range xs {
		n.Content = append(n.Content, str(x))
	}
	return n
}

func sortedMap(m map[string]string) *yaml.Node {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	out := mapping()
	for _, k := range ks {
		put(out, k, str(m[k]))
	}
	return out
}
