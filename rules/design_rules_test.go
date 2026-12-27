package rules

import (
	"testing"

	"github.com/terraform-linters/tflint-plugin-sdk/helper"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// ruleCase is a configuration and how many issues a rule reports in it.
type ruleCase struct {
	name string
	src  string
	want int
}

func checkCases(t *testing.T, rule tflint.Rule, cases []ruleCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(rule.Name()+"/"+c.name, func(t *testing.T) {
			if got := issueLines(t, rule, c.src); len(got) != c.want {
				t.Errorf("got issues on lines %v, want %d issues", got, c.want)
			}
		})
	}
}

func TestSecretVariableNotSensitive(t *testing.T) {
	checkCases(t, NewSecretVariableNotSensitiveRule(), []ruleCase{
		{"unmarked", `variable "db_password" { type = string }`, 1},
		{"untyped", `variable "api_key" {}`, 1},
		{"sensitive false", "variable \"token\" {\n  type = string\n  sensitive = false\n}", 1},
		{"sensitive", "variable \"db_password\" {\n  type = string\n  sensitive = true\n}", 0},
		{"ephemeral", "variable \"db_password\" {\n  type = string\n  ephemeral = true\n}", 0},
		{"switch", `variable "create_secret" { type = bool }`, 0},
		{"describes a secret", `variable "secret_name" { type = string }`, 0},
		{"map", `variable "secret" { type = map(string) }`, 0},
		{"paging marker", `variable "pagination_token" { type = string }`, 0},
		{"untyped switch", `variable "create_secret" { default = false }`, 0},
	})
}

func TestSecretDataSource(t *testing.T) {
	checkCases(t, NewSecretDataSourceRule(), []ruleCase{
		{"secret", `data "aws_secretsmanager_secret_version" "db" { secret_id = "db" }`, 1},
		{"in a check", "check \"c\" {\n  data \"azurerm_key_vault_secret\" \"db\" {}\n}", 1},
		{"decrypted parameter", "data \"aws_ssm_parameter\" \"p\" {\n  name = \"p\"\n  with_decryption = true\n}", 1},
		{"published parameter in a template", "data \"aws_ssm_parameter\" \"p\" {\n  name = \"/aws/service/eks/${var.v}/id\"\n  with_decryption = true\n}", 0},
		{"published parameter", "data \"aws_ssm_parameter\" \"p\" {\n  name = \"/aws/service/x\"\n  with_decryption = true\n}", 0},
		{"plain parameter", `data "aws_ssm_parameter" "p" { name = "p" }`, 0},
		{"metadata only", `data "aws_secretsmanager_secret" "db" { name = "db" }`, 0},
		{"metadata of a version", `data "google_secret_manager_secret_version" "x" { fetch_secret_data = false }`, 0},
		{"ephemeral", `ephemeral "aws_secretsmanager_secret_version" "db" { secret_id = "db" }`, 0},
	})
}

func TestEscapeHatches(t *testing.T) {
	checkCases(t, NewProvisionerRule(), []ruleCase{
		{"local-exec", "resource \"terraform_data\" \"x\" {\n  provisioner \"local-exec\" {\n    command = \"true\"\n  }\n}", 1},
		{"none", `resource "terraform_data" "x" {}`, 0},
	})
	checkCases(t, NewNullResourceRule(), []ruleCase{
		{"null_resource", `resource "null_resource" "x" {}`, 1},
		{"null_data_source", `data "null_data_source" "x" {}`, 1},
		{"terraform_data", `resource "terraform_data" "x" {}`, 0},
	})
	checkCases(t, NewExternalDataSourceRule(), []ruleCase{
		{"external", `data "external" "x" { program = ["true"] }`, 1},
		{"other", `data "http" "x" { url = "https://example.com" }`, 0},
	})
	checkCases(t, NewIgnoreChangesAllRule(), []ruleCase{
		{"all", "resource \"aws_instance\" \"x\" {\n  lifecycle {\n    ignore_changes = all\n  }\n}", 1},
		{"list", "resource \"aws_instance\" \"x\" {\n  lifecycle {\n    ignore_changes = [ami]\n  }\n}", 0},
	})
}

