package workflow

import (
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aflock-ai/pullgate/internal/diag"
)

// Keys GitHub Actions knows but the subset does not take. Each maps to the
// refusal code reported when it appears; "" means key-not-in-subset.
var (
	topAllowed  = set("name", "on", "permissions", "jobs")
	topKnown    = map[string]string{"run-name": "", "env": "", "defaults": "", "concurrency": ""}
	onAllowed   = set("push", "pull_request", "workflow_dispatch", "schedule")
	filterAllow = set("branches", "tags", "paths")
	filterKnown = map[string]string{"branches-ignore": "", "tags-ignore": "", "paths-ignore": "", "types": ""}
	inputAllow  = set("type", "description", "required", "default", "options")
	jobAllowed  = set("name", "needs", "runs-on", "environment", "if", "egress", "artifacts",
		"timeout-minutes", "concurrency", "outputs", "env", "continue-on-error", "permissions", "steps")
	jobKnown = map[string]string{
		"strategy": "", "defaults": "", "with": "",
		"container": "container-forbidden", "services": "container-forbidden",
		"uses": "reusable-workflow", "secrets": "secrets-reference",
	}
	stepAllowed = set("id", "name", "if", "run", "shell", "working-directory", "uses", "with", "env",
		"continue-on-error", "timeout-minutes")
)

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

type parser struct {
	file  string
	fs    []diag.Finding
	lines LineIndex
}

func (p *parser) refuse(n *yaml.Node, code, format string, a ...any) {
	line := 1
	if n != nil {
		line = n.Line
	}
	p.fs = append(p.fs, diag.Finding{Code: code, Message: fmt.Sprintf(format, a...), File: p.file, Line: line})
}

// Parse reads one workflow file. The returned workflow is nil only when the
// document cannot be read at all; otherwise it holds everything that parsed.
func Parse(file string, data []byte) (*Workflow, []diag.Finding) {
	p := &parser{file: file, lines: LineIndex{}}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		p.refuse(nil, "yaml-invalid", "%v", err)
		return nil, p.fs
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		p.refuse(&doc, "yaml-shape", "a workflow is one YAML mapping")
		return nil, p.fs
	}
	p.scanAliases(doc.Content[0])
	w := &Workflow{Path: file, Lines: p.lines}
	for _, kv := range p.pairs(doc.Content[0], "", topAllowed, topKnown) {
		switch kv.key {
		case "name":
			w.Name = p.str(kv.val, "name")
		case "on":
			p.on(kv.val, &w.On)
		case "permissions":
			w.PermsSet, w.PermsOK, w.Perms = p.perms(kv.val, "permissions")
		case "jobs":
			p.jobs(kv.val, w)
		}
	}
	if len(w.Jobs) == 0 {
		p.refuse(doc.Content[0], "yaml-shape", "a workflow needs at least one job")
	}
	return w, p.fs
}

func (p *parser) scanAliases(n *yaml.Node) {
	if n.Kind == yaml.AliasNode || n.Anchor != "" {
		p.refuse(n, "yaml-alias", "YAML anchors and aliases are refused: what runs must be readable where it is written")
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "<<" && n.Content[i].Tag == "!!merge" {
				p.refuse(n.Content[i], "yaml-alias", "YAML merge keys are refused")
			}
		}
	}
	for _, c := range n.Content {
		p.scanAliases(c)
	}
}

type pair struct {
	key  string
	keyN *yaml.Node
	val  *yaml.Node
}

// pairs walks a mapping, refusing duplicates and keys outside allowed. known
// names keys GitHub accepts but the subset does not (allowed nil = any key).
func (p *parser) pairs(n *yaml.Node, path string, allowed map[string]bool, known map[string]string) []pair {
	if n.Kind != yaml.MappingNode {
		p.refuse(n, "yaml-shape", "%s must be a mapping", nonEmpty(path))
		return nil
	}
	seen := map[string]bool{}
	var out []pair
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if seen[k.Value] {
			p.refuse(k, "yaml-duplicate-key", "duplicate key %s", join(path, k.Value))
			continue
		}
		seen[k.Value] = true
		p.lines[join(path, k.Value)] = k.Line
		if allowed != nil && !allowed[k.Value] {
			if code, ok := known[k.Value]; ok {
				if code == "" {
					code = "key-not-in-subset"
				}
				p.refuse(k, code, "%s is not in the pullgate subset", join(path, k.Value))
			} else {
				p.refuse(k, "unknown-key", "unknown key %s", join(path, k.Value))
			}
			continue
		}
		out = append(out, pair{k.Value, k, v})
	}
	return out
}

