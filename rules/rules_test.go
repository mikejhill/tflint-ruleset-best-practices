package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/terraform-linters/tflint-plugin-sdk/helper"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

const sharedOK = `
variable "create" {
  description = "Controls whether resources are created"
  type        = bool
  default     = true
  nullable    = false
}

variable "create_policy" {
  description = "Controls whether the policy is created"
  type        = bool
  default     = true
  nullable    = false
}

locals {
  create = var.create
}

data "aws_partition" "current" {
  count = local.create ? 1 : 0
}

resource "aws_iam_role" "this" {
  count = local.create ? 1 : 0

  name = "x-${data.aws_partition.current[0].partition}"
}

resource "aws_iam_role_policy" "this" {
  count = local.create && var.create_policy ? 1 : 0

  role = aws_iam_role.this[0].id
}

module "label" {
  source  = "example/label/null"
  version = "1.0.0"

  for_each = local.create ? toset(["a"]) : toset([])
}

module "part" {
  source = "./modules/part"

  create = local.create && var.create_policy
}
`

// sharedOKLines is the number of lines in sharedOK, so tests can name lines after it.
const sharedOKLines = 47

// run checks src with every rule and returns "rule:line" for each issue. It leaves out
// shared_module_nullable_variable, which has its own test, so fixtures need no nullable lines.
func run(t *testing.T, src string, shared bool) []string {
	t.Helper()
	if shared {
		sharedPatterns = []string{"."}
	} else {
		sharedPatterns = nil
	}
	t.Cleanup(func() { sharedPatterns = nil })
	var out []string
	for _, rule := range All() {
		if rule.Name() == "shared_module_nullable_variable" {
			continue
		}
		runner := helper.TestRunner(t, map[string]string{"main.tf": src})
		if err := rule.Check(runner); err != nil {
			t.Fatalf("%s: %s", rule.Name(), err)
		}
		for _, issue := range runner.Issues {
			out = append(out, fmt.Sprintf("%s:%d", issue.Rule.Name(), issue.Range.Start.Line))
		}
	}
	sort.Strings(out)
	return out
}

// inWorkingFolder fails the test when a rule looks for files outside the module's folder,
// which is the working folder in these tests.
func inWorkingFolder(t *testing.T, dir string) {
	t.Helper()
	if wd, err := os.Getwd(); err != nil || dir != wd {
		t.Errorf("read %q, want the module folder %q (%v)", dir, wd, err)
	}
}

func withReadme(t *testing.T, text string) {
	t.Helper()
	readFile = func(name string) ([]byte, error) {
		inWorkingFolder(t, filepath.Dir(name))
		if text == "" {
			return nil, os.ErrNotExist
		}
		return []byte(text), nil
	}
	t.Cleanup(func() { readFile = os.ReadFile })
}

const readme = "# M\n\n<!-- BEGIN_TF_DOCS -->\n<!-- END_TF_DOCS -->\n"

func expect(t *testing.T, got []string, want ...string) {
	t.Helper()
	if want == nil {
		want = []string{}
	}
	if got == nil {
		got = []string{}
	}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("issues:\n got  %v\n want %v", got, want)
	}
}

func TestSharedLineCount(t *testing.T) {
	lines := 0
	for _, c := range sharedOK {
		if c == '\n' {
			lines++
		}
	}
	if lines != sharedOKLines {
		t.Fatalf("sharedOK has %d lines; update sharedOKLines", lines)
	}
}

// ---------------------------------------------------------------- depends_on

func TestRedundantDirectReference(t *testing.T) {
	expect(t, run(t, `
resource "aws_iam_role" "lambda" {
  name = "r"
}

resource "aws_lambda_function" "this" {
  role = aws_iam_role.lambda.arn

  # Role must exist first.
  depends_on = [aws_iam_role.lambda]
}
`, false), "depends_on_redundant:10")
}

func TestRedundantThroughLocalAndChain(t *testing.T) {
	expect(t, run(t, `
resource "aws_s3_bucket" "logs" {}

resource "aws_s3_bucket_policy" "logs" {
  bucket = aws_s3_bucket.logs.id
}

locals {
  policy_id = aws_s3_bucket_policy.logs.id
}

resource "terraform_data" "after" {
  input = local.policy_id
  # Bucket must exist.
  depends_on = [aws_s3_bucket.logs]
}
`, false), "depends_on_redundant:15")
}

