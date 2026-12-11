package rookeryverify

import (
	"testing"

	"github.com/aflock-ai/rookery/attestation/archivista"
	"github.com/aflock-ai/rookery/attestation/source"
)

// The vector is real: cilock 4.10.0 signed a build whose only product was a
// site.tar with this digest, and the collection's tree:products subject was
// this root.
func TestSingleProductRoot(t *testing.T) {
	got, err := singleProductRoot("cb8fb8db82acce74d1444ede00793c20fcf26d0d2c3331cc06eed461ceba3992")
	if err != nil {
		t.Fatal(err)
	}
	if want := "d96a4f86ea76b22390e98008d283533cf8780ccec16a7a27fe65ec7740b30fac"; got != want {
		t.Fatalf("root = %s, want %s", got, want)
	}
	for _, bad := range []string{"", "zz", "cb8f"} {
		if _, err := singleProductRoot(bad); err == nil {
			t.Fatalf("singleProductRoot(%q) accepted a non-sha256", bad)
		}
	}
}

// An ArchivistaSource excludes every gitoid it has returned from later
// searches, so the long-lived webhook must not share one across admissions:
// the second admission of an image would find none of its evidence.
func TestEachVerificationGetsItsOwnSource(t *testing.T) {
	v := &Verifier{client: archivista.New("https://archivista.invalid")}
	if a, b := v.sourceFor(), v.sourceFor(); a == b {
		t.Fatal("two verifications share one Archivista source")
	}
	fixed := source.NewMemorySource()
	v = &Verifier{source: fixed}
	if v.sourceFor() != fixed {
		t.Fatal("an injected source was replaced")
	}
}
