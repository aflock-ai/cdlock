# SLSA Build L3 non-forgeability gate for command-run/v0.2 attestations.
#
# SLSA L3 requires the build's signing key to be unextractable while it is
# live: if a same-UID attacker on the build host can lift the key out of the
# signer's (cilock's) memory mid-build, the keyless workflow identity no longer
# makes the provenance non-forgeable. The command-run v0.2 attestor records the
# signer's kernel-read-back anti-tamper state in `_meta.keyGuard`
# (applied / dumpable / mlocked / yamaPtraceScope). This gate DENIES a build
# whose signer was NOT protected, or that carries no keyGuard evidence at all.
#
# RegoV0 syntax (deny[msg] set rules) — cilock verify evaluates v0 modules.
#
# Input resilience: evaluated standalone, `input` is the raw command-run
# predicate (so `input._meta.keyGuard`); under cross-step context (steps/
# external), it is `input.attestation`. `_kg` below resolves both shapes.

package commandrun.keyguard

deny[msg] {
	not _kg
	msg := "command-run keyGuard evidence missing: cannot establish the signing key was protected from extraction while live (SLSA L3 non-forgeability unverifiable)"
}

deny[msg] {
	_kg
	not _kg.applied == true
	msg := "command-run keyGuard.applied is not true: in-memory signing-key protection did not take effect on the build host"
}

deny[msg] {
	_kg
	not _kg.dumpable == false
	msg := "command-run keyGuard.dumpable is not false: the signing key was extractable from the signer's memory during the build (a same-UID attacker could forge provenance) — SLSA L3 requires an isolated, protected signer"
}

_kg := input._meta.keyGuard

_kg := input.attestation._meta.keyGuard
