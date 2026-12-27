package rules

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/terraform-linters/tflint-plugin-sdk/helper"
)

var update = flag.Bool("update", false, "rewrite examples/expected.txt")

// TestExamples runs every rule over the end-to-end fixture and compares the findings with
// examples/expected.txt, which `make e2e` also checks against real TFLint output.
func TestExamples(t *testing.T) {
	root := filepath.Join("..", "examples")
	dirs := map[string]string{"live/prod": "root", "live/state": "root", "modules/queue": "shared"}
	var lines []string
	for dir, kind := range dirs {
		files := map[string]string{}
		matches, _ := filepath.Glob(filepath.Join(root, dir, "*.tf"))
		for _, f := range matches {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			files[filepath.Base(f)] = string(b)
		}
		sharedPatterns, rootPatterns = nil, nil
		if kind == "shared" {
			sharedPatterns = []string{"."}
		} else {
			rootPatterns = []string{"."}
		}
		readFile = func(name string) ([]byte, error) { return os.ReadFile(filepath.Join(root, dir, name)) }
		for _, rule := range All() {
			runner := helper.TestRunner(t, files)
			if err := rule.Check(runner); err != nil {
				t.Fatalf("%s %s: %s", dir, rule.Name(), err)
			}
			for _, issue := range runner.Issues {
				lines = append(lines, fmt.Sprintf("%s/%s:%d %s", dir, issue.Range.Filename, issue.Range.Start.Line, rule.Name()))
			}
		}
	}
	sharedPatterns, rootPatterns, readFile = nil, nil, os.ReadFile
	sort.Strings(lines)
	got := strings.Join(lines, "\n") + "\n"
	path := filepath.Join(root, "expected.txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		t.Errorf("findings differ from %s (rerun with -update after checking them):\n%s", path, got)
	}
}
