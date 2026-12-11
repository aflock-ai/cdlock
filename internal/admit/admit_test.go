package admit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const dA = "1111111111111111111111111111111111111111111111111111111111111111"
const dB = "2222222222222222222222222222222222222222222222222222222222222222"

type fakeV struct {
	ok    map[string]bool
	calls int
}

func (f *fakeV) Verify(_ context.Context, policy, digest string) error {
	f.calls++
	if f.ok[policy+"/"+digest] {
		return nil
	}
	return errors.New("no passing evidence")
}

func decider(v Verifier) *Decider {
	return NewDecider(Config{
		Namespaces: map[string]Namespace{"prod-api": {Environment: "production", Policy: "deploy-api"}},
		Exempt:     []string{"ghcr.io/aflock-ai/cdlock-verifier@sha256:" + dB},
	}, v)
}

func TestDecide(t *testing.T) {
	f := &fakeV{ok: map[string]bool{"deploy-api/" + dA: true}}
	d := decider(f)
	ctx := context.Background()
	cases := []struct {
		name, ns string
		images   []string
		allowed  bool
		code     string
	}{
		{"verified digest", "prod-api", []string{"ecr/api@sha256:" + dA}, true, ""},
		{"tag", "prod-api", []string{"ecr/api:v1"}, false, "image-not-digest"},
		{"tag and digest", "prod-api", []string{"ecr/api:v1@sha256:" + dA}, true, ""},
		{"unverified digest", "prod-api", []string{"ecr/api@sha256:" + dB}, false, "evidence-refused"},
		{"one bad sidecar", "prod-api", []string{"ecr/api@sha256:" + dA, "busybox"}, false, "image-not-digest"},
		{"unmapped namespace", "default", []string{"ecr/api@sha256:" + dA}, false, "namespace-unmapped"},
		{"exempt", "default", []string{"ghcr.io/aflock-ai/cdlock-verifier@sha256:" + dB}, true, "exempt"},
		{"no images", "prod-api", nil, false, "no-images"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dec := d.Decide(ctx, c.ns, c.images)
			if dec.Allowed != c.allowed {
				t.Fatalf("allowed = %v, want %v: %+v", dec.Allowed, c.allowed, dec)
			}
			if c.code != "" {
				found := false
				for _, v := range dec.Images {
					found = found || v.Code == c.code
				}
				if !found {
					t.Fatalf("no image with code %s: %+v", c.code, dec)
				}
			}
		})
	}
}

func TestCache(t *testing.T) {
	f := &fakeV{ok: map[string]bool{"deploy-api/" + dA: true}}
	d := decider(f)
	for i := 0; i < 5; i++ {
		d.Decide(context.Background(), "prod-api", []string{"ecr/api@sha256:" + dA})
	}
	if f.calls != 1 {
		t.Fatalf("verifier called %d times, want 1", f.calls)
	}
}

func TestPodImages(t *testing.T) {
	cases := map[string]string{
		"Pod":        `{"spec":{"initContainers":[{"image":"a"}],"containers":[{"image":"b"}],"ephemeralContainers":[{"image":"c"}]}}`,
		"Deployment": `{"spec":{"template":{"spec":{"initContainers":[{"image":"a"}],"containers":[{"image":"b"},{"image":"c"}]}}}}`,
		"CronJob":    `{"spec":{"jobTemplate":{"spec":{"template":{"spec":{"containers":[{"image":"a"},{"image":"b"},{"image":"c"}]}}}}}}`,
	}
	for kind, obj := range cases {
		imgs, ok, err := PodImages(kind, json.RawMessage(obj))
		if err != nil || !ok || strings.Join(imgs, ",") != "a,b,c" {
			t.Errorf("%s: %v %v %v", kind, imgs, ok, err)
		}
	}
	if _, ok, _ := PodImages("ConfigMap", json.RawMessage(`{}`)); ok {
		t.Error("ConfigMap treated as a workload")
	}
	if _, _, err := PodImages("Deployment", json.RawMessage(`{"spec":{}}`)); err == nil {
		t.Error("deployment without a template admitted as readable")
	}
}

func post(t *testing.T, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b)))
	return rec
}

func TestAdmitEndpoint(t *testing.T) {
	h := Handler(decider(&fakeV{ok: map[string]bool{"deploy-api/" + dA: true}}))
	review := func(op, image string) AdmissionReview {
		r := &AdmissionRequest{UID: "u1", Namespace: "prod-api", Operation: op,
			Object: json.RawMessage(`{"spec":{"template":{"spec":{"containers":[{"image":"` + image + `"}]}}}}`)}
		r.Kind.Kind = "Deployment"
		return AdmissionReview{APIVersion: "admission.k8s.io/v1", Kind: "AdmissionReview", Request: r}
	}
	var out AdmissionReview
	json.Unmarshal(post(t, h, "/admit", review("CREATE", "ecr/api@sha256:"+dA)).Body.Bytes(), &out)
	if out.Response == nil || !out.Response.Allowed || out.Response.UID != "u1" {
		t.Fatalf("verified deployment refused: %+v", out.Response)
	}
	json.Unmarshal(post(t, h, "/admit", review("UPDATE", "ecr/api:latest")).Body.Bytes(), &out)
	if out.Response.Allowed || !strings.Contains(out.Response.Status.Message, "image-not-digest") {
		t.Fatalf("tag admitted: %+v", out.Response)
	}
	del := review("DELETE", "")
	del.Request.Object = json.RawMessage("null")
	json.Unmarshal(post(t, h, "/admit", del).Body.Bytes(), &out)
	if !out.Response.Allowed {
		t.Fatal("delete refused")
	}
	if rec := post(t, h, "/admit", "not a review"); rec.Code != http.StatusBadRequest {
		t.Fatalf("garbage got %d", rec.Code)
	}
}

func TestKyvernoEndpoint(t *testing.T) {
	h := Handler(decider(&fakeV{ok: map[string]bool{"deploy-api/" + dA: true}}))
	var dec Decision
	json.Unmarshal(post(t, h, "/v1/verify", VerifyRequest{Namespace: "prod-api", Image: "ecr/api@sha256:" + dA}).Body.Bytes(), &dec)
	if !dec.Allowed {
		t.Fatalf("kyverno verify refused verified image: %+v", dec)
	}
	json.Unmarshal(post(t, h, "/v1/verify", VerifyRequest{Namespace: "prod-api", Image: "ecr/api@sha256:" + dB}).Body.Bytes(), &dec)
	if dec.Allowed {
		t.Fatal("kyverno verify allowed unverified image")
	}
}

func TestFailureCachedBriefly(t *testing.T) {
	f := &fakeV{ok: map[string]bool{}}
	d := decider(f)
	now := time.Unix(1000, 0)
	d.now = func() time.Time { return now }
	img := []string{"ecr/api@sha256:" + dA}
	d.Decide(context.Background(), "prod-api", img)
	now = now.Add(5 * time.Second)
	d.Decide(context.Background(), "prod-api", img)
	if f.calls != 1 {
		t.Fatalf("refusal re-verified after 5s: %d calls", f.calls)
	}
	f.ok["deploy-api/"+dA] = true // evidence lands
	now = now.Add(6 * time.Second)
	if dec := d.Decide(context.Background(), "prod-api", img); !dec.Allowed {
		t.Fatal("refusal outlived the 10s failure cache")
	}
}
