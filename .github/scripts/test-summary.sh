#!/usr/bin/env bash
# Prints failures from run-tests.sh and adds them to the job summary.
set -euo pipefail
cd "$(dirname "$0")/../.."
summary=${GITHUB_STEP_SUMMARY:-/dev/null}
touch test-output.json # missing if an earlier step failed

# Test output can include text from websites, so stop GitHub from running it as workflow commands.
if [[ -n ${GITHUB_ACTIONS:-} ]]; then
  token=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
  echo "::stop-commands::$token"
  trap 'echo "::$token::"' EXIT
fi

if [[ -s test-stderr.log ]]; then
  echo "=== go test stderr"
  tail -n 40 test-stderr.log
fi
jq -nRr --arg format text -f .github/scripts/test-summary.jq test-output.json
jq -nRr --arg format markdown -f .github/scripts/test-summary.jq test-output.json >> "$summary"
