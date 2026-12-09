package rules

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/terraform-linters/tflint-plugin-sdk/helper"
)

func TestDependsOnDataSource(t *testing.T) {
	rule := NewDependsOnDataSourceRule()
	runner := helper.TestRunner(t, map[string]string{"main.tf": `resource "aws_s3_bucket" "b" {}

data "aws_iam_policy_document" "p" {
  depends_on = [aws_s3_bucket.b]
}

data "aws_caller_identity" "me" {}

resource "null_resource" "n" {
  depends_on = [aws_s3_bucket.b]
}
`})
	if err := rule.Check(runner); err != nil {
		t.Fatal(err)
	}
	helper.AssertIssues(t, helper.Issues{{
		Rule: rule,
		Message: "data.aws_iam_policy_document.p uses depends_on, which defers its read to apply time whenever a dependency has pending changes; " +
			"reference the needed attributes instead so values stay known at plan time",
		Range: hcl.Range{Filename: "main.tf", Start: hcl.Pos{Line: 4, Column: 3}, End: hcl.Pos{Line: 4, Column: 13}},
	}}, runner.Issues)
}

func TestDependsOnModule(t *testing.T) {
	rule := NewDependsOnModuleRule()
	runner := helper.TestRunner(t, map[string]string{"main.tf": `resource "aws_s3_bucket" "b" {}

module "app" {
  source     = "./app"
  depends_on = [aws_s3_bucket.b]
}

module "ok" {
  source = "./ok"
  bucket = aws_s3_bucket.b.id
}
`})
	if err := rule.Check(runner); err != nil {
		t.Fatal(err)
	}
	helper.AssertIssues(t, helper.Issues{{
		Rule: rule,
		Message: "module.app uses depends_on, which serializes every object in the module behind its targets " +
			"and defers the module's data sources to apply time; pass the needed outputs as input variables instead",
		Range: hcl.Range{Filename: "main.tf", Start: hcl.Pos{Line: 5, Column: 3}, End: hcl.Pos{Line: 5, Column: 13}},
	}}, runner.Issues)
}

func TestJSONFilesAreSkipped(t *testing.T) {
	rule := NewDependsOnRedundantRule()
	runner := helper.TestRunner(t, map[string]string{"main.tf.json": `{
  "resource": {
    "a": {"x": {}},
    "b": {"y": {"v": "${a.x.id}", "depends_on": ["a.x"]}}
  }
}`})
	if err := rule.Check(runner); err != nil {
		t.Fatal(err)
	}
	helper.AssertIssues(t, helper.Issues{}, runner.Issues)
}
