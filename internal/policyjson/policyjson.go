// Package policyjson is the wire shape of a rookery/cilock policy: only the
// fields cdlock writes and reads, as plain structs.
//
// The cdlock CLI and GitHub Action use these instead of importing rookery's
// policy engine, which would link OPA and some 300 packages into a binary
// that only ever reads and writes JSON. Tests in internal/transpose prove the
// shapes stay compatible: rookery decodes every policy cdlock writes with
// unknown fields refused, and its Rego engine evaluates every module.
package policyjson

import (
	"encoding/json"
	"time"
)

// Policy is a policy document.
type Policy struct {
	Description          string          `json:"description,omitempty"`
	Expires              time.Time       `json:"expires"`
	Roots                map[string]Root `json:"roots,omitempty"`
	TimestampAuthorities map[string]Root `json:"timestampauthorities,omitempty"`
	Steps                map[string]Step `json:"steps"`
}

// Root is a PEM trust anchor.
type Root struct {
	Certificate   []byte   `json:"certificate"`
	Intermediates [][]byte `json:"intermediates,omitempty"`
}

// Step is one policy step.
type Step struct {
	Name          string        `json:"name"`
	Title         string        `json:"title,omitempty"`
	Description   string        `json:"description,omitempty"`
	Functionaries []Functionary `json:"functionaries"`
	Threshold     int           `json:"threshold,omitempty"`
	Attestations  []Attestation `json:"attestations"`
	ArtifactsFrom []string      `json:"artifactsFrom,omitempty"`
}

// Functionary is an accepted signer.
type Functionary struct {
	Type           string         `json:"type"`
	CertConstraint CertConstraint `json:"certConstraint,omitempty"`
	PublicKeyID    string         `json:"publickeyid,omitempty"`
}

// CertConstraint constrains a signer's certificate.
type CertConstraint struct {
	CommonName    string          `json:"commonname"`
	DNSNames      []string        `json:"dnsnames"`
	Emails        []string        `json:"emails"`
	Organizations []string        `json:"organizations"`
	URIs          []string        `json:"uris"`
	Roots         []string        `json:"roots"`
	Extensions    json.RawMessage `json:"extensions,omitempty"`
}

// Attestation is a required attestation type and its Rego.
type Attestation struct {
	Type         string       `json:"type"`
	RegoPolicies []RegoPolicy `json:"regopolicies"`
}

// RegoPolicy is one Rego module; Module is base64 on the wire.
type RegoPolicy struct {
	Module []byte `json:"module"`
	Name   string `json:"name"`
}
