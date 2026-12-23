#!/usr/bin/env bash
# Prints failures from `make <target> json=true` and adds them to the job summary.
set -euo pipefail
cd "$(dirname "$0")/../.."
summary=${GITHUB_STEP_SUMMARY:-/dev/null}

if [[ -s test-stderr.log ]]; then
  echo "=== go test stderr"
  tail -n 40 test-stderr.log
fi
if [[ ! -s test-output.json ]]; then
  echo "No test events were recorded. See the test step's log." | tee -a "$summary"
  exit 0
fi
jq -nRr --arg format text -f .github/scripts/test-summary.jq test-output.json
jq -nRr --arg format markdown -f .github/scripts/test-summary.jq test-output.json >> "$summary"
