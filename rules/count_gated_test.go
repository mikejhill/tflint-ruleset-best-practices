package rules

import (
	"fmt"
	"strings"
	"testing"

	"github.com/terraform-linters/tflint-plugin-sdk/helper"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// issueLines runs one rule over a single main.tf, as if its folder were a shared module and
// a root configuration, and returns the lines it reports.
func issueLines(t *testing.T, rule tflint.Rule, src string) []int {
	t.Helper()
	sharedPatterns, rootPatterns = []string{"."}, []string{"."}
	t.Cleanup(func() { sharedPatterns, rootPatterns = nil, nil })
	runner := helper.TestRunner(t, map[string]string{"main.tf": src})
	if err := rule.Check(runner); err != nil {
		t.Fatal(err)
	}
	lines := []int{}
	for _, issue := range runner.Issues {
		lines = append(lines, issue.Range.Start.Line)
	}
	return lines
}

func TestFirstInstanceOfGatedResource(t *testing.T) {
	cases := map[string]struct {
		count, ref string
		redundant  bool
	}{
		"toggle":                  {"var.create ? 1 : 0", "[0]", true},
		"inverted toggle":         {"var.create ? 0 : 1", "[0]", true},
		"parentheses":             {"(var.create ? (1) : 0)", "[0]", true},
		"nested toggle":           {"var.create ? (var.extra ? 1 : 0) : 0", "[0]", true},
		"literal one":             {"1", "[0]", true},
		"through a local":         {"local.one", "[0]", true},
		"splat":                   {"var.n", "[*]", true},
		"number variable":         {"var.n", "[0]", false},
		"two instances":           {"var.create ? 2 : 0", "[0]", false},
		"size in a branch":        {"var.create ? var.n : 0", "[0]", false},
		"local size":              {"local.many", "[0]", false},
		"local that names itself": {"local.loop", "[0]", false},
		"other instance":          {"var.create ? 1 : 0", "[1]", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := `
locals {
  one  = var.create ? 1 : 0
  many = var.n
  loop = local.loop
}

resource "aws_iam_role" "this" {
  count = ` + c.count + `
}

resource "aws_lambda_function" "this" {
  role       = aws_iam_role.this` + c.ref + `.arn
  depends_on = [aws_iam_role.this]
}
`
			if got := len(issueLines(t, NewDependsOnRedundantRule(), src)) == 1; got != c.redundant {
				t.Errorf("redundant = %v, want %v", got, c.redundant)
			}
		})
	}
}

func TestFirstInstanceThroughChainAndForEach(t *testing.T) {
	chain := `
resource "aws_vpc" "this" {
  count = var.create ? 1 : 0
}

resource "aws_subnet" "this" {
  count  = var.create ? 1 : 0
  vpc_id = aws_vpc.this[0].id
}

resource "aws_instance" "this" {
  subnet_id  = aws_subnet.this[0].id
  depends_on = [aws_vpc.this]
}
`
	if got := issueLines(t, NewDependsOnRedundantRule(), chain); len(got) != 1 {
		t.Errorf("chain of gated resources: got %v, want one issue", got)
	}
	forEach := `
resource "aws_vpc" "this" {
  for_each = var.vpcs
}

resource "aws_subnet" "this" {
  vpc_id     = aws_vpc.this[0].id
  depends_on = [aws_vpc.this]
}
`
	if got := issueLines(t, NewDependsOnRedundantRule(), forEach); len(got) != 0 {
		t.Errorf("for_each: got %v, want none", got)
	}
}

func TestFirstInstanceWithOverriddenCount(t *testing.T) {
	runner := helper.TestRunner(t, map[string]string{
		"main.tf": `
resource "aws_iam_role" "this" {
  count = 1
}

resource "aws_lambda_function" "this" {
  role       = aws_iam_role.this[0].arn
  depends_on = [aws_iam_role.this]
}
`,
		"main_override.tf": `
resource "aws_iam_role" "this" {
  count = 3
}
`,
	})
	if err := NewDependsOnRedundantRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("an override may raise count: %v", runner.Issues)
	}
}