func TestNondeterministicFunction(t *testing.T) {
	checkCases(t, NewNondeterministicFunctionRule(), []ruleCase{
		{"argument", `resource "aws_s3_object" "x" { key = "${uuid()}.txt" }`, 1},
		{"nested block", "resource \"x_y\" \"x\" {\n  setting {\n    at = formatdate(\"YYYY\", timestamp())\n  }\n}", 1},
		{"module input", "module \"x\" {\n  source = \"./x\"\n  at = plantimestamp()\n}", 1},
		{"through a local, once", `
locals {
  tags = { at = timestamp() }
}
resource "aws_instance" "a" { tags = local.tags }
resource "aws_instance" "b" { tags = local.tags }
`, 1},
		{"unused local", "locals {\n  at = timestamp()\n}\noutput \"at\" { value = local.at }", 0},
		{"ignored argument", "resource \"aws_instance\" \"x\" {\n  tags = { at = timestamp() }\n  lifecycle {\n    ignore_changes = [tags]\n  }\n}", 0},
		{"ignored tag", "resource \"aws_instance\" \"x\" {\n  tags = { at = timestamp() }\n  lifecycle {\n    ignore_changes = [tags[\"at\"]]\n  }\n}", 0},
		{"run trigger", `resource "terraform_data" "x" { triggers_replace = timestamp() }`, 0},
		{"input is not a trigger", `resource "terraform_data" "x" { input = timestamp() }`, 1},
		{"module named like a trigger", "module \"terraform_data\" {\n  source = \"./x\"\n  triggers_replace = timestamp()\n}", 1},
		{"other attribute of a local", `
locals {
  config = { name = "stable", created = timestamp() }
}
resource "aws_s3_object" "x" { key = local.config.name }
resource "aws_s3_object" "y" { key = local.config["name"] }
`, 0},
		{"read attribute of a local", `
locals {
  config = { name = "stable", created = timestamp() }
}
resource "aws_s3_object" "x" { key = local.config.created }
`, 1},
		{"ignored nested block", `
resource "aws_launch_template" "x" {
  tag_specifications {
    tags = { at = timestamp() }
  }
  lifecycle {
    ignore_changes = [tag_specifications]
  }
}
`, 0},
		{"another tag is ignored", `
resource "aws_instance" "x" {
  tags = { at = timestamp(), id = uuid() }
  lifecycle {
    ignore_changes = [tags["at"]]
  }
}
`, 1},
		{"ignored tag in merge", `
resource "aws_instance" "x" {
  tags = merge(var.tags, { at = timestamp() })
  lifecycle {
    ignore_changes = [tags["at"]]
  }
}
`, 0},
		{"dynamic block", `
resource "x_y" "x" {
  dynamic "setting" {
    for_each = var.settings
    content {
      at = timestamp()
    }
  }
}
`, 1},
		{"branch that never runs", `resource "x_y" "x" { bucket = false ? uuid() : "stable" }`, 0},
		{"comparison with the time", `resource "x_y" "x" { on = timecmp(timestamp(), var.end) > 0 ? "a" : "b" }`, 0},
		{"growing cycle", "locals {\n  a = { nested = local.a }\n}\nresource \"x_y\" \"x\" { b = local.a }", 0},
		{"growing read cycle", "locals {\n  a = local.a.value\n}\nresource \"x_y\" \"x\" { b = local.a }", 0},
		{"other list element", "locals {\n  n = [\"stable\", uuid()]\n}\nresource \"x_y\" \"x\" { b = local.n[0] }", 0},
		{"read list element", "locals {\n  n = [\"stable\", uuid()]\n}\nresource \"x_y\" \"x\" { b = local.n[1] }", 1},
		{"unused fallback", `resource "x_y" "x" { b = [try("fixed", uuid()), coalesce("fixed", timestamp())] }`, 0},
		{"used fallback", `resource "x_y" "x" { b = coalesce(var.b, uuid()) }`, 1},
		{"replaced in merge", `resource "x_y" "x" { tags = merge({ at = timestamp() }, { at = "fixed" }) }`, 0},
		{"replaced local in merge", "locals {\n  t = { at = timestamp() }\n}\nresource \"x_y\" \"x\" { tags = merge(local.t, { at = \"fixed\" }) }", 0},
		{"wins in merge", `resource "x_y" "x" { tags = merge({ at = "fixed" }, { at = timestamp() }) }`, 1},
		{"no instances", "resource \"x_y\" \"x\" {\n  count = 0\n  b = uuid()\n}", 0},
		{"constant local switch", "locals {\n  on = true\n}\nresource \"x_y\" \"x\" { b = local.on ? \"a\" : uuid() }", 0},
		{"loop variable named local", "locals {\n  at = timestamp()\n}\nresource \"x_y\" \"x\" { b = [for local in var.x : local.at] }", 0},
		{"quoted ignore", "resource \"x_y\" \"x\" {\n  b = uuid()\n  lifecycle {\n    ignore_changes = [\"b\"]\n  }\n}", 0},
		{"versioned store", "resource \"terraform_data\" \"x\" {\n  store {\n    input = uuid()\n    version = 1\n  }\n}", 0},
		{"unversioned store", "resource \"terraform_data\" \"x\" {\n  store {\n    input = uuid()\n  }\n}", 1},
		{"fallback after an empty string", "locals {\n  n = \"\"\n}\nresource \"x_y\" \"x\" { b = coalesce(local.n, uuid()) }", 1},
		{"replaced by a local in merge", `
locals {
  defaults  = { at = timestamp() }
  overrides = { at = "2024-01-01" }
}
resource "x_y" "x" { tags = merge(local.defaults, local.overrides) }
`, 0},
		{"switched off by a local", `
locals {
  on = false
}
resource "x_y" "x" {
  count = local.on ? 1 : 0
  b     = uuid()
}
`, 0},
		{"declared optional attribute", `
variable "config" {
  type     = object({ id = optional(string) })
  nullable = false
}
resource "x_y" "x" { b = try(var.config.id, uuid()) }
`, 0},
		{"undeclared attribute", "variable \"config\" { type = any }\nresource \"x_y\" \"x\" { b = try(var.config.id, uuid()) }", 1},
		{"object key", `resource "x_y" "x" { b = { (uuid()) = "fixed" } }`, 1},
		{"cyclic local", "locals {\n  a = local.a\n}\nresource \"x_y\" \"x\" { b = local.a }", 0},
		{"stable", `resource "aws_s3_object" "x" { key = uuidv5("dns", "example.com") }`, 0},
	})
}

