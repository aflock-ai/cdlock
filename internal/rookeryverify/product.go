package rookeryverify

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/aflock-ai/rookery/attestation/merkle"
)

// singleProductRoot returns the product tree root of a build whose only
// product is the file with this sha256 (hex).
//
// cilock commits a step's products as an RFC 6962 Merkle tree and the
// collection's subject is the tree root, not each file's digest, so a file
// artifact (a site bundle, a plan, a binary) is not found by its own digest;
// only images are, through the oci attestor's registry digest. For a step
// with one product the root is computable from the digest alone: the leaf is
// sha256(file digest) (product v0.3 leaves bind content only), and the tree
// applies the 0x00 leaf prefix. RFC 6962's leaf and node prefixes keep this
// root distinct from any larger tree's, so it finds only a collection whose
// products are exactly this file; the policy engine still checks that
// collection's signature and functionary. A build with more than one product
// has a different root and still needs its file's digest to be a subject.
func singleProductRoot(digest string) (string, error) {
	raw, err := hex.DecodeString(digest)
	if err != nil || len(raw) != sha256.Size {
		return "", fmt.Errorf("digest is not a hex sha256")
	}
	leaf := sha256.Sum256(raw)
	t, err := merkle.NewTree([][]byte{leaf[:]})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(t.Root()), nil
}
