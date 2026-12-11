package admit

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// maxBody caps a request; an AdmissionReview of a large pod is well under it.
const maxBody = 3 << 20

// AdmissionReview is the subset of admission.k8s.io/v1 the webhook reads and writes.
type AdmissionReview struct {
	APIVersion string             `json:"apiVersion"`
	Kind       string             `json:"kind"`
	Request    *AdmissionRequest  `json:"request,omitempty"`
	Response   *AdmissionResponse `json:"response,omitempty"`
}

// AdmissionRequest is the subset of the request the webhook reads.
type AdmissionRequest struct {
	UID       string `json:"uid"`
	Kind      struct {
		Kind string `json:"kind"`
	} `json:"kind"`
	Namespace string          `json:"namespace"`
	Operation string          `json:"operation"`
	Object    json.RawMessage `json:"object"`
}

// AdmissionResponse is the webhook's answer.
type AdmissionResponse struct {
	UID     string  `json:"uid"`
	Allowed bool    `json:"allowed"`
	Status  *Status `json:"status,omitempty"`
}

// Status carries the refusal message shown to whoever applied the object.
type Status struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// VerifyRequest is the body Kyverno's apiCall sends to /v1/verify.
type VerifyRequest struct {
	Namespace string   `json:"namespace"`
	Images    []string `json:"images"`
	Image     string   `json:"image,omitempty"`
}

// Handler serves /admit (ValidatingAdmissionWebhook), /v1/verify (Kyverno
// apiCall) and /healthz.
func Handler(d *Decider) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /admit", func(w http.ResponseWriter, r *http.Request) {
		var rev AdmissionReview
		if !decode(w, r, &rev) {
			return
		}
		if rev.Request == nil {
			http.Error(w, "AdmissionReview has no request", http.StatusBadRequest)
			return
		}
		req := rev.Request
		resp := &AdmissionResponse{UID: req.UID}
		images, ok, err := PodImages(req.Kind.Kind, req.Object)
		switch {
		case req.Operation == "DELETE":
			// Deleting a workload starts no code.
			resp.Allowed = true
		case err != nil:
			resp.Status = &Status{Code: 403, Message: "cdlock: unreadable workload: " + err.Error()}
		case !ok:
			// A kind with no pod template runs nothing; the webhook's rules
			// should not send it, and admitting it changes no running code.
			resp.Allowed = true
		default:
			dec := d.Decide(r.Context(), req.Namespace, images)
			resp.Allowed = dec.Allowed
			if !dec.Allowed {
				resp.Status = &Status{Code: 403, Message: "cdlock: " + dec.Message()}
			}
		}
		write(w, AdmissionReview{APIVersion: "admission.k8s.io/v1", Kind: "AdmissionReview", Response: resp})
	})
	mux.HandleFunc("POST /v1/verify", func(w http.ResponseWriter, r *http.Request) {
		var vr VerifyRequest
		if !decode(w, r, &vr) {
			return
		}
		images := vr.Images
		if vr.Image != "" {
			images = append(images, vr.Image)
		}
		write(w, d.Decide(r.Context(), vr.Namespace, images))
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	if err := dec.Decode(into); err != nil {
		http.Error(w, "unreadable request", http.StatusBadRequest)
		return false
	}
	return true
}

func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// Server returns an HTTP server with conservative timeouts.
func Server(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
}
