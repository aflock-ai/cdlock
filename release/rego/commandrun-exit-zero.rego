# The wrapped command must have exited 0 (#16910).
#
# cilock signs and uploads a collection whatever the wrapped command's exit
# code was (subtrees/rookery/cilock/cli/run.go), and cilock-step retries mint
# one envelope per failed attempt. A signature alone therefore does not mean
# the step succeeded: without this gate a failed build or promote satisfies
# its policy.
#
# RegoV0 syntax (deny[msg] set rules): cilock verify evaluates v0 modules.
# Standalone, `input` is the command-run predicate; under cross-step context
# it is `input.attestation`. A missing, null, string or non-zero exitcode
# leaves `exited_zero` undefined, so it denies.
#
# Embedded verbatim in every deploy/ policy step that wraps a command and has
# no exit-code rule of its own; jade/cmd/policy_exit_code_test.go holds the
# copies equal to this file.

package commandrun.exitzero

p := object.get(input, "attestation", input)

exited_zero {
	is_number(p.exitcode)
	p.exitcode == 0
}

deny[msg] {
	not exited_zero
	msg := "command-run did not record exit code 0: the wrapped command failed, was killed, or recorded no numeric exit code, so this collection is not evidence of a successful step"
}