func TestNeededDependsOnWithComment(t *testing.T) {
	expect(t, run(t, `
resource "aws_iam_role_policy" "this" {
  role = "r"
}

resource "aws_lambda_function" "this" {
  role = "r"

  # The function assumes the role at create time, so the inline policy must exist first.
  depends_on = [aws_iam_role_policy.this]
}
`, false))
}

func TestUnexplainedDependsOn(t *testing.T) {
	expect(t, run(t, `
resource "aws_iam_role_policy" "this" {}

resource "aws_lambda_function" "this" {
  depends_on = [aws_iam_role_policy.this]
  # About the timeout below.
  timeout = 3
}
`, false), "depends_on_undocumented:5")
}

func TestModuleOutputDoesNotMakeModuleDependsOnRedundant(t *testing.T) {
	expect(t, run(t, `
module "network" {
  source = "./network"
}

module "cluster" {
  source    = "./cluster"
  subnet_id = module.network.subnet_id
  # Needs the whole network, including routes, not only the subnet output.
  depends_on = [module.network]
}
`, false), "depends_on_module:10")
}

func TestStringLiteralIsNotAReference(t *testing.T) {
	expect(t, run(t, `
resource "aws_iam_role" "this" {}

resource "aws_lambda_function" "this" {
  description = "uses aws_iam_role.this"
  # Role first.
  depends_on = [aws_iam_role.this]
}
`, false))
}

func TestInterpolationAndHeredocCount(t *testing.T) {
	expect(t, run(t, `
resource "aws_iam_role" "this" {}

resource "aws_iam_policy" "this" {
  policy = <<-EOT
    {"Resource": "${aws_iam_role.this.arn}", "x": "}"}
  EOT
  # Role first.
  depends_on = [aws_iam_role.this]
}
`, false), "depends_on_redundant:9")
}

func TestForAndDynamicNamesAreNotReferences(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "a" {}

locals {
  marker = terraform_data.a.id
}

resource "aws_security_group" "this" {
  tags = { for local in var.items : local.marker => 1 }

  dynamic "terraform_data" {
    for_each = var.rules
    content {
      from_port = terraform_data.a
    }
  }

  # Must wait for the marker.
  depends_on = [terraform_data.a]
}
`, false))
}

// ---------------------------------------------------------------- names and count

func TestTypeInName(t *testing.T) {
	expect(t, run(t, `
resource "aws_s3_bucket" "logs_bucket" {}
resource "aws_route_table" "public" {}
data "aws_iam_policy_document" "assume_role" {}
data "aws_iam_policy_document" "policies" {}
module "vpc_module" {
  source = "./vpc"
}
variable "environment_variables" {
  type = map(string)
}
variable "name_var" {
  type = string
}
output "id_output" {
  value = 1
}
`, false),
		"name_repeats_type:2", "name_repeats_type:5", "name_repeats_type:6",
		"name_repeats_type:12", "name_repeats_type:15")
}

func TestCountOverCollection(t *testing.T) {
	expect(t, run(t, `
variable "names" {
  type = list(string)
}

locals {
  count = length(var.names)
}

resource "aws_s3_bucket" "this" {
  count  = length(var.names)
  bucket = var.names[count.index]
}
`, false), "count_from_length:11")
}

// ---------------------------------------------------------------- shared modules

func TestSharedModulePasses(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK, true))
}

func TestRootConfigSkipsSharedRules(t *testing.T) {
	withReadme(t, "")
	expect(t, run(t, "provider \"aws\" {}\nresource \"aws_s3_bucket\" \"this\" {}\n", false))
}

func TestSharedModuleFailures(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, `
variable "create" {
  type    = string
  default = "yes"
}

variable "create_extra" {
  type    = bool
  default = false
}

variable "create_mode" {
  type = string
}

provider "aws" {
  region = "us-east-1"
}

terraform {
  backend "s3" {}
}

resource "aws_s3_bucket" "this" {}

resource "aws_s3_object" "this" {
  count = var.create ? 1 : 0
}
`, true),
		"shared_module_create_variable:2", "shared_module_create_flag:7", "shared_module_create_flag:12",
		"shared_module_provider:16", "shared_module_backend:21", "shared_module_create_gate:24")
}

func TestMissingCreateVariableAndReadme(t *testing.T) {
	withReadme(t, "")
	expect(t, run(t, "resource \"aws_s3_bucket\" \"this\" {}\n", true),
		"shared_module_create_variable:1", "shared_module_create_gate:1", "shared_module_readme:1")
}

func TestCreateMustBeNonNullable(t *testing.T) {
	withReadme(t, readme)
	src := `
variable "create" {
  type    = bool
  default = true
}
resource "aws_s3_bucket" "this" {
  count = var.create ? 1 : 0
}
`
	expect(t, run(t, src, true), "shared_module_create_variable:2")
}

func TestGateMustDisableWhenCreateFalse(t *testing.T) {
	withReadme(t, readme)
	n := sharedOKLines
	expect(t, run(t, sharedOK+`
variable "create_extra" {
  type    = bool
  default = false
}

locals {
  create_extra = local.create && var.create_extra
}

resource "aws_s3_bucket" "either" {
  count = var.create || var.create_extra ? 1 : 0
}

resource "aws_s3_bucket" "negated" {
  count = !var.create ? 1 : 0
}

resource "aws_s3_bucket" "via_local" {
  count = (local.create_extra) ? 1 : 0
}

resource "aws_s3_bucket" "wrong_branch" {
  for_each = local.create ? {} : var.names
}

resource "aws_s3_bucket" "nested" {
  for_each = local.create ? (var.create_extra ? var.names : {}) : {}
}

module "child" {
  source = "./child"
  create = var.create ? true : null
}

resource "aws_s3_bucket" "extra" {
  count = 1

  lifecycle {
    precondition {
      condition     = var.create
      error_message = "x"
    }
  }
}
`, true),
		fmt.Sprintf("shared_module_create_gate:%d", n+11), fmt.Sprintf("shared_module_create_gate:%d", n+15),
		fmt.Sprintf("shared_module_create_gate:%d", n+23), fmt.Sprintf("shared_module_create_gate:%d", n+31),
		fmt.Sprintf("shared_module_create_gate:%d", n+36))
}

func TestOptionalFlagMustControlExistence(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
variable "create_extra" {
  type    = bool
  default = false
}

resource "aws_s3_bucket" "extra" {
  for_each = var.create ? { extra = var.create_extra } : {}
}
`, true), fmt.Sprintf("shared_module_create_flag:%d", sharedOKLines+2))
}