func TestFixedLengthCounts(t *testing.T) {
	for count, want := range map[string]int{
		"try(length([var.names[0]]), 0)":                    0,
		"signum(length(var.names))":                         0,
		"length(var.names) % 2":                             0,
		"length(var.names) % 0":                             1,
		"length(var.names) % 2.0000000000000001":            1,
		"1 - signum(length(var.names))":                     0,
		"length(var.names) % 3":                             1,
		"5 % length(var.names)":                             1,
		"length([var.a, var.b])":                            0,
		"try(1, length(var.names))":                         0,
		"try(var.n, length(var.names))":                     0,
		"try(length([var.names[0]]), length(var.defaults))": 1,
		"length({ a = 1, \"b\" = 2 })":                      0,
		"length({ a = 1, (var.key) = 2 })":                  1,
		"length([var.names]...)":                            1,
		"try(length(var.names), 0)":                         1,
		"length([for n in var.names : n])":                  1,
	} {
		src := "resource \"aws_sqs_queue\" \"this\" {\n  count = " + count + "\n}\n"
		if got := issueLines(t, NewCountFromLengthRule(), src); len(got) != want {
			t.Errorf("%s: %d issues, want %d", count, len(got), want)
		}
	}
}

func TestSecondarySwitches(t *testing.T) {
	cases := map[string]struct {
		gate     string
		reported bool
	}{
		"own switch":              {"count = local.create && var.enabled ? 1 : 0", false},
		"either of two switches":  {"count = local.create && (var.a || var.b) ? 1 : 0", false},
		"or with create":          {"count = var.create ? ((var.create || var.enabled) ? 1 : local.zero) : 0", true},
		"or with create, a local": {"count = local.create && (var.enabled || local.create) ? 1 : 0", true},
		"or chain with create":    {"count = (var.create || var.a || var.b) ? (var.create ? 1 : 0) : 0", true},
		"or chain, local alias":   {"count = local.create && (local.any || var.b) ? 1 : 0", true},
		"filter with a switch":    {`for_each = local.create ? { for k, v in var.queues : k => v if k == "base" && var.enabled } : {}`, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := `
locals {
  create = var.create
  zero   = 0
  any    = var.a || local.create
}

resource "aws_sqs_queue" "this" {
  count = local.create ? 1 : 0
}

resource "aws_sqs_queue" "dead_letter" {
  ` + c.gate + `
}
`
			if got := len(issueLines(t, NewSharedModuleSecondaryToggleRule(), src)) == 1; got != c.reported {
				t.Errorf("reported = %v, want %v", got, c.reported)
			}
		})
	}
}

// Locals that each read the two before them must not be followed once per path.
func TestLocalChainsAreFollowedOnce(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("locals {\n  n0 = 1\n  n1 = 0\n  b0 = var.a\n  b1 = var.b\n  m0 = {}\n  m1 = {}\n")
	for i := 2; i < 60; i++ {
		fmt.Fprintf(&sb, "  n%d = var.x ? local.n%d : local.n%d\n", i, i-1, i-2)
		fmt.Fprintf(&sb, "  m%d = merge(local.m%d, local.m%d)\n", i, i-1, i-2)
		fmt.Fprintf(&sb, "  b%d = local.b%d && local.b%d\n", i, i-1, i-2)
	}
	sb.WriteString(`}

resource "aws_iam_role" "this" {
  count = local.n59
}

resource "aws_lambda_function" "this" {
  count      = var.create && local.b59 ? 1 : 0
  role       = aws_iam_role.this[0].arn
  depends_on = [aws_iam_role.this]
}

resource "aws_sqs_queue" "this" {
  for_each = local.m59
}
`)
	if got := issueLines(t, NewDependsOnRedundantRule(), sb.String()); len(got) != 1 {
		t.Errorf("got %v, want one issue", got)
	}
	for _, rule := range All() {
		issueLines(t, rule, sb.String())
	}
}

func TestOverriddenLocalReplacesTheValue(t *testing.T) {
	sharedPatterns = []string{"."}
	t.Cleanup(func() { sharedPatterns = nil })
	runner := helper.TestRunner(t, map[string]string{
		"main.tf": `
locals {
  default_on = var.create
}

resource "aws_sqs_queue" "this" {
  count = var.create ? 1 : 0
}

resource "aws_sqs_queue" "dead_letter" {
  count = var.create && (local.default_on || var.enabled) ? 1 : 0
}
`,
		"a_override.tf": `
locals {
  default_on = false
}
`,
	})
	if err := NewSharedModuleSecondaryToggleRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("var.enabled is a switch once the override applies: %v", runner.Issues)
	}
}
