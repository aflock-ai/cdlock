// Package check applies cdlock's rules to a parsed workflow.
package check

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/aflock-ai/cdlock/internal/diag"
	"github.com/aflock-ai/cdlock/internal/expr"
	"github.com/aflock-ai/cdlock/internal/verbs"
	"github.com/aflock-ai/cdlock/internal/workflow"
)

// Profile selects the rule set.
type Profile string

const (
	// Cdlock is the full subset run by cdlock runners.
	Cdlock Profile = "cdlock"
	// GitHub lints ordinary GitHub Actions deploy workflows: runner classes,
	// verbs and egress do not exist there, everything else still applies.
	GitHub Profile = "github"
)

var (
	idRe     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
	sha40Re  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	hostRe   = regexp.MustCompile(`^(\*\.)?([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,63}(:[0-9]{1,5})?$`)
	globRe   = regexp.MustCompile(`[*?\[\]!]`)
	// A deploy job that builds or installs runs code from outside the
	// signed artifact while it holds the credential.
	buildRe        = regexp.MustCompile(`(?m)(^|[\s;&|(])(npm|npx|yarn|pnpm|pip3?|pipx|poetry|gem|bundle|cargo|mvn|gradle|make|apt-get|apt|apk|yum|dnf|brew|docker\s+build|docker\s+buildx|go\s+(build|install|get|run|generate))(\s|$)`)
	tfInitRe       = regexp.MustCompile(`(?m)(^|[\s;&|(])terraform\s+(-chdir=\S+\s+)?init(\s|$)`)
	exactVersionRe = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+$`)
	// Inputs and variable names that carry long-lived cloud keys.
	staticKeyWith = map[string]bool{"aws-access-key-id": true, "aws-secret-access-key": true, "aws_access_key": true, "aws_secret_key": true,
		"aws_access_key_id": true, "aws_secret_access_key": true, "credentials_json": true, "creds": true, "client-secret": true}
	// Piping a download into a shell runs code nobody reviewed or pinned.
	pipeShellRe = regexp.MustCompile(`(curl|wget)\b[^\n|]*\|\s*(sudo\s+)?(ba|z|da)?sh\b`)
	// A job deploys if it logs in to a cloud or calls a deploy action or
	// command, whether or not it declares environment:.
	deployUses = []string{"aws-actions/configure-aws-credentials", "aws-actions/amazon-ecs-deploy-task-definition",
		"google-github-actions/auth", "google-github-actions/deploy-cloudrun", "google-github-actions/deploy-appengine",
		"google-github-actions/get-gke-credentials", "azure/login", "azure/webapps-deploy", "azure/container-apps-deploy-action",
		"azure/k8s-deploy", "azure/k8s-set-context", "cloudflare/wrangler-action", "einaregilsson/beanstalk-deploy",
		"akhileshns/heroku-deploy", "superfly/flyctl-actions", "amondnet/vercel-action", "appleboy/ssh-action", "appleboy/scp-action"}
	// deployFlags: the flags a tool takes before its subcommand on the same
	// line (-n prod, --namespace=prod, --context "prod east", -chdir=infra,
	// --insecure), so kubectl -n prod apply deploys as kubectl apply does.
	deployFlags  = `(?:[ \t]+-{1,2}[\w.-]+(?:=(?:"[^"\n]*"|'[^'\n]*'|\S+)|[ \t]+(?:"[^"\n]*"|'[^'\n]*'|[^\s-]\S*))?)*`
	deployRunRe  = regexp.MustCompile(`(?m)\b(kubectl` + deployFlags + `\s+(apply|set\s+image|rollout\s+restart)|helm` + deployFlags + `\s+(upgrade|install)\b|aws` + deployFlags + `\s+(ecs\s+update-service|lambda\s+update-function-code|s3\s+sync|elasticbeanstalk\s+update-environment|cloudformation\s+deploy)|gcloud` + deployFlags + `\s+(run\s+deploy|app\s+deploy)|az` + deployFlags + `\s+(webapp|containerapp)\s+(update|deploy|create|config)|wrangler` + deployFlags + `\s+deploy|terraform` + deployFlags + `\s+apply|flyctl` + deployFlags + `\s+deploy|fly` + deployFlags + `\s+deploy|vercel` + deployFlags + `\s+deploy|heroku` + deployFlags + `\s+container:release|git` + deployFlags + `\s+push\s+heroku)`)
	staticKeyEnv = regexp.MustCompile(`(?i)(ACCESS_KEY_ID|SECRET_ACCESS_KEY|SERVICE_ACCOUNT_KEY|GOOGLE_CREDENTIALS|CLIENT_SECRET|AZURE_CREDENTIALS)`)
)

var buildClasses = map[string]bool{"cdlock/hermetic": true, "cdlock/build": true}

type checker struct {
	w       *workflow.Workflow
	profile Profile
	fs      []diag.Finding
}

func (c *checker) refuse(line int, code, format string, a ...any) {
	c.fs = append(c.fs, diag.Finding{Code: code, Message: fmt.Sprintf(format, a...), File: c.w.Path, Line: line})
}

// File parses a workflow and runs every rule for profile, returning the
// workflow (nil if it did not parse) and all findings, sorted. The github
// profile lints workflows as GitHub runs them, so it drops the findings that
// only say a key, context or function GitHub accepts is outside the cdlock
// subset (key-not-in-subset, expression-unknown); its security rules stay.
func File(path string, data []byte, profile Profile) (*workflow.Workflow, []diag.Finding) {
	w, fs := workflow.Parse(path, data)
	if w != nil {
		fs = append(fs, Workflow(w, profile)...)
	}
	if profile == GitHub {
		kept := fs[:0]
		for _, f := range fs {
			// Triggers outside the cdlock subset are refused only when they
			// are dangerous (pull_request_target, workflow_run): those
			// carry their own reason, the rest say "is not in the subset".
			unknownTrigger := f.Code == "trigger-forbidden" && strings.HasSuffix(f.Message, "is not in the subset")
			if f.Code != "key-not-in-subset" && f.Code != "expression-unknown" && !unknownTrigger {
				kept = append(kept, f)
			}
		}
		fs = kept
	}
	diag.Sort(fs)
	return w, fs
}

// deployReason says why a job deploys though it declares no environment:
// (the cloud login, deploy action or command it uses), or "" if it doesn't.
func deployReason(j *workflow.Job) string {
	for _, s := range j.Steps {
		name, _, _ := strings.Cut(strings.ToLower(s.Uses), "@")
		for _, d := range deployUses {
			if name == d {
				return s.Uses
			}
		}
		if m := deployRunRe.FindString(s.Run); m != "" {
			return strings.Join(strings.Fields(m), " ")
		}
	}
	return ""
}

// deploying: the job declares environment:, or (github profile) it deploys
// without one. The deploy-job rules apply to both.
func (c *checker) deploying(j *workflow.Job) bool {
	return j.IsDeploy() || c.profile == GitHub && deployReason(j) != ""
}

// selfHosted reports a runs-on that names the self-hosted label.
func selfHosted(runsOn string) bool {
	for _, l := range strings.Split(runsOn, ",") {
		if strings.EqualFold(strings.TrimSpace(l), "self-hosted") {
			return true
		}
	}
	return false
}

// deployFile: some job in the file deploys.
func (c *checker) deployFile() bool {
	for _, j := range c.w.Jobs {
		if c.deploying(j) {
			return true
		}
	}
	return false
}

// Workflow runs every rule for profile and returns the findings, sorted.
func Workflow(w *workflow.Workflow, profile Profile) []diag.Finding {
	c := &checker{w: w, profile: profile}
	c.workflow()
	for _, j := range w.Jobs {
		c.job(j)
	}
	diag.Sort(c.fs)
	return c.fs
}

func (c *checker) workflow() {
	w := c.w
	deploy := c.deployFile()
	c.perms(w.PermsSet, w.PermsOK, w.Perms, w.Lines.At("permissions"), false, true)
	c.text(w.Name, w.Lines.At("name"), nil, nil)
	if deploy && w.On.PullRequest != nil {
		c.refuse(w.Lines.At("on.pull_request"), "pull-request-in-deploy-file",
			"a file with a deploy job never runs on pull requests; move PR checks to their own file")
	}
	if p := w.On.Push; p != nil && deploy {
		if len(p.Branches) == 0 && len(p.Tags) == 0 {
			c.refuse(w.Lines.At("on.push"), "push-unscoped", "a deploy file's push trigger names its branches or tags")
		}
		for _, b := range append(append([]string{}, p.Branches...), p.Tags...) {
			if globRe.MatchString(b) {
				c.refuse(w.Lines.At("on.push"), "push-glob", "deploy refs are literal; %q is a pattern", b)
			}
		}
	}
	if d := w.On.WorkflowDispatch; d != nil {
		for _, in := range d.Inputs {
			c.input(in)
		}
	}
}

func (c *checker) input(in *workflow.Input) {
	line := c.w.Lines.At("on.workflow_dispatch.inputs." + in.Name)
	ok := map[string]bool{"boolean": true, "choice": true, "digest": true, "semver": true}
	if c.profile == GitHub {
		ok = map[string]bool{"boolean": true, "choice": true, "string": true, "number": true, "environment": true}
	}
	if !ok[in.Type] {
		c.refuse(line, "input-type", "input %s has type %q; accepted: %s", in.Name, in.Type, keys(ok))
	}
	if in.Type == "choice" && len(in.Options) == 0 {
		c.refuse(line, "input-type", "choice input %s lists no options", in.Name)
	}
}

func keys(m map[string]bool) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// perms enforces permissions. In the cdlock profile only {} is accepted. In
// the github profile the scopes a deploy needs are accepted, and only there.
func (c *checker) perms(set, empty bool, grants []string, line int, deployJob, top bool) {
	if c.profile == Cdlock {
		if set && !empty {
			c.refuse(line, "permissions-not-empty", "permissions must be {}; under the cdlock profile a job's capabilities come from its declared verbs and environment, not a token")
		}
		return
	}
	if top && !set {
		c.refuse(line, "permissions-missing", "set top-level permissions; the legacy default token can write to the repository")
		return
	}
	allowed := map[string]bool{"contents:read": true, "packages:read": true, "actions:read": true}
	if !top {
		allowed["packages:write"] = true
		// Any job may mint an OIDC token (signing a build needs one). A cloud
		// role is only safe if its trust policy pins the deploy environment,
		// which `cdlock trust` checks; a build job never carries one.
		allowed["id-token:write"] = true
		if deployJob {
			allowed["deployments:write"] = true
			allowed["contents:write"] = true // publishing a release is a deploy
		}
	}
	for _, g := range grants {
		if strings.HasSuffix(g, ":none") {
			continue // grants nothing
		}
		if !allowed[g] {
			where := "this job"
			if top {
				where = "the whole workflow; grant write scopes on the job that needs them"
			}
			c.refuse(line, "permissions-broad", "permission %s is broader than %s", g, where)
		}
	}
}

func (c *checker) job(j *workflow.Job) {
	w := c.w
	path := "jobs." + j.ID
	if !idRe.MatchString(j.ID) {
		c.refuse(j.Line, "job-id-invalid", "job id %q must be an identifier", j.ID)
	}
	for _, n := range j.Needs {
		if w.Job(n) == nil {
			c.refuse(w.Lines.At(path+".needs"), "needs-unknown", "job %s needs %s, which does not exist", j.ID, n)
		}
	}
	if c.cycle(j.ID, j.ID, map[string]bool{}) {
		c.refuse(j.Line, "needs-cycle", "job %s depends on itself", j.ID)
	}
	c.perms(j.PermsSet, j.PermsOK, j.Perms, w.Lines.At(path+".permissions"), j.IsDeploy(), false)
	c.text(j.Name, w.Lines.At(path+".name"), j, nil)
	c.cond(j.If, w.Lines.At(path+".if"), j, nil)
	for k, v := range j.Env {
		line := w.Lines.At(path + ".env." + k)
		// A deploy job's own env: is the deploy job: its secrets can be
		// environment secrets. Long-lived cloud keys are still refused.
		c.textCtx(v, line, j, nil, c.profile == GitHub && j.IsDeploy())
		if c.profile == GitHub && c.deploying(j) && staticKeyEnv.MatchString(k) && strings.Contains(v, "secrets.") {
			c.refuse(line, "static-cloud-key", "env %s passes a long-lived cloud key; use OIDC so a stolen value expires in minutes", k)
		}
	}
	// Outputs are evaluated after the last step, so they may read any step.
	all := map[string]bool{}
	for _, s := range j.Steps {
		all[s.ID] = true
	}
	for k, v := range j.Outputs {
		c.text(v, w.Lines.At(path+".outputs."+k), j, all)
	}
	if j.Concurrency != nil {
		c.text(j.Concurrency.Group, w.Lines.At(path+".concurrency"), j, nil)
	}

	if c.profile == GitHub && !j.IsDeploy() {
		if why := deployReason(j); why != "" {
			c.refuse(j.Line, "deploy-no-environment", "job %s deploys (%s) but declares no environment:, so no required reviewer gates it, a cloud's OIDC trust cannot pin an environment, and any secret it reads is a repository secret any branch can read; give it environment: with required reviewers", j.ID, why)
		}
	}
	if c.profile == GitHub && c.deploying(j) && selfHosted(j.RunsOn) {
		c.refuse(w.Lines.At(path+".runs-on"), "runs-on-self-hosted", "deploy job %s runs on a self-hosted runner (%s); a runner host that outlives the job keeps what one job leaves for the next, and Shai-Hulud registered infected machines as runners; deploy from a GitHub-hosted runner, or an ephemeral runner that serves one job", j.ID, j.RunsOn)
	}
	if c.profile == GitHub {
		if j.EgressSet {
			c.refuse(w.Lines.At(path+".egress"), "unknown-key", "egress is a cdlock key; GitHub rejects it")
		}
		if j.ArtifactsSet {
			c.refuse(w.Lines.At(path+".artifacts"), "unknown-key", "artifacts is a cdlock key; GitHub rejects it")
		}
	} else {
		c.cdlockJob(j, path)
	}

	if j.IsDeploy() {
		if j.ContinueOnError {
			c.refuse(w.Lines.At(path+".continue-on-error"), "deploy-continue-on-error", "a deploy job never continues past an error")
		}
		if j.Concurrency != nil && j.Concurrency.CancelInProgress {
			c.refuse(w.Lines.At(path+".concurrency"), "deploy-concurrency-cancel", "cancelling a deploy mid-flight leaves the target half-applied; use cancel-in-progress: false")
		}
	}

	ids := map[string]bool{}
	for i, s := range j.Steps {
		c.step(j, s, i, ids)
		if s.ID != "" {
			ids[s.ID] = true
		}
	}
	if c.profile == Cdlock && j.IsDeploy() {
		c.deployOrder(j)
	}
}

func (c *checker) cycle(start, at string, seen map[string]bool) bool {
	j := c.w.Job(at)
	if j == nil || seen[at] {
		return false
	}
	seen[at] = true
	for _, n := range j.Needs {
		if n == start || c.cycle(start, n, seen) {
			return true
		}
	}
	return false
}

func (c *checker) cdlockJob(j *workflow.Job, path string) {
	w := c.w
	line := w.Lines.At(path + ".runs-on")
	if j.IsDeploy() {
		if j.RunsOn != "cdlock/deploy" {
			c.refuse(line, "runs-on-class", "deploy job %s runs on cdlock/deploy, not %q", j.ID, j.RunsOn)
		}
		if len(j.Egress) > 0 {
			c.refuse(w.Lines.At(path+".egress"), "deploy-egress", "a deploy job declares no egress; its deploy verbs are its only network access")
		}
		if len(j.Consumes) == 0 {
			c.refuse(j.Line, "deploy-no-artifact", "deploy job %s consumes no artifact; it deploys only verified build outputs", j.ID)
		}
		if len(j.Produces) > 0 {
			c.refuse(w.Lines.At(path+".artifacts"), "deploy-produces", "a deploy job produces nothing; build in a build job")
		}
	} else if !buildClasses[j.RunsOn] {
		c.refuse(line, "runs-on-class", "build job %s runs on cdlock/hermetic or cdlock/build, not %q", j.ID, j.RunsOn)
	}
	for _, h := range j.Egress {
		if !hostRe.MatchString(h) {
			c.refuse(w.Lines.At(path+".egress"), "egress-invalid", "egress entry %q is not a host name", h)
		}
	}
	for _, a := range j.Consumes {
		if !c.producedUpstream(j, a) {
			c.refuse(w.Lines.At(path+".artifacts"), "artifact-unproduced", "job %s consumes %s, which no job it needs produces", j.ID, a)
		}
	}
	for _, a := range j.Produces {
		if !c.publishes(j, a) {
			c.refuse(w.Lines.At(path+".artifacts"), "artifact-unpublished", "job %s declares %s but no step publishes it", j.ID, a)
		}
	}
}

func (c *checker) producedUpstream(j *workflow.Job, a string) bool {
	for _, n := range j.Needs {
		if u := c.w.Job(n); u != nil && contains(u.Produces, a) {
			return true
		}
	}
	return false
}

func (c *checker) publishes(j *workflow.Job, a string) bool {
	for _, s := range j.Steps {
		if v, ok := verbs.Lookup(s.Uses); ok && v.Produces != "" && s.With[v.Produces] == a {
			return true
		}
	}
	return false
}

func (c *checker) deployOrder(j *workflow.Job) {
	verified, approved := false, false
	for _, s := range j.Steps {
		v, ok := verbs.Lookup(s.Uses)
		if !ok {
			continue
		}
		switch v.Name {
		case "verify":
			verified = true
		case "approve":
			approved = true
		}
		if v.Deploys {
			if !verified {
				c.refuse(s.Line, "deploy-missing-verify", "%s runs before cdlock/verify", s.Uses)
			}
			if !approved {
				c.refuse(s.Line, "deploy-missing-approve", "%s runs before cdlock/approve", s.Uses)
			}
			return
		}
	}
}

func (c *checker) step(j *workflow.Job, s *workflow.Step, i int, earlier map[string]bool) {
	deployFile := c.deployFile()
	switch {
	case s.ID == "" && c.profile == GitHub:
		// Ids name policy steps; the github profile never transposes, and
		// most existing workflows have none.
	case s.ID == "":
		c.refuse(s.Line, "step-id-missing", "step %d of job %s needs an id; policy step names are built from it", i+1, j.ID)
	case !idRe.MatchString(s.ID):
		c.refuse(s.Line, "step-id-invalid", "step id %q must be an identifier", s.ID)
	case earlier[s.ID]:
		c.refuse(s.Line, "step-id-duplicate", "step id %s repeats in job %s", s.ID, j.ID)
	}
	c.text(s.Name, s.Line, j, earlier)
	c.cond(s.If, s.Line, j, earlier)
	secretsOK := c.profile == GitHub && j.IsDeploy()
	for _, v := range s.Env {
		c.textCtx(v, s.Line, j, earlier, secretsOK)
	}
	for _, v := range s.With {
		c.textCtx(v, s.Line, j, earlier, secretsOK)
	}
	if c.deploying(j) && s.ContinueOnError {
		c.refuse(s.Line, "deploy-continue-on-error", "a deploy step never continues past an error")
	}

	if c.profile == GitHub && c.deploying(j) {
		for k, v := range s.With {
			if staticKeyWith[k] && strings.Contains(v, "secrets.") {
				c.refuse(s.Line, "static-cloud-key", "with.%s passes a long-lived cloud key; use OIDC so a stolen value expires in minutes", k)
			}
		}
		for k, v := range s.Env {
			if staticKeyEnv.MatchString(k) && strings.Contains(v, "secrets.") {
				c.refuse(s.Line, "static-cloud-key", "env %s passes a long-lived cloud key; use OIDC so a stolen value expires in minutes", k)
			}
		}
		if s.Run != "" && (buildRe.MatchString(s.Run) || pipeShellRe.MatchString(s.Run)) {
			c.refuse(s.Line, "deploy-build", "a deploy job builds or installs nothing while it holds the credential; build in another job and hand over the artifact")
		}
		// Terraform providers are code that runs beside the credential. A
		// deploy job installs exactly the providers the committed lock file
		// names, never newer ones (HashiCorp, HCSEC-2026-64: pin, commit
		// .terraform.lock.hcl, init -lockfile=readonly, never -upgrade).
		if s.Run != "" && tfInitRe.MatchString(s.Run) {
			if strings.Contains(s.Run, "-upgrade") {
				c.refuse(s.Line, "terraform-upgrade", "terraform init -upgrade in a deploy job installs whatever provider versions are newest at run time; commit .terraform.lock.hcl and upgrade in a reviewed pull request")
			}
			if !strings.Contains(s.Run, "-lockfile=readonly") {
				c.refuse(s.Line, "terraform-lockfile", "terraform init in a deploy job needs -lockfile=readonly, so it installs only the provider hashes the committed .terraform.lock.hcl names")
			}
		}
		if strings.HasPrefix(s.Uses, "hashicorp/setup-terraform@") && !exactVersionRe.MatchString(s.With["terraform_version"]) {
			c.refuse(s.Line, "terraform-version-unpinned", "hashicorp/setup-terraform needs an exact terraform_version (for example 1.9.8); an absent, latest or ranged version changes the binary between runs")
		}
	}
	if s.Run != "" {
		if c.profile == Cdlock && s.Shell != "" && s.Shell != "bash" && s.Shell != "sh" {
			c.refuse(s.Line, "shell-unsupported", "shell %q cannot be pinned; use bash or sh", s.Shell)
		}
		if strings.Contains(s.Run, "${{") {
			c.refuse(s.Line, "run-interpolation", "${{ }} in run: is expanded before the shell parses it; pass the value through env: and read \"$NAME\"")
			// Still name what is being interpolated: event text and secrets are
			// the difference between a style problem and a breach.
			c.text(s.Run, s.Line, j, earlier)
		}
		if c.profile == Cdlock && j.IsDeploy() {
			c.refuse(s.Line, "deploy-step-forbidden", "a deploy job runs only cdlock/* verbs; run: belongs in a build job")
		}
		return
	}
	c.uses(j, s, deployFile)
}

func (c *checker) uses(j *workflow.Job, s *workflow.Step, deployFile bool) {
	u := s.Uses
	switch {
	case verbs.IsVerbRef(u):
		if c.profile == GitHub {
			c.refuse(s.Line, "verb-unavailable", "%s runs only on cdlock runners", u)
			return
		}
		c.verb(j, s)
		return
	case strings.HasPrefix(u, "docker://"):
		c.refuse(s.Line, "container-forbidden", "docker:// steps cannot run hardened")
		return
	case strings.HasPrefix(u, "./"):
		if c.profile == Cdlock && j.IsDeploy() {
			c.refuse(s.Line, "deploy-step-forbidden", "a deploy job runs only cdlock/* verbs; %s is repository code", u)
		}
		return
	}
	name, ref, ok := strings.Cut(u, "@")
	if !ok || !(sha40Re.MatchString(ref) || digestRe.MatchString(ref)) {
		c.refuse(s.Line, "uses-unpinned", "%s is not pinned to a full commit SHA; tags and branches move", u)
	}
	if c.profile == Cdlock && j.IsDeploy() {
		c.refuse(s.Line, "deploy-step-forbidden", "a deploy job runs only cdlock/* verbs, not %s", name)
	}
	lname := strings.ToLower(name)
	if deployFile && (lname == "actions/cache" || strings.HasPrefix(lname, "actions/cache/") || s.With["cache"] != "" && s.With["cache"] != "false") {
		c.refuse(s.Line, "cache-in-deploy-file", "caches in a deploy file let a lower-trust run plant code a release restores (Ultralytics, mistralai)")
	}
	if lname == "actions/upload-artifact" || lname == "actions/download-artifact" {
		if c.profile == Cdlock {
			c.refuse(s.Line, "artifact-action", "use artifacts: and cdlock/publish; artifacts are content-addressed and verified")
		}
	}
	if lname == "actions/checkout" && c.profile == GitHub && c.deploying(j) {
		c.refuse(s.Line, "deploy-checkout", "a deploy job takes a built artifact, not the repository: checked-out code would run beside the credential")
	}
	if lname == "actions/checkout" && c.profile == GitHub && s.With["persist-credentials"] != "false" {
		c.refuse(s.Line, "checkout-persist-credentials", "actions/checkout writes the token into .git/config; set persist-credentials: false (ArtiPACKED)")
	}
}

func (c *checker) verb(j *workflow.Job, s *workflow.Step) {
	v, ok := verbs.Lookup(s.Uses)
	if !ok {
		c.refuse(s.Line, "verb-unknown", "%s is not a cdlock verb; known: %s", s.Uses, strings.Join(verbs.Names(), ", "))
		return
	}
	lane := verbs.Build
	if j.IsDeploy() {
		lane = verbs.Deploy
	}
	if v.Lane&lane == 0 {
		where := "build"
		if j.IsDeploy() {
			where = "deploy"
		}
		c.refuse(s.Line, "verb-lane", "cdlock/%s cannot run in a %s job", v.Name, where)
	}
	for k := range s.With {
		if _, ok := v.Inputs[k]; !ok {
			c.refuse(s.Line, "verb-input-unknown", "cdlock/%s takes no input %s", v.Name, k)
		}
	}
	for k, in := range v.Inputs {
		val, set := s.With[k]
		if in.Required && !set {
			c.refuse(s.Line, "verb-input-missing", "cdlock/%s needs with.%s", v.Name, k)
			continue
		}
		if set && len(in.Enum) > 0 && !contains(in.Enum, val) {
			c.refuse(s.Line, "verb-input-invalid", "cdlock/%s with.%s is %q; accepted: %s", v.Name, k, val, strings.Join(in.Enum, ", "))
		}
		if set && in.Artifact && !contains(j.Produces, val) && !contains(j.Consumes, val) {
			c.refuse(s.Line, "artifact-undeclared", "cdlock/%s names artifact %s, which job %s neither produces nor consumes", v.Name, val, j.ID)
		}
	}
	if v.Name == "terraform-apply" {
		if !c.earlierVerb(j, s, s.With["plan"], "terraform-plan") {
			c.refuse(s.Line, "verb-input-invalid", "with.plan must name an earlier cdlock/terraform-plan step")
		}
	}
}

func (c *checker) earlierVerb(j *workflow.Job, s *workflow.Step, id, verb string) bool {
	for _, e := range j.Steps {
		if e == s {
			return false
		}
		if v, ok := verbs.Lookup(e.Uses); ok && e.ID == id && v.Name == verb {
			return true
		}
	}
	return false
}

// cond validates an if: value, which GitHub reads as an expression even
// without ${{ }}.
func (c *checker) cond(s string, line int, j *workflow.Job, earlier map[string]bool) {
	if s == "" {
		return
	}
	if !strings.Contains(s, "${{") {
		s = "${{ " + s + " }}"
	}
	c.text(s, line, j, earlier)
}

func (c *checker) text(s string, line int, j *workflow.Job, earlier map[string]bool) {
	c.textCtx(s, line, j, earlier, false)
}

func (c *checker) textCtx(s string, line int, j *workflow.Job, earlier map[string]bool, secretsOK bool) {
	for _, body := range expr.Find(s) {
		refs, probs := expr.Validate(body, expr.Context{AllowSecrets: secretsOK})
		for _, p := range probs {
			msg := p.Message
			if p.Code == "secrets-reference" && c.profile == GitHub && strings.HasPrefix(msg, "secrets.GITHUB_TOKEN:") {
				continue // the job's own token, the same as github.token, which permissions: scopes
			}
			if p.Code == "secrets-reference" && c.profile == GitHub {
				// A repository secret is readable by any workflow pushed to any
				// branch, whatever permissions it declares (HashiCorp,
				// HCSEC-2026-64). Reading it only in a job with environment:
				// lets it be an environment secret behind a reviewer.
				name := strings.SplitN(msg, ":", 2)[0]
				msg = name + ": read outside a deploy job (one with environment:); a workflow pushed to any branch can read a repository secret, so store it as an environment secret behind a required reviewer and read it only there, or replace it with OIDC"
			}
			c.refuse(line, p.Code, "%s", msg)
		}
		for _, r := range refs {
			c.ref(r, line, j, earlier)
		}
	}
}

func (c *checker) ref(r expr.Ref, line int, j *workflow.Job, earlier map[string]bool) {
	switch r[0] {
	case "needs":
		if j == nil || !contains(j.Needs, r[1]) {
			c.refuse(line, "expression-needs-undeclared", "needs.%s is read but not listed in needs", r[1])
		}
	case "steps":
		if earlier == nil || !earlier[r[1]] {
			c.refuse(line, "expression-step-unknown", "steps.%s is not an earlier step of this job", r[1])
		}
	case "inputs":
		d := c.w.On.WorkflowDispatch
		found := false
		if d != nil {
			for _, in := range d.Inputs {
				found = found || in.Name == r[1]
			}
		}
		if !found {
			c.refuse(line, "input-unknown", "inputs.%s is not a declared workflow_dispatch input", r[1])
		}
	}
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