func TestSecondaryResourceNeedsItsOwnToggle(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
resource "aws_sqs_queue" "this" {
  count = local.create ? 1 : 0
}

resource "aws_sqs_queue" "dead_letter" {
  count = local.create ? 1 : 0
}
`, true), fmt.Sprintf("shared_module_secondary_toggle:%d", sharedOKLines+6))
}

func TestSharedPatternMatching(t *testing.T) {
	sharedPatterns = []string{"modules/*"}
	t.Cleanup(func() { sharedPatterns = nil })
	runner := helper.TestRunner(t, map[string]string{"main.tf": ""})
	ok, err := matchesAny(runner, sharedPatterns)
	if err != nil || ok {
		t.Fatalf("root folder must not match modules/*: %v %v", ok, err)
	}
}

func TestRuleNamesAndLinks(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range All() {
		if seen[r.Name()] {
			t.Errorf("duplicate rule %s", r.Name())
		}
		seen[r.Name()] = true
		if r.Severity() != tflint.ERROR || !r.Enabled() {
			t.Errorf("%s must be an enabled error", r.Name())
		}
		if _, err := os.Stat("../docs/rules/" + r.Name() + ".md"); err != nil {
			t.Errorf("%s has no docs page: %v", r.Name(), err)
		}
	}
}

// ---------------------------------------------------------------- hardcoded values

func TestHardcodedARN(t *testing.T) {
	expect(t, run(t, `
data "aws_partition" "current" {}
data "aws_caller_identity" "current" {}

resource "aws_iam_role_policy_attachment" "logs" {
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
}

resource "aws_iam_role_policy_attachment" "ok" {
  policy_arn = "arn:${data.aws_partition.current.partition}:iam::aws:policy/ReadOnlyAccess"
}

locals {
  role = "arn:${data.aws_partition.current.partition}:iam::123456789012:role/x"
  both = "arn:aws-cn:iam::123456789012:role/${var.name}"
  ok   = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/x"
  text = "not an arn: aws"
}

variable "trusted" {
  type    = list(string)
  default = ["arn:aws:iam::210987654321:root"]

  validation {
    condition     = alltrue([for a in var.trusted : can(regex("^arn:aws:", a))])
    error_message = "Must be an ARN like arn:aws:iam::123456789012:root."
  }
}

resource "aws_s3_bucket_policy" "this" {
  policy = <<-EOT
    {"Resource": "arn:aws:s3:::${var.bucket}/*"}
  EOT
}
`, false), "hardcoded_arn:6", "hardcoded_arn:14", "hardcoded_arn:15", "hardcoded_arn:22", "hardcoded_arn:31")
}

func TestHardcodedAMI(t *testing.T) {
	expect(t, run(t, `
resource "aws_instance" "web" {
  ami = "ami-0abcdef1234567890"
}

resource "aws_instance" "old" {
  ami = "ami-12345678"
}

resource "aws_instance" "ok" {
  ami  = data.aws_ami.al2023.id
  tags = { Note = "ami-0abcdef1234567890 is old" }
}
`, false), "hardcoded_ami_id:3", "hardcoded_ami_id:7")
}

// ---------------------------------------------------------------- state and secrets

func TestRemoteStateDataSource(t *testing.T) {
	expect(t, run(t, `
data "terraform_remote_state" "network" {
  backend = "s3"
}
`, false), "remote_state_data_source:2")
}

func TestSensitiveVariableDefault(t *testing.T) {
	expect(t, run(t, `
variable "password" {
  type      = string
  sensitive = true
  default   = "hunter2"
}

variable "token" {
  type      = string
  sensitive = true
  default   = null
}

variable "name" {
  type    = string
  default = "x"
}
`, false), "sensitive_variable_default:5")
}

// ---------------------------------------------------------------- versions and roots

func TestSharedModuleVersionFloor(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
terraform {
  required_version = "~> 1.9"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0, < 7.0"
    }
    random = {
      source  = "hashicorp/random"
      version = ">= 3.6"
    }
    null = {
      source = "hashicorp/null"
    }
  }
}
`, true), fmt.Sprintf("shared_module_version_floor:%d", sharedOKLines+3),
		fmt.Sprintf("shared_module_version_floor:%d", sharedOKLines+8))
}

