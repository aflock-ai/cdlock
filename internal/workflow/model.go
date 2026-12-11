// Package workflow parses the GitHub Actions subset pullgate accepts into a
// typed model. Parsing refuses anything it does not understand: unknown keys,
// YAML aliases and merge keys, duplicate keys, and shapes it cannot read.
package workflow

// Workflow is one parsed file. Jobs keep document order.
type Workflow struct {
	Path     string    `json:"-"`
	Name     string    `json:"name,omitempty"`
	On       Triggers  `json:"on"`
	PermsSet bool      `json:"-"` // permissions key present
	PermsOK  bool      `json:"-"` // permissions is {} (the only accepted value in the pullgate profile)
	Perms    []string  `json:"-"` // scope:level pairs, for the github profile
	Jobs     []*Job    `json:"jobs"`
	Lines    LineIndex `json:"-"`
}

// Triggers are the accepted events.
type Triggers struct {
	Push             *Filter   `json:"push,omitempty"`
	PullRequest      *Filter   `json:"pull_request,omitempty"`
	WorkflowDispatch *Dispatch `json:"workflow_dispatch,omitempty"`
	Schedule         []string  `json:"schedule,omitempty"`
}

// Filter is a push or pull_request filter.
type Filter struct {
	Branches []string `json:"branches,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Paths    []string `json:"paths,omitempty"`
}

// Dispatch holds typed workflow_dispatch inputs in document order.
type Dispatch struct {
	Inputs []*Input `json:"inputs,omitempty"`
}

// Input is one workflow_dispatch input.
type Input struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Default     string   `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// Job is one job.
type Job struct {
	ID              string            `json:"id"`
	Name            string            `json:"name,omitempty"`
	Needs           []string          `json:"needs,omitempty"`
	RunsOn          string            `json:"runs-on"`
	Environment     string            `json:"environment,omitempty"`
	If              string            `json:"if,omitempty"`
	Egress          []string          `json:"egress,omitempty"`
	EgressSet       bool              `json:"-"`
	Produces        []string          `json:"produces,omitempty"`
	Consumes        []string          `json:"consumes,omitempty"`
	ArtifactsSet    bool              `json:"-"`
	TimeoutMinutes  int               `json:"timeout-minutes,omitempty"`
	Concurrency     *Concurrency      `json:"concurrency,omitempty"`
	Outputs         map[string]string `json:"outputs,omitempty"`
	Env             map[string]string `json:"env,omitempty"`
	ContinueOnError bool              `json:"continue-on-error,omitempty"`
	PermsSet        bool              `json:"-"`
	PermsOK         bool              `json:"-"`
	Perms           []string          `json:"-"`
	Steps           []*Step           `json:"steps"`
	Line            int               `json:"-"`
}

// IsDeploy reports whether the job targets an environment.
func (j *Job) IsDeploy() bool { return j.Environment != "" }

// Concurrency is a job concurrency group.
type Concurrency struct {
	Group            string `json:"group"`
	CancelInProgress bool   `json:"cancel-in-progress,omitempty"`
}

// Step is one step. Exactly one of Run and Uses is set.
type Step struct {
	ID               string            `json:"id"`
	Name             string            `json:"name,omitempty"`
	If               string            `json:"if,omitempty"`
	Run              string            `json:"run,omitempty"`
	Shell            string            `json:"shell,omitempty"`
	WorkingDirectory string            `json:"working-directory,omitempty"`
	Uses             string            `json:"uses,omitempty"`
	With             map[string]string `json:"with,omitempty"`
	Env              map[string]string `json:"env,omitempty"`
	ContinueOnError  bool              `json:"continue-on-error,omitempty"`
	TimeoutMinutes   int               `json:"timeout-minutes,omitempty"`
	Line             int               `json:"-"`
}

// IsDeployFile reports whether any job targets an environment.
func (w *Workflow) IsDeployFile() bool {
	for _, j := range w.Jobs {
		if j.IsDeploy() {
			return true
		}
	}
	return false
}

// Job returns the job with id, or nil.
func (w *Workflow) Job(id string) *Job {
	for _, j := range w.Jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

// LineIndex maps a dotted key path (jobs.build.runs-on) to its line.
type LineIndex map[string]int

// At returns the line for path, falling back to its closest recorded parent.
func (l LineIndex) At(path string) int {
	for {
		if n, ok := l[path]; ok {
			return n
		}
		i := lastDot(path)
		if i < 0 {
			return 1
		}
		path = path[:i]
	}
}

func lastDot(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return i
		}
	}
	return -1
}
