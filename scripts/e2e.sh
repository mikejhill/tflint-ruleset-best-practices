#!/usr/bin/env bash
# Runs real TFLint with the freshly built plugin over examples/ and compares the
# findings with examples/expected.txt (kept honest by TestExamples).
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
plugin_dir="$root/dist/plugins"
mkdir -p "$plugin_dir"
go build -o "$plugin_dir/tflint-ruleset-best-practices$(go env GOEXE)" "$root"

cd "$root/examples"
actual=$(mktemp)
trap 'rm -f "$actual"' EXIT
for dir in live/prod live/state modules/queue; do
  status=0
  out=$(TFLINT_PLUGIN_DIR="$plugin_dir" tflint --chdir="$dir" --config="$PWD/.tflint.hcl" --format=json --force) || status=$?
  if [ "$status" != 0 ] || [ "$(jq '.errors | length' <<<"$out" 2>/dev/null || echo bad)" != "0" ]; then
    printf '%s\n' "$out" >&2
    echo "tflint failed in $dir (exit $status)" >&2
    exit 1
  fi
  jq -r --arg d "$dir" '.issues[] |
    (.range.filename | gsub("\\\\"; "/") | sub("^\\./"; "") | if startswith($d + "/") then . else $d + "/" + . end)
    + ":" + (.range.start.line | tostring) + " " + .rule.name' <<<"$out" | tr -d '\r' >>"$actual"
done
LC_ALL=C sort -o "$actual" "$actual"
if ! diff -u <(LC_ALL=C sort expected.txt) "$actual"; then
  echo "TFLint findings differ from examples/expected.txt" >&2
  exit 1
fi
echo "e2e: $(wc -l <"$actual") findings match examples/expected.txt"