func runRoot(t *testing.T, src string) []string {
	t.Helper()
	rootPatterns = []string{"."}
	t.Cleanup(func() { rootPatterns = nil })
	return run(t, src, false)
}

func TestRootModuleBackend(t *testing.T) {
	expect(t, runRoot(t, `
resource "terraform_data" "this" {}
`), "root_module_backend:2")
	expect(t, runRoot(t, `
terraform {
  backend "local" {}
}
`), "root_module_backend:3")
	expect(t, runRoot(t, `
terraform {
  backend "s3" {}
}
`))
	expect(t, runRoot(t, `
terraform {
  cloud {}
}
`))
	// Not a root configuration: the rule does not run.
	rootPatterns = nil
	expect(t, run(t, `
resource "terraform_data" "this" {}
`, false))
}

func TestDocLinkUsesVersionTag(t *testing.T) {
	rs := NewRuleSet("1.2.3")
	if got := rs.Rules[0].Link(); got != "https://github.com/mikejhill/tflint-ruleset-best-practices/blob/v1.2.3/docs/rules/depends_on_redundant.md" {
		t.Errorf("link: %s", got)
	}
	NewRuleSet("0.0.0")
}

// ---------------------------------------------------------------- review round 1

func TestModuleInputDoesNotReplaceDependsOn(t *testing.T) {
	expect(t, run(t, `
resource "aws_iam_role" "app" {}

module "svc" {
  source  = "./svc"
  role_id = aws_iam_role.app.id

  # Every child object must wait for the role, not only those that read role_id.
  depends_on = [aws_iam_role.app]
}
`, false), "depends_on_module:9")
}

func TestDataSourceDependsOnOnlyRedundantForDirectManagedReference(t *testing.T) {
	expect(t, run(t, `
resource "aws_s3_bucket" "b" {}

locals {
  bucket = aws_s3_bucket.b.id
}

data "aws_s3_objects" "via_local" {
  bucket = local.bucket

  # Read after the bucket changes.
  depends_on = [aws_s3_bucket.b]
}

data "aws_s3_objects" "direct" {
  bucket = aws_s3_bucket.b.id

  # Read after the bucket changes.
  depends_on = [aws_s3_bucket.b]
}
`, false), "depends_on_data_source:12", "depends_on_data_source:19", "depends_on_redundant:19")
}

