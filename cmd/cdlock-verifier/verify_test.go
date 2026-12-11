package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseDigest(t *testing.T) {
	good := "sha256:" + strings.Repeat("a", 64)
	for in, want := range map[string]string{
		good:                       strings.Repeat("a", 64),
		"ghcr.io/acme/api@" + good: strings.Repeat("a", 64),
	} {
		got, err := parseDigest(in)
		if err != nil || got != want {
			t.Errorf("parseDigest(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "latest", "ghcr.io/acme/api:v1", "sha256:abc", "sha512:" + strings.Repeat("a", 128)} {
		if _, err := parseDigest(bad); err == nil {
			t.Errorf("parseDigest(%q) accepted", bad)
		}
	}
}

func TestDiscoverArchivista(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/judge-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"archivista_url":"https://platform.example/archivista","tsa_url":"x"}`))
	}))
	defer srv.Close()
	got, err := discoverArchivista(context.Background(), srv.Client(), srv.URL)
	if err != nil || got != "https://platform.example/archivista" {
		t.Fatalf("discover = %q, %v", got, err)
	}
	if _, err := discoverArchivista(context.Background(), srv.Client(), "http://platform.example"); err == nil {
		t.Fatal("plain http platform URL accepted")
	}
	bad := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"archivista_url":"http://evil.example/archivista"}`))
	}))
	defer bad.Close()
	if _, err := discoverArchivista(context.Background(), bad.Client(), bad.URL); err == nil {
		t.Fatal("non-https archivista_url accepted")
	}
}
