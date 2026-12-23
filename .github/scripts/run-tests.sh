#!/usr/bin/env bash
# Runs a make test target for CI, saves its output and prints one line per package.
# Usage: run-tests.sh unit-tests|all-tests [test_timeout=20m]
set -u
cd "$(dirname "$0")/../.."

progress='fromjson? | objects
  | select(.Test == null and (.Action == "pass" or .Action == "fail"))
  | "\(.Action) \(.Package) \(.Elapsed)s"'

# If jq fails, cat keeps the pipe open so the tests can finish.
make -s "$@" test_flags=-json 2> test-stderr.log | tee test-output.json |
  { jq -Rr --unbuffered "$progress" || cat > /dev/null; }
status=${PIPESTATUS[0]} # the result of make, not of tee or jq

if [[ $status -ne 0 ]]; then
  echo
  echo 'Tests failed. See the "Summarize test results" step or the run summary:'
  echo "${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY:-}/actions/runs/${GITHUB_RUN_ID:-}"
fi
exit "$status"