func TestExplicitResourcePrefixKeepsNames(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "a" {}
resource "terraform_data" "b" {}

resource "terraform_data" "c" {
  # Ordering only.
  depends_on = [resource.terraform_data.a, resource.terraform_data.b]
}
`, false))
}

func TestOverriddenObjectsAreSkipped(t *testing.T) {
	src := map[string]string{
		"z.tf": `
resource "terraform_data" "a" {}

resource "terraform_data" "b" {
  input = terraform_data.a.id

  # Ordering.
  depends_on = [terraform_data.a]
}
`,
		"override.tf": `
resource "terraform_data" "b" {
  input = "literal"
}
`,
	}
	runner := helper.TestRunner(t, src)
	if err := NewDependsOnRedundantRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("override-merged object reported: %v", runner.Issues)
	}
}

func TestCommentsBlockAutofix(t *testing.T) {
	src := `
resource "terraform_data" "a" {}

resource "terraform_data" "b" {
  input = terraform_data.a.id
  depends_on = [
    terraform_data.a,
    # tflint-ignore: depends_on_redundant
    terraform_data.a,
  ]
}
`
	runner := helper.TestRunner(t, map[string]string{"main.tf": src})
	if err := NewDependsOnRedundantRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) == 0 {
		t.Fatal("expected issues")
	}
	helper.AssertChanges(t, map[string]string{}, runner.Changes())
}

func TestSourceArgumentOfResourceIsAReference(t *testing.T) {
	expect(t, run(t, `
resource "local_file" "original" {}

resource "local_file" "copy" {
  source     = local_file.original.filename
  depends_on = [local_file.original]
}
`, false), "depends_on_redundant:6", "depends_on_undocumented:6")
}

func TestDependsOnScopes(t *testing.T) {
	expect(t, run(t, `
locals {
  depends_on = [1]
}

data "aws_s3_objects" "none" {
  bucket     = "x"
  depends_on = []
}

module "m" {
  source     = "./m"
  depends_on = []
}

check "health" {
  data "terraform_remote_state" "other" {
    backend    = "s3"
    depends_on = [module.m]
  }

  assert {
    condition     = data.terraform_remote_state.other.outputs != null
    error_message = "the other configuration has no outputs"
  }
}
`, false), "depends_on_undocumented:19", "remote_state_data_source:17")
}

func TestCountLengthInsideToggleIsFine(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "one" {
  count = length(var.names) > 0 ? 1 : 0
}

resource "terraform_data" "many" {
  count = (length(var.names))
}
`, false), "count_from_length:7")
}

func TestOpenTofuEnabledIsAGate(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
resource "aws_s3_bucket" "logs" {
  lifecycle {
    enabled = local.create
  }
}
`, true))
}

func TestNestedFlagIsUsed(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
variable "create_extra" {
  type     = bool
  default  = false
  nullable = false
}

resource "aws_s3_bucket" "extra" {
  count = var.create ? (var.create_extra ? 1 : 0) : 0
}
`, true))
}

func TestForEachValuesAreNotSwitches(t *testing.T) {
	withReadme(t, readme)
	n := sharedOKLines
	expect(t, run(t, sharedOK+`
resource "aws_iam_role" "other" {
  for_each = local.create ? { only = var.tag } : {}
}
`, true), fmt.Sprintf("shared_module_secondary_toggle:%d", n+2))
}

func TestSensitiveDefaultInParentheses(t *testing.T) {
	expect(t, run(t, `
variable "a" {
  sensitive = (true)
  default   = "secret"
}

variable "b" {
  sensitive = true
  default   = (null)
}
`, false), "sensitive_variable_default:4")
}

