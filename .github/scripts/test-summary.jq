# Summarizes `go test -json` events read from test-output.json.
# Usage: jq -nRr --arg format text|markdown -f test-summary.jq test-output.json

def clean: gsub("\u001b\\[[0-9;]*m"; "");
def escape: gsub("&"; "&amp;") | gsub("<"; "&lt;") | gsub(">"; "&gt;") | gsub("\\|"; "&#124;");
def seconds: "\((. // 0) * 100 | round / 100)s";
# 30 lines of up to 500 characters: from the panic if there is one, otherwise the last 30.
def excerpt:
  join("") | clean | split("\n") | map(select(. != "") | .[:500])
  | (map(startswith("panic: ")) | index(true)) as $panic
  | (if $panic then .[$panic:$panic + 30] else .[-30:] end) | join("\n");

[inputs | fromjson? | objects | select(.Action)] as $events
| [$events[] | select(.Action == "fail")] as $reported
# A timeout, crash or killed run leaves the running tests without a result.
| ([$events[] | select(.Test and (.Action == "run" or .Action == "pass" or .Action == "skip" or .Action == "fail"))]
    | group_by([.Package, .Test]) | map(select(all(.[]; .Action == "run")) | .[0])
    | map({Package, Test, Unfinished: true})) as $unfinished
| ($reported + $unfinished) as $failed
| ($failed | map(select(.Test)) | group_by(.Package) | map({key: .[0].Package, value: map(.Test)}) | from_entries) as $tests
# A failed subtest also fails its parents. Keep a parent only if it printed something itself.
# Keep a package only when no test explains its failure, such as a build error.
| [$failed[]
    | . as $f
    | ($tests[.Package] // []) as $names
    | select(if .Test then
          all($names[]; startswith($f.Test + "/") | not)
          or any($events[]; .Action == "output" and .Package == $f.Package and .Test == $f.Test
            and (.Output | test("^\\s*(=== |--- |$)") | not))
        else $names == [] end)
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
| if $events == [] then "No test events were found. See the \"Summarize test results\" step for errors."
  elif $format == "text" then
    ($failures[] | "\n=== \(.package) \(.test) (\(.time))\n\(.output)"),
    "\n\($totals)"
  else
    "### Test results\n\n\($totals)",
    if $failures == [] then empty else
      "\n| Package | Failed test | Duration |\n| --- | --- | --- |",
      ($failures[:100][] | "| \(.package | escape) | \(.test | escape) | \(.time) |"),
      # GitHub rejects summaries over 1 MiB. This stays below it even if every character is escaped.
      ($failures[:10][] | "\n<details><summary>\(.package | escape) \(.test | escape)</summary>\n\n<pre>\(.output | escape)</pre>\n\n</details>"),
      (if ($failures | length) > 10 then "\nOnly the first 10 failures are detailed. See the test artifact for the rest." else empty end)
    end
  end
