package release.compact_material

p := object.get(input, "attestation", input)

deny["compact material inventory required (or a valid empty captured set)"] { not valid }

valid {
  p.hashAlgorithm == "sha256"
  p.construction == "RFC6962"
  valid_set
}

# Preserve the existing empty commitment, including optional legacy fields.
valid_set {
  p.treeSize == 0
  p.merkleRoot == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
  p.leaves == []
  count(object.keys(p) & {"inventory"}) == 0
}

# The decoder validates the descriptor; the resolver verifies required bytes.
# A descriptor never proves upload. Chain steps must retain detached details.
valid_set {
  p.treeSize > 0
  regex.match("^[0-9a-f]{64}$", p.merkleRoot)
  p.inventory.schema == "https://aflock.ai/attestations/file-inventory/v0.1"
  p.inventory.kind == "material"
  p.inventory.fileCount >= p.treeSize
  {"detached", "omitted"}[p.inventory.state]
  count(object.keys(p) & {"leaves", "manifest", "manifestUploaded"}) == 0
}
