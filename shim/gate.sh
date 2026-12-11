#!/usr/bin/env bash
# Runs before anything else the Action does: checks the commit against a
# Pushgate release, a signed CI policy, or both. Inputs arrive as
# environment variables, never as interpolated text.
set -euo pipefail

bin="${CDLOCK_VERIFIER_BIN:?install.sh did not install the verifier}"
args=(gate
  -commit "${CDLOCK_GATE_COMMIT:?no commit to gate}"
  -repo "${GITHUB_REPOSITORY:?}"
  -repo-id "${GITHUB_REPOSITORY_ID:?}"
  -platform-url "${CDLOCK_PLATFORM_URL:-https://platform.testifysec.com}")
if [ -n "${CDLOCK_GATE_PUSHGATE_RELEASE:-}" ]; then
  args+=(-pushgate-release "$CDLOCK_GATE_PUSHGATE_RELEASE")
  [ -n "${CDLOCK_GATE_PUSHGATE_POLICY_DIGEST:-}" ] && args+=(-pushgate-policy-digest "$CDLOCK_GATE_PUSHGATE_POLICY_DIGEST")
  [ -n "${CDLOCK_GATE_PUSHGATE_TENANT:-}" ] && args+=(-pushgate-tenant "$CDLOCK_GATE_PUSHGATE_TENANT")
fi
if [ -n "${CDLOCK_GATE_CI_POLICY:-}" ]; then
  # The policy and its key are a path or the content itself (for example
  # from an organization variable, which a pull request cannot change).
  policy=$CDLOCK_GATE_CI_POLICY
  case "$policy" in
    "{"*) printf '%s' "$policy" > "$RUNNER_TEMP/cdlock-ci-policy.json"; policy="$RUNNER_TEMP/cdlock-ci-policy.json" ;;
  esac
  args+=(-ci-policy "$policy")
  if [ -n "${CDLOCK_GATE_CI_POLICY_KEY:-}" ]; then
    key=$CDLOCK_GATE_CI_POLICY_KEY
    case "$key" in
      "-----BEGIN"*) printf '%s\n' "$key" > "$RUNNER_TEMP/cdlock-ci-policy-key.pem"; key="$RUNNER_TEMP/cdlock-ci-policy-key.pem" ;;
    esac
    args+=(-ci-policy-key "$key")
  fi
  [ -n "${CDLOCK_GATE_CI_POLICY_SIGNER:-}" ] && args+=(-ci-policy-signer "$CDLOCK_GATE_CI_POLICY_SIGNER")
fi
exec "$bin" "${args[@]}"
