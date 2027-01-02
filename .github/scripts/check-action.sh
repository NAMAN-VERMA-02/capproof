#!/usr/bin/env bash
set -euo pipefail

args=(check -target "$CAPPROOF_TARGET" -cap-usd "$CAPPROOF_CAP"
  -format "$CAPPROOF_FORMAT" -model "$CAPPROOF_MODEL"
  -only "$CAPPROOF_SCENARIOS" -html "$CAPPROOF_REPORT")
if [[ -n "$CAPPROOF_GATEWAY" ]]; then
  # The caller supplies a trusted gateway startup command. Only that argument
  # is interpreted by Bash, by capproof's managed child process.
  args+=(-- bash -c "$CAPPROOF_GATEWAY")
fi

status=0
"$CAPPROOF_BIN" "${args[@]}" || status=$?
printf 'exit-code=%s\n' "$status" >> "$GITHUB_OUTPUT"
exit "$status"
