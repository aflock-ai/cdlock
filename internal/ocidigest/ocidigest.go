// Package ocidigest finds the digest a registry will report for an image,
// from the image's OCI layout tarball, without a registry or a daemon.
//
// This is the "container ID" cdlock verifies: the digest in repo@sha256:...
// that the build records as a subject, render pins into manifests, and the
// in-cluster verifier checks.
package ocidigest

import (
	"archive/tar"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
)

var digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// maxIndex bounds the index.json the reader will buffer.
const maxIndex = 1 << 20

// FromTar reads an OCI image layout tarball (docker buildx --output
// type=oci, podman save --format oci-archive, crane, ko, skopeo) and returns
// the digest of its single top-level manifest or image index.
func FromTar(r io.Reader) (string, error) {
	tr := tar.NewReader(r)
	sawDockerManifest := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading tarball: %w", err)
		}
		switch clean(h.Name) {
		case "index.json":
			b, err := io.ReadAll(io.LimitReader(tr, maxIndex+1))
			if err != nil {
				return "", err
			}
			if len(b) > maxIndex {
				return "", errors.New("index.json is larger than 1 MiB")
			}
			return fromIndex(b)
		case "manifest.json":
			sawDockerManifest = true
		}
	}
	if sawDockerManifest {
		return "", errors.New("this is a docker save tarball: it has no stable registry digest, because docker recompresses layers on push; export with docker buildx build --output type=oci,dest=image.tar")
	}
	return "", errors.New("not an OCI image layout: no index.json")
}

func fromIndex(b []byte) (string, error) {
	var idx struct {
		SchemaVersion int `json:"schemaVersion"`
		Manifests     []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(b, &idx); err != nil {
		return "", fmt.Errorf("index.json: %w", err)
	}
	if idx.SchemaVersion != 2 {
		return "", fmt.Errorf("index.json schemaVersion %d, want 2", idx.SchemaVersion)
	}
	if len(idx.Manifests) != 1 {
		return "", fmt.Errorf("index.json lists %d manifests; publish one image (or one multi-arch index) per tarball", len(idx.Manifests))
	}
	d := idx.Manifests[0].Digest
	if !digestRe.MatchString(d) {
		return "", fmt.Errorf("index.json digest %q is not sha256", d)
	}
	return d, nil
}

func clean(name string) string {
	for len(name) > 2 && name[:2] == "./" {
		name = name[2:]
	}
	return name
}
