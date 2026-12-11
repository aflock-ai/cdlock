package ocidigest

import (
	"archive/tar"
	"bytes"
	"strings"
	"testing"
)

const d = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func tarOf(t *testing.T, files map[string]string) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))})
		tw.Write([]byte(body))
	}
	tw.Close()
	return bytes.NewReader(buf.Bytes())
}

func TestFromTar(t *testing.T) {
	one := `{"schemaVersion":2,"manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + d + `","size":1}]}`
	two := `{"schemaVersion":2,"manifests":[{"digest":"` + d + `"},{"digest":"` + d + `"}]}`
	cases := []struct {
		name  string
		files map[string]string
		want  string
		err   string
	}{
		{"oci layout", map[string]string{"oci-layout": `{"imageLayoutVersion":"1.0.0"}`, "index.json": one}, d, ""},
		{"dot slash", map[string]string{"./index.json": one}, d, ""},
		{"docker save", map[string]string{"manifest.json": `[]`}, "", "docker save"},
		{"two images", map[string]string{"index.json": two}, "", "lists 2 manifests"},
		{"not a layout", map[string]string{"x": "y"}, "", "no index.json"},
		{"bad digest", map[string]string{"index.json": `{"schemaVersion":2,"manifests":[{"digest":"sha256:xyz"}]}`}, "", "not sha256"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := FromTar(tarOf(t, c.files))
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