func TestVariableTypeAny(t *testing.T) {
	checkCases(t, NewVariableTypeAnyRule(), []ruleCase{
		{"any", `variable "x" { type = any }`, 1},
		{"nested", `variable "x" { type = map(object({ v = optional(any) })) }`, 1},
		{"attribute named any", `variable "x" { type = object({ any = string }) }`, 0},
		{"exact", `variable "x" { type = map(string) }`, 0},
	})
}

func TestForEachUnknownKey(t *testing.T) {
	const subnets = `
resource "aws_subnet" "this" {
  for_each = var.subnets
}

resource "aws_vpc" "this" {
  count = var.create ? 1 : 0
}

locals {
  ids = aws_subnet.this[*].id
}
`
	gate := func(expr string) string {
		return subnets + "resource \"aws_route\" \"x\" {\n  for_each = " + expr + "\n}\n"
	}
	checkCases(t, NewForEachUnknownKeyRule(), []ruleCase{
		{"splat", gate(`toset(aws_subnet.this[*].id)`), 1},
		{"for", gate(`toset([for s in aws_subnet.this : s.id])`), 1},
		{"tuple", gate(`toset(concat(["x"], [aws_vpc.this[0].arn]))`), 1},
		{"through a local", gate(`toset(local.ids)`), 1},
		{"map key", gate(`{ for s in aws_subnet.this : s.id => s }`), 1},
		{"template key", gate(`{ for s in aws_subnet.this : "x-${s.id}" => s }`), 1},
		{"object key", gate(`{ (aws_vpc.this[0].id) = 1 }`), 1},
		{"in a toggle", gate(`var.create ? toset(aws_subnet.this[*].id) : toset([])`), 1},
		{"merged", gate(`merge(var.x, { for s in aws_subnet.this : s.id => s })`), 1},
		{"zipmap", gate(`zipmap(aws_subnet.this[*].id, var.names)`), 1},
		{"no instances", "resource \"x_y\" \"none\" { count = 0 }\n" + gate(`toset(x_y.none[*].id)`), 0},
		{"for over nothing", gate(`toset([for x in [] : aws_vpc.this[0].id])`), 0},
		{"template object key", gate(`{ "x-${aws_vpc.this[0].id}" = 1 }`), 1},
		{"keyed instance", gate(`toset([aws_subnet.this["a"].id])`), 1},
		{"local value", "locals {\n  vpc = aws_vpc.this[0].id\n}\n" + gate(`toset([local.vpc])`), 1},
		{"configured arn", "resource \"x_target\" \"t\" { arn = var.arn }\n" + gate(`toset([x_target.t.arn])`), 0},
		{"whole resource", gate(`aws_subnet.this`), 0},
		{"value only", gate(`{ for k, s in aws_subnet.this : k => s.id }`), 0},
		{"object value", gate(`{ main = aws_vpc.this[0].id }`), 0},
		{"object literal key named id", gate(`{ id = aws_vpc.this[0].id }`), 0},
		{"configured attribute", gate(`toset(aws_subnet.this[*].cidr_block)`), 0},
		{"variable", gate(`toset(var.subnet_ids)`), 0},
		{"variable objects", gate(`{ for s in var.subnets : s.id => s }`), 0},
		{"data source", "data \"aws_vpc\" \"v\" {}\n" + gate(`toset([data.aws_vpc.v.id])`), 0},
		{"cyclic local", "locals {\n  a = local.a\n}\n" + gate(`local.a`), 0},
	})
}

