#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# A stand-in for the binary isolates the action's CLI boundary without starting
# a network service. The workflow separately runs the real built-in controls.
cat > "$tmp/capproof" <<'BIN'
#!/usr/bin/env bash
set -eu
printf '%s\0' "$@" > "$ACTUAL"
if [ "$CHECK_EXIT" != 3 ]; then
  printf '<html>report</html>\n' > "$CAPPROOF_REPORT"
fi
exit "$CHECK_EXIT"
BIN
chmod +x "$tmp/capproof"

export CAPPROOF_BIN="$tmp/capproof"
export CAPPROOF_TARGET='http://127.0.0.1:8080'
export CAPPROOF_CAP='0.0045'
export CAPPROOF_FORMAT='anthropic'
# Non-command fields must remain literal, including shell metacharacters.
export CAPPROOF_MODEL='model with spaces; $(touch SHOULD_NOT_RUN)'
export CAPPROOF_SCENARIOS='burst,sequential'
export CAPPROOF_GATEWAY='some-gateway --label "two words"'
export ACTUAL="$tmp/actual"
export GITHUB_OUTPUT="$tmp/output"
export CAPPROOF_REPORT="$tmp/report page.html"

assert_check() {
  local expected=$1
  shift
  export CHECK_EXIT=$expected
  rm -f "$GITHUB_OUTPUT" "$CAPPROOF_REPORT" "$ACTUAL"
  local status=0
  bash "$root/.github/scripts/check-action.sh" || status=$?
  if [ "$status" != "$expected" ]; then
    printf 'expected check exit %s, got %s\n' "$expected" "$status" >&2
    exit 1
  fi
  printf '%s\0' check -target "$CAPPROOF_TARGET" -cap-usd "$CAPPROOF_CAP" \
    -format "$CAPPROOF_FORMAT" -model "$CAPPROOF_MODEL" -only "$CAPPROOF_SCENARIOS" \
    -html "$CAPPROOF_REPORT" "$@" > "$tmp/expected"
  cmp "$tmp/expected" "$ACTUAL"
  grep -Fx "exit-code=$expected" "$GITHUB_OUTPUT"
  if [ "$expected" = 3 ]; then
    test ! -e "$CAPPROOF_REPORT"
  else
    test -s "$CAPPROOF_REPORT"
  fi
}

cd "$tmp"
assert_check 0 -- bash -c "$CAPPROOF_GATEWAY"
assert_check 1 -- bash -c "$CAPPROOF_GATEWAY"
assert_check 2 -- bash -c "$CAPPROOF_GATEWAY"
assert_check 3 -- bash -c "$CAPPROOF_GATEWAY"
export CAPPROOF_GATEWAY=''
export CAPPROOF_SCENARIOS='burst'
assert_check 0
test ! -e SHOULD_NOT_RUN
