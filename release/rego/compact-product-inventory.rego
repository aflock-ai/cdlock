package release.compact_product

p := object.get(input, "attestation", input)

deny["compact product inventory requires small inline leaves or detached details (or a valid empty captured set)"] { not valid }

valid {
  p.hashAlgorithm == "sha256"
  p.construction == "RFC6962"
  count(object.keys(p) & {"manifest", "manifestUploaded"}) == 0
  valid_set
}

valid_set {
  p.treeSize == 0
  p.merkleRoot == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
  object.get(p, "leaves", []) == []
  count(object.keys(p) & {"inventory"}) == 0
}

valid_set {
  p.treeSize > 0
  count(p.leaves) == p.treeSize
  count(object.keys(p) & {"inventory"}) == 0
  # Bound serialized UTF-8 bytes rather than Unicode code points.
  wire := base64.encode(json.marshal(p))
  count(wire) * 3 / 4 - count(regex.find_n("=", wire, -1)) <= 131072
}

# Integrity and availability come from the decoder and inventory resolver.
valid_set {
  p.treeSize > 0
  regex.match("^[0-9a-f]{64}$", p.merkleRoot)
  p.inventory.schema == "https://aflock.ai/attestations/file-inventory/v0.1"
  p.inventory.kind == "product"
  p.inventory.fileCount >= p.treeSize
  p.inventory.state == "detached"
  count(object.keys(p) & {"leaves"}) == 0
}