func TestOutputUnguardedIndex(t *testing.T) {
	const role = `
locals {
  n = var.create ? 1 : 0
}

resource "aws_iam_role" "this" {
  count = local.n
}

resource "aws_iam_role" "always" {
  count = 1
}

module "part" {
  count  = var.create ? 1 : 0
  source = "./modules/part"
}
`
	value := func(expr string) string { return role + "output \"x\" {\n  value = " + expr + "\n}\n" }
	checkCases(t, NewOutputUnguardedIndexRule(), []ruleCase{
		{"plain", value(`aws_iam_role.this[0].arn`), 1},
		{"in a template", value(`"x-${aws_iam_role.this[0].name}"`), 1},
		{"module", value(`module.part[0].id`), 1},
		{"outside the guard", value(`[try(aws_iam_role.this[0].arn, null), aws_iam_role.this[0].name]`), 1},
		{"try", value(`try(aws_iam_role.this[0].arn, null)`), 0},
		{"conditional", value(`var.create ? aws_iam_role.this[0].arn : null`), 0},
		{"one", value(`one(aws_iam_role.this[*].arn)`), 0},
		{"in a condition", value(`aws_iam_role.this[0].arn == "" ? "a" : "b"`), 1},
		{"after a test", value(`length(aws_iam_role.this) > 0 && aws_iam_role.this[0].arn != ""`), 0},
		{"in a for over the resource", value(`[for r in aws_iam_role.this : aws_iam_role.this[0].arn]`), 0},
		{"in a for over a variable", value(`[for r in var.x : aws_iam_role.this[0].arn]`), 1},
		{"loop over what the count tests", `
resource "aws_acm_certificate" "cert" {
  count = length(var.domains) > 0 ? 1 : 0
}
output "records" {
  value = [for d in var.domains : [for o in aws_acm_certificate.cert[0].options : o.name if o.domain == d]]
}
`, 0},
		{"filtered for", value(`[for r in var.x : aws_iam_role.this[0].arn if var.create]`), 0},
		{"collection of a for", value(`[for r in aws_iam_role.this[0].policies : r]`), 1},
		{"constant local count", "locals {\n  on = true\n}\nresource \"x_y\" \"on\" { count = local.on ? 1 : 0 }\n" + value(`x_y.on[0].id`), 0},
		{"constant count", "resource \"x_y\" \"on\" { count = true ? 1 : 0 }\n" + value(`x_y.on[0].id`), 0},
		{"always created", value(`aws_iam_role.always[0].arn`), 0},
	})
}

func TestSharedModuleNullableVariable(t *testing.T) {
	checkCases(t, NewSharedModuleNullableVariableRule(), []ruleCase{
		{"default", "variable \"x\" {\n  type = string\n  default = \"a\"\n}", 1},
		{"nullable false", "variable \"x\" {\n  default = \"a\"\n  nullable = false\n}", 0},
		{"nullable on purpose", "variable \"x\" {\n  default = \"a\"\n  nullable = true\n}", 0},
		{"default null", "variable \"x\" {\n  default = null\n}", 0},
		{"computed null", "variable \"x\" {\n  default = true ? null : \"x\"\n}", 0},
		{"required", `variable "x" { type = string }`, 0},
		{"create has its own rule", "variable \"create\" {\n  default = true\n}", 0},
	})
}

