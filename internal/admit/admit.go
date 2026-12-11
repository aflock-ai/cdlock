// Package admit decides whether a workload may run in a namespace: every
// container image must be pinned by digest, and that digest must verify
// against the signed cdlock policy of the namespace's environment.
//
// It is the in-cluster half of cdlock. It needs no Kubernetes API access:
// everything it decides on arrives in the request.
package admit

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Verifier checks one image digest against one policy. Implementations must
// treat every error as a refusal.
type Verifier interface {
	Verify(ctx context.Context, policy, digest string) error
}

// Namespace binds a namespace to the policy its workloads must satisfy.
type Namespace struct {
	Environment string `json:"environment"`
	Policy      string `json:"policy"`
}

// Config is the verifier's configuration file.
type Config struct {
	// Namespaces maps a namespace to its environment and policy.
	Namespaces map[string]Namespace `json:"namespaces"`
	// Policies maps a policy name to the path of its signed DSSE envelope.
	Policies map[string]string `json:"policies"`
	// PolicyKeys are PEM public keys; a policy envelope must verify under one.
	PolicyKeys []string `json:"policyKeys"`
	// Archivista is where evidence is read from.
	Archivista string `json:"archivista"`
	// ArchivistaTokenFile, when set, holds a bearer token for Archivista.
	ArchivistaTokenFile string `json:"archivistaTokenFile,omitempty"`
	// ArchivistaTokenEnv, when set, names an environment variable holding the
	// token (the GitHub Action's verify mode; nothing is written to disk).
	ArchivistaTokenEnv string `json:"-"`
	// CacheSeconds bounds how long a decision is reused. Default 60.
	CacheSeconds int `json:"cacheSeconds,omitempty"`
	// Exempt images (exact digest references) skip verification, e.g. the
	// verifier's own image. Keep this list short and reviewed.
	Exempt []string `json:"exempt,omitempty"`
}

// ImageVerdict is the decision for one image.
type ImageVerdict struct {
	Image   string `json:"image"`
	Allowed bool   `json:"allowed"`
	Code    string `json:"code,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// Decision is the decision for a workload.
type Decision struct {
	Allowed bool           `json:"allowed"`
	Images  []ImageVerdict `json:"images"`
}

// Message summarises refusals for an admission response.
func (d Decision) Message() string {
	var parts []string
	for _, v := range d.Images {
		if !v.Allowed {
			parts = append(parts, fmt.Sprintf("%s: %s: %s", v.Image, v.Code, v.Reason))
		}
	}
	return strings.Join(parts, "; ")
}

// Decider applies a Config with a Verifier and caches results.
type Decider struct {
	cfg Config
	v   Verifier
	now func() time.Time

	mu    sync.Mutex
	cache map[string]cached
	// slots bounds concurrent verifications, so a flood of requests cannot
	// fan out into unbounded evidence lookups.
	slots chan struct{}
}

// failureTTL is how long a refusal is reused: short, so a deploy whose
// evidence lands a moment later is not held up for the full cache period.
const failureTTL = 10 * time.Second

// maxConcurrent bounds verifications in flight per replica.
const maxConcurrent = 16

type cached struct {
	err error
	at  time.Time
}

// NewDecider returns a decider.
func NewDecider(cfg Config, v Verifier) *Decider {
	if cfg.CacheSeconds <= 0 {
		cfg.CacheSeconds = 60
	}
	return &Decider{cfg: cfg, v: v, now: time.Now, cache: map[string]cached{}, slots: make(chan struct{}, maxConcurrent)}
}

var digestRe = regexp.MustCompile(`^[^@\s]+@sha256:([0-9a-f]{64})$`)

// Decide decides for the images a workload in namespace would run.
func (d *Decider) Decide(ctx context.Context, namespace string, images []string) Decision {
	dec := Decision{Allowed: true}
	ns, mapped := d.cfg.Namespaces[namespace]
	for _, img := range uniq(images) {
		v := d.image(ctx, ns, mapped, namespace, img)
		dec.Allowed = dec.Allowed && v.Allowed
		dec.Images = append(dec.Images, v)
	}
	if len(dec.Images) == 0 {
		dec.Allowed = false
		dec.Images = []ImageVerdict{{Code: "no-images", Reason: "the request names no container images"}}
	}
	return dec
}

func (d *Decider) image(ctx context.Context, ns Namespace, mapped bool, namespace, img string) ImageVerdict {
	v := ImageVerdict{Image: img}
	for _, e := range d.cfg.Exempt {
		if e == img {
			v.Allowed, v.Code, v.Reason = true, "exempt", "listed in the verifier's exempt images"
			return v
		}
	}
	if !mapped {
		v.Code, v.Reason = "namespace-unmapped", fmt.Sprintf("namespace %s has no cdlock policy", namespace)
		return v
	}
	m := digestRe.FindStringSubmatch(img)
	if m == nil {
		v.Code, v.Reason = "image-not-digest", "images run by digest (repo@sha256:...); a tag can be moved after verification"
		return v
	}
	if err := d.verify(ctx, ns.Policy, m[1]); err != nil {
		v.Code, v.Reason = "evidence-refused", fmt.Sprintf("policy %s (environment %s): %v", ns.Policy, ns.Environment, err)
		return v
	}
	v.Allowed = true
	return v
}

func (d *Decider) verify(ctx context.Context, policy, digest string) error {
	key := policy + "\x00" + digest
	ttl := time.Duration(d.cfg.CacheSeconds) * time.Second
	d.mu.Lock()
	if c, ok := d.cache[key]; ok {
		limit := ttl
		if c.err != nil && failureTTL < ttl {
			limit = failureTTL
		}
		if d.now().Sub(c.at) < limit {
			d.mu.Unlock()
			return c.err
		}
	}
	d.mu.Unlock()
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	case <-ctx.Done():
		return fmt.Errorf("verifier busy: %w", ctx.Err())
	}
	err := d.v.Verify(ctx, policy, digest)
	d.mu.Lock()
	if len(d.cache) > 4096 {
		d.cache = map[string]cached{} // bounded: never grows with request volume
	}
	d.cache[key] = cached{err: err, at: d.now()}
	d.mu.Unlock()
	return err
}

func uniq(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

// PodImages returns every image a workload object would run. It reads Pods
// and every built-in kind with a pod template; anything else returns ok=false.
func PodImages(kind string, object json.RawMessage) ([]string, bool, error) {
	var obj map[string]any
	if err := json.Unmarshal(object, &obj); err != nil {
		return nil, false, err
	}
	var spec any
	switch kind {
	case "Pod":
		spec = dig(obj, "spec")
	case "Deployment", "StatefulSet", "DaemonSet", "ReplicaSet", "Job", "ReplicationController":
		spec = dig(obj, "spec", "template", "spec")
	case "CronJob":
		spec = dig(obj, "spec", "jobTemplate", "spec", "template", "spec")
	default:
		return nil, false, nil
	}
	ps, ok := spec.(map[string]any)
	if !ok {
		return nil, true, fmt.Errorf("%s has no pod spec", kind)
	}
	var out []string
	for _, field := range []string{"initContainers", "containers", "ephemeralContainers"} {
		list, _ := ps[field].([]any)
		for _, c := range list {
			cm, _ := c.(map[string]any)
			img, _ := cm["image"].(string)
			out = append(out, img)
		}
	}
	return out, true, nil
}

func dig(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[p]
	}
	return cur
}
