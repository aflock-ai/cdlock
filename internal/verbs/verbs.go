// Package verbs is the closed catalog of cdlock/* built-in steps. A verb is
// implemented by the cdlock runner, never fetched, and is the only kind of
// step a deploy job may contain.
package verbs

import "sort"

// Lane says where a verb may run.
type Lane int

const (
	Build Lane = 1 << iota
	Deploy
	Both = Build | Deploy
)

// Input is one with: key.
type Input struct {
	Required bool
	// Artifact means the value names an artifact the job produces or consumes.
	Artifact bool
	// Enum, when set, is the full list of accepted values.
	Enum []string
	Doc  string
}

// Verb is one built-in.
type Verb struct {
	Name   string
	Lane   Lane
	Inputs map[string]Input
	// Produces names the with: key whose artifact this verb creates (build lane).
	Produces string
	// Deploys marks verbs that change a target; a deploy job must verify and
	// approve before the first one.
	Deploys bool
	Doc     string
}

// Prefix is the uses: namespace of built-in verbs.
const Prefix = "cdlock/"

var catalog = map[string]Verb{}

func add(v Verb) { catalog[v.Name] = v }

func init() {
	art := Input{Required: true, Artifact: true, Doc: "artifact name"}
	target := Input{Required: true, Doc: "where it goes, e.g. prod-us-east-1/api"}
	add(Verb{Name: "verify", Lane: Deploy, Doc: "checks the artifact's build evidence against the signed policy",
		Inputs: map[string]Input{"artifact": art, "policy-step": {Doc: "a policy step whose evidence must verify"}}})
	add(Verb{Name: "approve", Lane: Deploy, Doc: "waits for the environment's quorum of signatures over the deploy intent",
		Inputs: map[string]Input{}})
	add(Verb{Name: "publish", Lane: Build, Produces: "artifact", Doc: "stores a file or directory as a content-addressed artifact",
		Inputs: map[string]Input{"artifact": art, "path": {Required: true}}})
	add(Verb{Name: "oci-publish", Lane: Build, Produces: "artifact",
		Doc:    "pushes an OCI layout tarball; computes its digest (cdlock digest), records it as the subject and outputs it as steps.<id>.outputs.digest",
		Inputs: map[string]Input{"artifact": art, "path": {Required: true}, "repository": {Required: true}}})
	add(Verb{Name: "render", Lane: Build, Produces: "artifact", Doc: "renders deploy manifests so deploy time takes no values or patches",
		Inputs: map[string]Input{"artifact": art, "path": {Required: true},
			"tool":   {Required: true, Enum: []string{"helm", "kustomize", "plain"}},
			"values": {Doc: "values file, read at build time only"}, "image": {Artifact: true, Doc: "image artifact; render rewrites the manifests' image references to repo@sha256:<its digest>"}}})
	add(Verb{Name: "oci-promote", Lane: Deploy, Deploys: true, Doc: "copies an image by digest to a release repository",
		Inputs: map[string]Input{"artifact": art, "to": {Required: true}}})
	add(Verb{Name: "k8s-promote", Lane: Deploy, Deploys: true, Doc: "writes a signed promotion record; the in-cluster promoter applies it",
		Inputs: map[string]Input{"manifests": art, "target": target}})
	add(Verb{Name: "aws-deploy", Lane: Deploy, Deploys: true, Doc: "the broker calls the AWS API for the service",
		Inputs: map[string]Input{"artifact": art, "target": target, "region": {Required: true},
			"service": {Required: true, Enum: []string{"ecs", "lambda", "s3", "cloudformation"}}}})
	add(Verb{Name: "gcp-deploy", Lane: Deploy, Deploys: true, Doc: "the broker calls the Google Cloud API for the service",
		Inputs: map[string]Input{"artifact": art, "target": target, "region": {Required: true},
			"service": {Required: true, Enum: []string{"cloud-run", "cloud-functions"}}}})
	add(Verb{Name: "azure-deploy", Lane: Deploy, Deploys: true, Doc: "the broker calls the Azure API for the service",
		Inputs: map[string]Input{"artifact": art, "target": target,
			"service": {Required: true, Enum: []string{"container-apps", "functions", "app-service"}}}})
	add(Verb{Name: "cf-worker-deploy", Lane: Deploy, Deploys: true, Doc: "uploads a Worker version and rolls it out in stages",
		Inputs: map[string]Input{"artifact": art, "target": target, "rollout": {Doc: "percent steps, e.g. 10,50,100"}}})
	add(Verb{Name: "terraform-plan", Lane: Deploy, Doc: "plans with a read-only role; the plan becomes the artifact to approve",
		Inputs: map[string]Input{"artifact": art, "target": target}})
	add(Verb{Name: "terraform-apply", Lane: Deploy, Deploys: true, Doc: "applies exactly the approved plan",
		Inputs: map[string]Input{"plan": {Required: true, Doc: "step id of the terraform-plan step"}, "target": target}})
	add(Verb{Name: "vm-deploy", Lane: Deploy, Deploys: true, Doc: "installs an artifact on hosts through the broker's host agent and restarts a unit",
		Inputs: map[string]Input{"artifact": art, "target": target, "unit": {Required: true}}})
}

// Lookup returns the verb for a uses: value of the form cdlock/<name>.
func Lookup(uses string) (Verb, bool) {
	if !IsVerbRef(uses) {
		return Verb{}, false
	}
	v, ok := catalog[uses[len(Prefix):]]
	return v, ok
}

// IsVerbRef reports whether uses names the cdlock/ namespace at all.
func IsVerbRef(uses string) bool {
	return len(uses) > len(Prefix) && uses[:len(Prefix)] == Prefix
}

// Names lists the catalog, sorted.
func Names() []string {
	var out []string
	for n := range catalog {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