func TestSharedModuleOutputObject(t *testing.T) {
	const role = "resource \"aws_iam_role\" \"this\" {\n  count = 1\n}\n"
	value := func(expr string) string { return role + "output \"x\" {\n  value = " + expr + "\n}\n" }
	checkCases(t, NewSharedModuleOutputObjectRule(), []ruleCase{
		{"whole", value(`aws_iam_role.this`), 1},
		{"instance in try", value(`try(aws_iam_role.this[0], null)`), 1},
		{"one of splat", value(`one(aws_iam_role.this[*])`), 1},
		{"conditional", value(`var.create ? aws_iam_role.this[0] : null`), 1},
		{"copied map", value(`{ for k, v in aws_iam_role.this : k => v }`), 1},
		{"attribute", value(`try(aws_iam_role.this[0].arn, null)`), 0},
		{"mapped attribute", value(`{ for k, v in aws_iam_role.this : k => v.arn }`), 0},
		{"splat attribute", value(`aws_iam_role.this[*].arn`), 0},
		{"variable", value(`var.x`), 0},
		{"module", "module \"part\" { source = \"./part\" }\n" + value(`module.part`), 0},
		{"narrowed by type", role + "output \"x\" {\n  type = object({ arn = string })\n  value = aws_iam_role.this[0]\n}\n", 0},
		{"type any", role + "output \"x\" {\n  type = any\n  value = aws_iam_role.this[0]\n}\n", 1},
	})
}

func TestSharedModuleParentSource(t *testing.T) {
	call := func(src string) string { return "module \"x\" {\n  source = " + src + "\n}\n" }
	checkCases(t, NewSharedModuleParentSourceRule(), []ruleCase{
		{"sibling", call(`"../vpc"`), 1},
		{"submodule", call(`"./modules/part"`), 0},
		{"registry", call(`"terraform-aws-modules/vpc/aws"`), 0},
		{"computed", call(`var.source`), 0},
	})
}

func TestSharedModuleEnvironmentSwitch(t *testing.T) {
	size := func(expr string) string { return "resource \"aws_instance\" \"x\" {\n  size = " + expr + "\n}\n" }
	checkCases(t, NewSharedModuleEnvironmentSwitchRule(), []ruleCase{
		{"equal", size(`var.environment == "prod" ? 3 : 1`), 1},
		{"reversed", size(`"prod" != var.env ? 1 : 3`), 1},
		{"contains", size(`contains(["prod", "staging"], var.stage) ? 3 : 1`), 1},
		{"local", "locals {\n  is_prod = var.environment == \"prod\"\n}\n", 1},
		{"used as text", size(`"web-${var.environment}"`), 0},
		{"empty test", size(`var.environment == "" ? 1 : 2`), 0},
		{"build stage", size(`var.stage == "compile" ? 1 : 2`), 0},
		{"another variable", size(`var.tier == "gold" ? 3 : 1`), 0},
		{"validation", `
variable "environment" {
  type = string
  validation {
    condition     = contains(["prod", "dev"], var.environment)
    error_message = "Unknown."
  }
}
`, 0},
	})
}

func TestSharedModuleWorkspace(t *testing.T) {
	checkCases(t, NewSharedModuleWorkspaceRule(), []ruleCase{
		{"argument", `resource "aws_s3_bucket" "x" { bucket = "x-${terraform.workspace}" }`, 1},
		{"local", "locals {\n  w = terraform.workspace\n}", 1},
		{"variable", `resource "aws_s3_bucket" "x" { bucket = var.workspace }`, 0},
	})
}

func TestRootModuleVersionCeiling(t *testing.T) {
	tf := func(version, provider string) string {
		return "terraform {\n  required_version = \"" + version + "\"\n  required_providers {\n    aws = {\n      source = \"hashicorp/aws\"\n      version = \"" +
			provider + "\"\n    }\n  }\n}\n"
	}
	checkCases(t, NewRootModuleVersionCeilingRule(), []ruleCase{
		{"both open", tf(">= 1.9", ">= 6.0, != 6.1.0"), 2},
		{"pessimistic", tf("~> 1.17.0", "~> 6.12"), 0},
		{"range", tf(">= 1.9, < 2.0", "<= 6.20"), 0},
		{"exact", tf("1.17.3", "= 6.12.0"), 0},
		{"ceiling in the provider block", tf("~> 1.17.0", ">= 6.0") + "provider \"aws\" {\n  version = \"< 7.0\"\n}\n", 0},
		{"ceiling in another block", tf(">= 1.9", "~> 6.12") + "terraform {\n  required_version = \"< 2.0\"\n}\n", 0},
	})
}