func TestLegacyProviderVersionString(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
terraform {
  required_providers {
    aws = "~> 5.0"
  }
}
`, true), fmt.Sprintf("shared_module_version_floor:%d", sharedOKLines+4))
}

func TestPresenceRulesTrustJSONFiles(t *testing.T) {
	sharedPatterns, rootPatterns = []string{"."}, []string{"."}
	t.Cleanup(func() { sharedPatterns, rootPatterns = nil, nil })
	withReadme(t, readme)
	main := "resource \"terraform_data\" \"this\" {\n  count = var.create ? 1 : 0\n}\n"
	count := func(rule tflint.Rule, files map[string]string) int {
		runner := helper.TestRunner(t, files)
		if err := rule.Check(runner); err != nil {
			t.Fatal(err)
		}
		return len(runner.Issues)
	}
	vars := map[string]string{"main.tf": main,
		"variables.tf.json": `{"variable": {"create": {"type": "bool", "default": true, "nullable": false}}}`}
	if n := count(NewSharedModuleCreateVariableRule(), vars); n != 0 {
		t.Errorf("create declared in JSON still reported %d times", n)
	}
	if n := count(NewRootModuleBackendRule(), vars); n != 1 {
		t.Errorf("JSON without a terraform block must not hide a missing backend; got %d issues", n)
	}
	backend := map[string]string{"main.tf": main,
		"backend.tf.json": `{"terraform": {"backend": {"s3": {}}}}`}
	if n := count(NewRootModuleBackendRule(), backend); n != 0 {
		t.Errorf("backend declared in JSON still reported %d times", n)
	}
}

// ---------------------------------------------------------------- review round 2

func TestInstanceReferenceKeepsWholeDependsOn(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "r" {
  count = 2
}

locals {
  first = terraform_data.r[0].id
}

resource "terraform_data" "direct" {
  input = terraform_data.r[0].id

  # Wait for every instance.
  depends_on = [terraform_data.r]
}

resource "terraform_data" "via_local" {
  input = local.first

  # Wait for every instance.
  depends_on = [terraform_data.r]
}

resource "terraform_data" "dup" {
  # Ordering.
  depends_on = [terraform_data.r[0], terraform_data.r[0]]
}
`, false), "depends_on_redundant:26")
}

func TestJSONOverrideSilencesRedundancy(t *testing.T) {
	runner := helper.TestRunner(t, map[string]string{
		"main.tf": `
resource "terraform_data" "a" {}

resource "terraform_data" "b" {
  input = terraform_data.a.id

  # Ordering.
  depends_on = [terraform_data.a]
}
`,
		"override.tf.json": `{"resource": {"terraform_data": {"b": {"input": "literal"}}}}`,
	})
	if err := NewDependsOnRedundantRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("reported despite JSON override: %v", runner.Issues)
	}
}

func TestEphemeralDependsOnNeedsDirectReference(t *testing.T) {
	expect(t, run(t, `
resource "aws_secretsmanager_secret" "s" {}

locals {
  id = aws_secretsmanager_secret.s.id
}

ephemeral "aws_secretsmanager_secret_version" "v" {
  secret_id = local.id

  # Open after the secret changes.
  depends_on = [aws_secretsmanager_secret.s]
}
`, false))
}

// count orders the whole call, but depends_on also keeps the child's data sources from
// reading at plan time, so it stays.
func TestModuleCountDoesNotReplaceDependsOn(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "a" {}

module "m" {
  source = "./m"
  count  = terraform_data.a.output == null ? 0 : 1

  # Ordering.
  depends_on = [terraform_data.a]
}
`, false), "depends_on_module:9")
}

func TestAlwaysOffGateDoesNotUseFlag(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
variable "create_unused" {
  type     = bool
  default  = true
  nullable = false
}

resource "aws_s3_bucket" "never" {
  count = 0
}
`, true), fmt.Sprintf("shared_module_create_flag:%d", sharedOKLines+2))
}

func TestSecondaryToggleUsesGateMeaning(t *testing.T) {
	withReadme(t, readme)
	n := sharedOKLines
	expect(t, run(t, sharedOK+`
variable "enabled" {
  type    = bool
  default = true
}

variable "create_extra" {
  type     = bool
  default  = true
  nullable = false
}

resource "aws_iam_role" "switched" {
  count = local.create && var.enabled ? 1 : 0
}

resource "aws_iam_role" "payload" {
  for_each = local.create ? { only = var.create_extra } : {}
}
`, true), fmt.Sprintf("shared_module_create_flag:%d", n+7),
		fmt.Sprintf("shared_module_secondary_toggle:%d", n+17))
}

func TestCountLengthInConditionalBranch(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "many" {
  count = var.enabled ? length(var.names) : 0
}
`, false), "count_from_length:3")
}

// ---------------------------------------------------------------- review round 3

func TestConstantGateDoesNotUseFlag(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
variable "create_unused" {
  type     = bool
  default  = true
  nullable = false
}

resource "aws_s3_bucket" "never" {
  count = var.create_unused ? 0 : 0
}
`, true), fmt.Sprintf("shared_module_create_flag:%d", sharedOKLines+2))
}

func TestComparisonSwitchCounts(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
variable "enabled" {
  type    = bool
  default = true
}

resource "aws_iam_role" "compared" {
  count = var.create && (var.enabled == true) ? 1 : 0
}
`, true))
}

func TestCountLengthInArithmetic(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "double" {
  count = length(var.names) * 2
}

resource "terraform_data" "capped" {
  count = min(5, length(var.names))
}
`, false), "count_from_length:3", "count_from_length:7")
}

