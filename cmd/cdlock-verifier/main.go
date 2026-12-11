// Command cdlock-verifier is the in-cluster half of cdlock. It serves a
// ValidatingAdmissionWebhook (/admit) and a Kyverno apiCall endpoint
// (/v1/verify), and admits a workload only when every image digest verifies
// against the signed cdlock policy of the workload's namespace.
//
// It needs no Kubernetes API access and no write access to anything. It reads
// its config, policies, keys and TLS files from disk, and evidence from
// Archivista.
package main

import (
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/aflock-ai/cdlock/internal/admit"
	"github.com/aflock-ai/cdlock/internal/rookeryverify"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "gate" {
		os.Exit(runGate(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "verify" {
		os.Exit(runVerify(os.Args[2:]))
	}
	if err := run(); err != nil {
		log.Fatalf("cdlock-verifier: %v", err)
	}
}

func run() error {
	cfgPath := flag.String("config", "/etc/cdlock/config.json", "verifier config")
	addr := flag.String("addr", ":8443", "listen address")
	cert := flag.String("tls-cert", "/etc/cdlock/tls/tls.crt", "TLS certificate")
	key := flag.String("tls-key", "/etc/cdlock/tls/tls.key", "TLS key")
	flag.Parse()

	b, err := os.ReadFile(*cfgPath)
	if err != nil {
		return err
	}
	var cfg admit.Config
	dec := json.NewDecoder(bytesReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	for ns, n := range cfg.Namespaces {
		if _, ok := cfg.Policies[n.Policy]; !ok {
			return fmt.Errorf("namespace %s names policy %s, which is not in policies", ns, n.Policy)
		}
	}
	v, err := rookeryverify.New(cfg, nil)
	if err != nil {
		return err
	}
	certs := &certReloader{cert: *cert, key: *key}
	if _, err := certs.get(nil); err != nil {
		return fmt.Errorf("tls: %w", err)
	}
	srv := admit.Server(*addr, admit.Handler(admit.NewDecider(cfg, v)))
	srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: certs.get}
	log.Printf("cdlock-verifier %s: %d namespace(s), %d policy(ies), listening on %s", version, len(cfg.Namespaces), len(cfg.Policies), *addr)
	return srv.ListenAndServeTLS("", "")
}

// certReloader rereads the key pair when cert-manager rotates it.
type certReloader struct {
	cert, key string
	mu        sync.Mutex
	cur       *tls.Certificate
	mod       time.Time
}

func (c *certReloader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	st, err := os.Stat(c.cert)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur != nil && !st.ModTime().After(c.mod) {
		return c.cur, nil
	}
	kp, err := tls.LoadX509KeyPair(c.cert, c.key)
	if err != nil {
		if c.cur != nil {
			return c.cur, nil // keep serving the last good pair mid-rotation
		}
		return nil, err
	}
	c.cur, c.mod = &kp, st.ModTime()
	return c.cur, nil
}