func TestRootModuleStateLock(t *testing.T) {
	backend := func(kind, args string) string {
		return "terraform {\n  backend \"" + kind + "\" {\n" + args + "\n  }\n}\n"
	}
	checkCases(t, NewRootModuleStateLockRule(), []ruleCase{
		{"no lock", backend("s3", "bucket = \"b\"\nkey = \"k\""), 1},
		{"lock off", backend("s3", "bucket = \"b\"\nkey = \"k\"\nuse_lockfile = false"), 1},
		{"lockfile", backend("s3", "bucket = \"b\"\nkey = \"k\"\nuse_lockfile = true"), 0},
		{"dynamodb", backend("s3", "bucket = \"b\"\nkey = \"k\"\ndynamodb_table = \"t\""), 0},
		{"empty table", backend("s3", "bucket = \"b\"\nkey = \"k\"\ndynamodb_table = \"\""), 1},
		{"null lock", backend("s3", "bucket = \"b\"\nkey = \"k\"\nuse_lockfile = null"), 1},
		{"partial", backend("s3", ""), 0},
		{"key passed at init", backend("s3", `bucket = "b"`), 0},
		{"other backend", backend("gcs", `bucket = "b"`), 0},
	})
}

func TestScopedRulesStayInScope(t *testing.T) {
	src := "variable \"x\" {\n  default = \"a\"\n}\n\nresource \"aws_s3_bucket\" \"y\" {\n  bucket = terraform.workspace\n}\n\n" +
		"terraform {\n  required_version = \">= 1.9\"\n}\n"
	expect(t, run(t, src, false))
}

func TestOverrideFilesAreMerged(t *testing.T) {
	sharedPatterns, rootPatterns = []string{"."}, []string{"."}
	t.Cleanup(func() { sharedPatterns, rootPatterns = nil, nil })
	main := `
terraform {
  required_version = ">= 1.9"
  required_providers {
    aws = { source = "hashicorp/aws", version = ">= 6.0" }
    tls = { source = "hashicorp/tls", version = ">= 4.0" }
  }
  backend "s3" {
    bucket = "b"
    key    = "k"
  }
}
variable "token" {
  type = string
}
resource "aws_instance" "x" {
  tags = { at = timestamp() }
  lifecycle {
    ignore_changes  = all
    prevent_destroy = true
  }
}
`
	override := `
terraform {
  required_version = "~> 1.17.0"
  required_providers {
    aws = { source = "hashicorp/aws", version = "~> 6.0" }
  }
  backend "s3" {
    bucket       = "b"
    key          = "k"
    use_lockfile = true
  }
}
variable "token" {
  sensitive = true
}
resource "aws_instance" "x" {
  tags = {}
  lifecycle {
    ignore_changes = [ami]
  }
}
`
	for _, c := range []struct {
		rule          tflint.Rule
		alone, merged int
	}{
		{NewRootModuleVersionCeilingRule(), 3, 1}, // tls stays open
		{NewRootModuleStateLockRule(), 1, 0},
		{NewSecretVariableNotSensitiveRule(), 1, 0},
		{NewIgnoreChangesAllRule(), 1, 1}, // Terraform keeps "all"
		{NewNondeterministicFunctionRule(), 0, 0},
	} {
		for _, files := range []struct {
			files map[string]string
			want  int
		}{
			{map[string]string{"main.tf": main}, c.alone},
			{map[string]string{"main.tf": main, "a_override.tf": override}, c.merged},
		} {
			runner := helper.TestRunner(t, files.files)
			if err := c.rule.Check(runner); err != nil {
				t.Fatal(err)
			}
			if len(runner.Issues) != files.want {
				t.Errorf("%s with %d files: got %d issues, want %d: %v", c.rule.Name(), len(files.files), len(runner.Issues), files.want, runner.Issues)
			}
		}
	}
}

func TestEmptyOverrideKeepsIgnoredChanges(t *testing.T) {
	runner := helper.TestRunner(t, map[string]string{
		"main.tf":     "resource \"x_y\" \"x\" {\n  b = timestamp()\n  lifecycle {\n    ignore_changes = [b]\n  }\n}\n",
		"override.tf": "resource \"x_y\" \"x\" {\n  lifecycle {\n    ignore_changes = []\n  }\n}\n",
	})
	if err := NewNondeterministicFunctionRule().Check(runner); err != nil {
		t.Fatal(err)
	}
	if len(runner.Issues) != 0 {
		t.Errorf("Terraform keeps the list: %v", runner.Issues)
	}
}