func TestIndexedDuplicateWithResourcePrefix(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "r" {
  count = 2
}

resource "terraform_data" "x" {
  # Ordering.
  depends_on = [terraform_data.r[0], resource.terraform_data.r[0]]
}
`, false), "depends_on_redundant:8")
}

type fakeEntry struct{ name string }

func (f fakeEntry) Name() string               { return f.name }
func (f fakeEntry) IsDir() bool                { return false }
func (f fakeEntry) Type() os.FileMode          { return 0 }
func (f fakeEntry) Info() (os.FileInfo, error) { return nil, os.ErrNotExist }

func TestTofuOverrideSilencesRedundancy(t *testing.T) {
	withDir(t, []string{"main.tf", "override.tofu"}, nil)
	runner := helper.TestRunner(t, map[string]string{"main.tf": `
resource "terraform_data" "a" {}

resource "terraform_data" "b" {
  input = terraform_data.a.id

  # Ordering.
  depends_on = [terraform_data.a]
}
`})
	if err := NewDependsOnRedundantRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("reported despite override.tofu: %v", runner.Issues)
	}
}

// With call_module_type, TFLint hands the plugin a called child module while the process
// stays in the caller's folder; the module folder comes from the files.
func TestModuleDirFollowsFiles(t *testing.T) {
	runner := helper.TestRunner(t, map[string]string{filepath.Join("modules", "queue", "main.tf"): "locals {}\n"})
	dir, err := moduleDir(runner)
	if err != nil || dir != "modules/queue" {
		t.Fatalf("moduleDir = %q, %v", dir, err)
	}
	sharedPatterns = []string{"modules/*"}
	t.Cleanup(func() { sharedPatterns = nil })
	if ok, err := matchesAny(runner, sharedPatterns); !ok || err != nil {
		t.Fatalf("child module must match modules/*: %v %v", ok, err)
	}
}

// ---------------------------------------------------------------- review round 4

func TestFolderOfUsesStartFolder(t *testing.T) {
	orig := filepath.Join(string(filepath.Separator), "repo")
	cases := map[string]string{
		"main.tf":                     orig,
		"live/prod/main.tf":           filepath.Join(orig, "live", "prod"),
		"modules/queue/main.tf":       filepath.Join(orig, "modules", "queue"),
		"live/prod/.terraform/m/n.tf": filepath.Join(orig, "live", "prod", ".terraform", "m"),
		"../other/main.tf":            filepath.Join(string(filepath.Separator), "other"),
	}
	for name, want := range cases {
		if got := folderOf(orig, []string{filepath.FromSlash(name)}); got != want {
			t.Errorf("folderOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func withDir(t *testing.T, names []string, err error) {
	t.Helper()
	readDir = func(dir string) ([]os.DirEntry, error) {
		inWorkingFolder(t, dir)
		out := make([]os.DirEntry, len(names))
		for i, n := range names {
			out[i] = fakeEntry{n}
		}
		return out, err
	}
	t.Cleanup(func() { readDir = os.ReadDir })
}

const redundantPair = `
resource "terraform_data" "a" {}

resource "terraform_data" "b" {
  input = terraform_data.a.id

  # Ordering.
  depends_on = [terraform_data.a]
}
`

func redundantIssues(t *testing.T) int {
	t.Helper()
	runner := helper.TestRunner(t, map[string]string{"main.tf": redundantPair})
	if err := NewDependsOnRedundantRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	return len(runner.Issues)
}

func TestUnseenConfigurationSilencesRedundancy(t *testing.T) {
	withDir(t, []string{"main.tf", "wiring.tofu"}, nil)
	if n := redundantIssues(t); n != 0 {
		t.Errorf("same-stem .tofu: %d issues", n)
	}
	withDir(t, nil, os.ErrPermission)
	if n := redundantIssues(t); n != 0 {
		t.Errorf("unreadable folder: %d issues", n)
	}
	withDir(t, []string{"main.tf", ".scratch_override.tofu"}, nil)
	if n := redundantIssues(t); n != 1 {
		t.Errorf("hidden files are ignored by Terraform and OpenTofu: %d issues", n)
	}
}

func TestResourceNamedModuleKeepsItsKind(t *testing.T) {
	expect(t, run(t, `
module "x" {
  source = "./x"
  count  = 1
}

resource "terraform_data" "y" {
  # Ordering.
  depends_on = [resource.module.x[0], module.x[0]]
}
`, false))
}

func TestQuantityIsNotASwitch(t *testing.T) {
	withReadme(t, readme)
	n := sharedOKLines
	expect(t, run(t, sharedOK+`
variable "large" {
  type    = bool
  default = false
}

variable "enabled" {
  type    = bool
  default = true
}

resource "aws_iam_role" "sized" {
  count = var.create ? (var.large ? 2 : 1) : 0
}

resource "aws_iam_role" "filtered" {
  for_each = var.create ? { for k in ["one"] : k => k if var.enabled } : {}
}
`, true), fmt.Sprintf("shared_module_secondary_toggle:%d", n+12))
}

func TestCappedCountIsAToggle(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "one" {
  count = min(1, length(var.names))
}

resource "terraform_data" "maybe" {
  count = try(1, length(var.names))
}
`, false))
}