func nonEmpty(s string) string {
	if s == "" {
		return "the document"
	}
	return s
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func (p *parser) str(n *yaml.Node, path string) string {
	if n.Kind != yaml.ScalarNode {
		p.refuse(n, "yaml-shape", "%s must be a scalar", path)
		return ""
	}
	return n.Value
}

func (p *parser) boolean(n *yaml.Node, path string) bool {
	v := p.str(n, path)
	switch v {
	case "true":
		return true
	case "false", "":
		return false
	}
	p.refuse(n, "yaml-shape", "%s must be true or false", path)
	return false
}

func (p *parser) integer(n *yaml.Node, path string) int {
	v := p.str(n, path)
	i, err := strconv.Atoi(v)
	if err != nil || i < 0 {
		p.refuse(n, "yaml-shape", "%s must be a non-negative integer", path)
	}
	return i
}

// strs reads a scalar or a sequence of scalars.
func (p *parser) strs(n *yaml.Node, path string) []string {
	if n.Kind == yaml.ScalarNode {
		return []string{n.Value}
	}
	if n.Kind != yaml.SequenceNode {
		p.refuse(n, "yaml-shape", "%s must be a string or a list of strings", path)
		return nil
	}
	var out []string
	for _, c := range n.Content {
		out = append(out, p.str(c, path))
	}
	return out
}

func (p *parser) strMap(n *yaml.Node, path string) map[string]string {
	out := map[string]string{}
	for _, kv := range p.pairs(n, path, nil, nil) {
		out[kv.key] = p.str(kv.val, join(path, kv.key))
	}
	return out
}

var dangerousTriggers = map[string]string{
	"pull_request_target": "runs with the base repository's secrets on attacker-supplied changes (pwn request)",
	"workflow_run":        "runs privileged after an untrusted workflow and inherits its artifacts",
	"issue_comment":       "lets anyone who can comment start a privileged run",
}

func (p *parser) on(n *yaml.Node, t *Triggers) {
	// String and list forms: on: push / on: [push, workflow_dispatch].
	if n.Kind == yaml.ScalarNode || n.Kind == yaml.SequenceNode {
		for _, ev := range p.strs(n, "on") {
			p.trigger(n, ev, nil, t)
		}
		return
	}
	if n.Kind != yaml.MappingNode {
		p.refuse(n, "yaml-shape", "on must be an event, a list of events or a mapping")
		return
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if seen[k.Value] {
			p.refuse(k, "yaml-duplicate-key", "duplicate key on.%s", k.Value)
			continue
		}
		seen[k.Value] = true
		p.lines["on."+k.Value] = k.Line
		p.trigger(k, k.Value, v, t)
	}
}

func (p *parser) trigger(at *yaml.Node, ev string, v *yaml.Node, t *Triggers) {
	if !onAllowed[ev] {
		why := dangerousTriggers[ev]
		if why == "" {
			why = "is not in the subset"
		}
		p.refuse(at, "trigger-forbidden", "on.%s %s", ev, why)
		return
	}
	empty := v == nil || v.Kind == yaml.ScalarNode && v.Value == "" && v.Tag == "!!null"
	switch ev {
	case "push", "pull_request":
		f := &Filter{}
		if !empty {
			for _, kv := range p.pairs(v, "on."+ev, filterAllow, filterKnown) {
				path := "on." + ev + "." + kv.key
				switch kv.key {
				case "branches":
					f.Branches = p.strs(kv.val, path)
				case "tags":
					f.Tags = p.strs(kv.val, path)
				case "paths":
					f.Paths = p.strs(kv.val, path)
				}
			}
		}
		if ev == "push" {
			t.Push = f
		} else {
			t.PullRequest = f
		}
	case "workflow_dispatch":
		d := &Dispatch{}
		if !empty {
			for _, kv := range p.pairs(v, "on.workflow_dispatch", set("inputs"), nil) {
				for _, in := range p.pairs(kv.val, "on.workflow_dispatch.inputs", nil, nil) {
					d.Inputs = append(d.Inputs, p.input(in))
				}
			}
		}
		t.WorkflowDispatch = d
	case "schedule":
		if v == nil || v.Kind != yaml.SequenceNode {
			p.refuse(at, "yaml-shape", "on.schedule must be a list of {cron: ...}")
			return
		}
		for _, c := range v.Content {
			for _, kv := range p.pairs(c, "on.schedule", set("cron"), nil) {
				t.Schedule = append(t.Schedule, p.str(kv.val, "on.schedule.cron"))
			}
		}
	}
}

func (p *parser) input(kv pair) *Input {
	in := &Input{Name: kv.key}
	path := "on.workflow_dispatch.inputs." + kv.key
	for _, f := range p.pairs(kv.val, path, inputAllow, nil) {
		switch f.key {
		case "type":
			in.Type = p.str(f.val, path+".type")
		case "description":
			in.Description = p.str(f.val, path+".description")
		case "required":
			in.Required = p.boolean(f.val, path+".required")
		case "default":
			in.Default = p.str(f.val, path+".default")
		case "options":
			in.Options = p.strs(f.val, path+".options")
		}
	}
	return in
}

// perms returns whether permissions was set, whether it is the empty mapping,
// and the scope:level pairs it grants.
func (p *parser) perms(n *yaml.Node, path string) (bool, bool, []string) {
	if n.Kind == yaml.ScalarNode {
		return true, false, []string{"*:" + n.Value}
	}
	var out []string
	for _, kv := range p.pairs(n, path, nil, nil) {
		out = append(out, kv.key+":"+p.str(kv.val, join(path, kv.key)))
	}
	return true, len(out) == 0, out
}

func (p *parser) jobs(n *yaml.Node, w *Workflow) {
	for _, kv := range p.pairs(n, "jobs", nil, nil) {
		w.Jobs = append(w.Jobs, p.job(kv))
	}
}

func (p *parser) job(kv pair) *Job {
	j := &Job{ID: kv.key, Line: kv.keyN.Line}
	path := "jobs." + kv.key
	for _, f := range p.pairs(kv.val, path, jobAllowed, jobKnown) {
		fp := path + "." + f.key
		switch f.key {
		case "name":
			j.Name = p.str(f.val, fp)
		case "needs":
			j.Needs = p.strs(f.val, fp)
		case "runs-on":
			j.RunsOn = strings.Join(p.strs(f.val, fp), ",")
		case "environment":
			if f.val.Kind == yaml.MappingNode {
				for _, e := range p.pairs(f.val, fp, set("name", "url"), nil) {
					if e.key == "name" {
						j.Environment = p.str(e.val, fp+".name")
					}
				}
			} else {
				j.Environment = p.str(f.val, fp)
			}
		case "if":
			j.If = p.str(f.val, fp)
		case "egress":
			j.EgressSet = true
			if f.val.Kind == yaml.SequenceNode {
				j.Egress = p.strs(f.val, fp)
			} else {
				p.refuse(f.val, "yaml-shape", "%s must be a list of hosts", fp)
			}
		case "artifacts":
			j.ArtifactsSet = true
			for _, a := range p.pairs(f.val, fp, set("produces", "consumes"), nil) {
				if a.key == "produces" {
					j.Produces = p.strs(a.val, fp+".produces")
				} else {
					j.Consumes = p.strs(a.val, fp+".consumes")
				}
			}
		case "timeout-minutes":
			j.TimeoutMinutes = p.integer(f.val, fp)
		case "concurrency":
			c := &Concurrency{}
			if f.val.Kind == yaml.ScalarNode {
				c.Group = f.val.Value
			} else {
				for _, e := range p.pairs(f.val, fp, set("group", "cancel-in-progress"), nil) {
					if e.key == "group" {
						c.Group = p.str(e.val, fp+".group")
					} else {
						c.CancelInProgress = p.boolean(e.val, fp+".cancel-in-progress")
					}
				}
			}
			j.Concurrency = c
		case "outputs":
			j.Outputs = p.strMap(f.val, fp)
		case "env":
			j.Env = p.strMap(f.val, fp)
		case "continue-on-error":
			j.ContinueOnError = p.boolean(f.val, fp)
		case "permissions":
			j.PermsSet, j.PermsOK, j.Perms = p.perms(f.val, fp)
		case "steps":
			if f.val.Kind != yaml.SequenceNode {
				p.refuse(f.val, "yaml-shape", "%s must be a list", fp)
				continue
			}
			for i, s := range f.val.Content {
				j.Steps = append(j.Steps, p.step(s, fmt.Sprintf("%s[%d]", fp, i)))
			}
		}
	}
	return j
}

func (p *parser) step(n *yaml.Node, path string) *Step {
	s := &Step{Line: n.Line}
	for _, f := range p.pairs(n, path, stepAllowed, nil) {
		fp := path + "." + f.key
		switch f.key {
		case "id":
			s.ID = p.str(f.val, fp)
		case "name":
			s.Name = p.str(f.val, fp)
		case "if":
			s.If = p.str(f.val, fp)
		case "run":
			s.Run = p.str(f.val, fp)
		case "shell":
			s.Shell = p.str(f.val, fp)
		case "working-directory":
			s.WorkingDirectory = p.str(f.val, fp)
		case "uses":
			s.Uses = p.str(f.val, fp)
		case "with":
			s.With = p.strMap(f.val, fp)
		case "env":
			s.Env = p.strMap(f.val, fp)
		case "continue-on-error":
			s.ContinueOnError = p.boolean(f.val, fp)
		case "timeout-minutes":
			s.TimeoutMinutes = p.integer(f.val, fp)
		}
	}
	if (s.Run == "") == (s.Uses == "") {
		p.refuse(n, "yaml-shape", "%s needs exactly one of run or uses", path)
	}
	return s
}
