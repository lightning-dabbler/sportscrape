# Summarizes `go test -json` events read from test-output.json.
# Usage: jq -nRr --arg format text|markdown -f test-summary.jq test-output.json

def clean: gsub("\u001b\\[[0-9;]*m"; "");
def escape: gsub("&"; "&amp;") | gsub("<"; "&lt;") | gsub(">"; "&gt;") | gsub("\\|"; "&#124;");
def seconds: "\((. // 0) * 100 | round / 100)s";
# 40 lines of up to 500 characters: from the panic if there is one, otherwise the last 40.
def excerpt:
  join("") | clean | split("\n") | map(select(. != "") | .[:500])
  | (map(startswith("panic: ")) | index(true)) as $panic
  | (if $panic then .[$panic:$panic + 40] else .[-40:] end) | join("\n");

[inputs | fromjson? | objects] as $events
| [$events[] | select(.Action == "fail")] as $reported
# A timeout or crash ends the package without a result for the running tests.
| ([$events[] | select(.Test and (.Action == "run" or .Action == "pass" or .Action == "skip" or .Action == "fail"))]
    | group_by([.Package, .Test]) | map(select(all(.[]; .Action == "run")) | .[0])
    | map(select(.Package as $p | any($reported[]; .Test == null and .Package == $p)))
    | map({Package, Test, Unfinished: true})) as $unfinished
| ($reported + $unfinished) as $failed
| ($failed | map(select(.Test)) | group_by(.Package) | map({key: .[0].Package, value: map(.Test)}) | from_entries) as $tests
# A failed subtest also fails its parents, so keep only the deepest failures.
# Keep a package only when no test explains its failure, such as a build error.
| [$failed[]
    | . as $f
    | ($tests[.Package] // []) as $names
    | select(if .Test then all($names[]; startswith($f.Test + "/") | not) else $names == [] end)
    | {package: (.Package | sub("^github.com/lightning-dabbler/sportscrape/"; "")),
       test: (.Test // "(package)"),
       time: (if .Unfinished then "unfinished" else (.Elapsed | seconds) end),
       output: ([$events[]
         | select((.Action == "output" and .Package == $f.Package and .Test == $f.Test)
             or (.Action == "build-output" and $f.FailedBuild != null and .ImportPath == $f.FailedBuild))
         | .Output] | excerpt)}] as $failures
| ([$events[] | select(.Test and .Action == "pass")] | length) as $passed
| ([$events[] | select(.Test and .Action == "skip")] | length) as $skipped
| "\($failures | length) failed, \($passed) passed, \($skipped) skipped (including subtests)" as $totals
| if $format == "text" then
    ($failures[] | "\n=== \(.package) \(.test) (\(.time))\n\(.output)"),
    "\n\($totals)"
  else
    "### Test results\n\n\($totals)",
    if $failures == [] then empty else
      "\n| Package | Failed test | Duration |\n| --- | --- | --- |",
      ($failures[:100][] | "| \(.package | escape) | \(.test | escape) | \(.time) |"),
      # GitHub rejects summaries over 1 MiB.
      ($failures[:20][] | "\n<details><summary>\(.package | escape) \(.test | escape)</summary>\n\n<pre>\(.output | escape)</pre>\n\n</details>"),
      (if ($failures | length) > 20 then "\nOnly the first 20 failures are detailed. See the test artifact for the rest." else empty end)
    end
  end
