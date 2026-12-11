# A step that builds something must have recorded a product (#16910).
#
# A build that wrote nothing still signs a product/v0.3 predicate: an empty
# tree, treeSize 0 and merkleRoot sha256(""). That envelope names no artifact,
# so it is not evidence that anything was built.
#
# RegoV0 syntax (deny[msg] set rules): cilock verify evaluates v0 modules.
# Standalone, `input` is the product/v0.3 predicate; under cross-step context
# it is `input.attestation`. A missing, null, string or non-positive treeSize
# leaves `nonempty` undefined, so it denies.
#
# Embedded verbatim in every deploy/ policy step that builds something;
# jade/cmd/policy_exit_code_test.go holds the copies equal to this file.

package product.nonempty

p := object.get(input, "attestation", input)

nonempty {
	is_number(p.treeSize)
	p.treeSize > 0
}

deny[msg] {
	not nonempty
	msg := "product/v0.3 recorded no products (treeSize is not a positive number): the step built nothing"
}