func TestConstantArithmeticGateDoesNotUseFlag(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
variable "create_unused" {
  type     = bool
  default  = true
  nullable = false
}

resource "aws_s3_bucket" "never" {
  count = var.create_unused ? (1 - 1) : 0
}
`, true), fmt.Sprintf("shared_module_create_flag:%d", sharedOKLines+2))
}

func TestJSONOnlyCountsWhatItDeclares(t *testing.T) {
	sharedPatterns, rootPatterns = []string{"."}, []string{"."}
	t.Cleanup(func() { sharedPatterns, rootPatterns = nil, nil })
	withReadme(t, readme)
	main := "resource \"terraform_data\" \"this\" {\n  count = var.create ? 1 : 0\n}\n"
	issues := func(rule tflint.Rule, json string) int {
		runner := helper.TestRunner(t, map[string]string{"main.tf": main, "extra.tf.json": json})
		if err := rule.Check(runner); err != nil {
			t.Fatal(err)
		}
		return len(runner.Issues)
	}
	if n := issues(NewRootModuleBackendRule(), `{"terraform": {"required_version": ">= 1.10"}}`); n != 1 {
		t.Errorf("required_version alone must not hide a missing backend: %d", n)
	}
	repeated := `{"variable": {"create": {"type": "bool"}}, "variable": {"name": {"type": "string"}}}`
	if n := issues(NewSharedModuleCreateVariableRule(), repeated); n != 0 {
		t.Errorf("repeated variable keys must merge: %d", n)
	}
}

// ---------------------------------------------------------------- review round 5

func TestResourceTypeNamedModuleIsNotTheModuleCall(t *testing.T) {
	expect(t, run(t, `
module "x" {
  source = "./x"
}

resource "module" "x" {}

resource "terraform_data" "y" {
  # Ordering.
  depends_on = [resource.module.x, module.x]
}
`, false))
}

func TestCountLengthInsideTry(t *testing.T) {
	expect(t, run(t, `
resource "terraform_data" "a" {
  count = try(length(var.names), 0)
}

resource "terraform_data" "b" {
  count = coalesce(length(var.names), 0)
}
`, false), "count_from_length:3", "count_from_length:7")
}

func TestSwitchThroughLocalZero(t *testing.T) {
	withReadme(t, readme)
	expect(t, run(t, sharedOK+`
locals {
  zero = 0
}

variable "enabled" {
  type    = bool
  default = true
}

resource "aws_iam_role" "local_zero" {
  count = var.create ? (var.enabled ? 1 : local.zero) : 0
}
`, true))
}

func TestFilterReadingElementIsNotASwitch(t *testing.T) {
	withReadme(t, readme)
	n := sharedOKLines
	expect(t, run(t, sharedOK+`
variable "extra" {
  type    = bool
  default = false
}

resource "aws_iam_role" "partial" {
  for_each = var.create ? { for k in ["base", "extra"] : k => k if k == "base" || var.extra } : {}
}
`, true), fmt.Sprintf("shared_module_secondary_toggle:%d", n+7))
}

func TestTofuFilesSilencePresenceRules(t *testing.T) {
	rootPatterns = []string{"."}
	t.Cleanup(func() { rootPatterns = nil })
	withDir(t, []string{"main.tf", "backend.tofu"}, nil)
	runner := helper.TestRunner(t, map[string]string{"main.tf": "resource \"terraform_data\" \"this\" {}\n"})
	if err := NewRootModuleBackendRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("backend may be in backend.tofu: %v", runner.Issues)
	}
}
