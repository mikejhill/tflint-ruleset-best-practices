package rules

import "testing"

// Everything in a module, outputs included, waits for the call's count, for_each, and depends_on.
func TestRedundantThroughModuleCall(t *testing.T) {
	cases := map[string]struct {
		call, consumer string
		issues         int
	}{
		"for_each":                  {"for_each = aws_s3_bucket.this", "input = module.part", 1},
		"for_each through a local":  {"for_each = local.buckets", "input = module.part", 1},
		"count":                     {"count = length(aws_s3_bucket.this)", "input = module.part[0].id", 1},
		"depends_on of the call":    {"depends_on = [aws_s3_bucket.this]", "input = module.part.id", 1},
		"one instance only":         {`count = aws_s3_bucket.this["a"].id == "" ? 0 : 1`, "input = module.part[0].id", 0},
		"an input orders its users": {"value = aws_s3_bucket.this", "input = module.part.id", 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			src := `
locals {
  buckets = aws_s3_bucket.this
}

resource "aws_s3_bucket" "this" {
  for_each = var.names
}

module "part" {
  source = "./part"
  ` + c.call + `
}

resource "terraform_data" "user" {
  ` + c.consumer + `
  depends_on = [aws_s3_bucket.this]
}
`
			if got := issueLines(t, NewDependsOnRedundantRule(), src); len(got) != c.issues {
				t.Errorf("issues on lines %v, want %d", got, c.issues)
			}
		})
	}
}

func TestRedundantBesideTheCall(t *testing.T) {
	src := `
resource "aws_s3_bucket" "this" {
  for_each = var.names
}

module "part" {
  source   = "./part"
  for_each = aws_s3_bucket.this
}

resource "terraform_data" "user" {
  depends_on = [module.part, aws_s3_bucket.this]
}
`
	if got := issueLines(t, NewDependsOnRedundantRule(), src); len(got) != 1 {
		t.Errorf("issues on lines %v, want one", got)
	}
}

// depends_on on the call also delays the module's data sources, which count and for_each do not.
func TestCallKeepsItsOwnDependsOn(t *testing.T) {
	src := `
resource "aws_s3_bucket" "this" {
  for_each = var.names
}

module "part" {
  source     = "./part"
  for_each   = aws_s3_bucket.this
  depends_on = [aws_s3_bucket.this]
}
`
	if got := issueLines(t, NewDependsOnRedundantRule(), src); len(got) != 0 {
		t.Errorf("issues on lines %v, want none", got)
	}
}

func TestEmptyCallsAreOff(t *testing.T) {
	for gate, want := range map[string]int{
		"count = var.create ? 1 : length([])":                   0,
		"for_each = var.create ? var.x : merge({}, {})":         0,
		"for_each = var.create ? var.x : toset(concat([], []))": 0,
		"for_each = var.create ? var.x : merge({}, var.x)":      1,
		"count = var.create ? 1 : length([1])":                  1,
	} {
		src := "resource \"aws_sqs_queue\" \"this\" {\n  " + gate + "\n}\n"
		if got := issueLines(t, NewSharedModuleCreateGateRule(), src); len(got) != want {
			t.Errorf("%s: %d issues, want %d", gate, len(got), want)
		}
	}
}

// moved, removed, and import blocks name objects but configure nothing.
func TestRefactoringBlocksAreSkipped(t *testing.T) {
	src := `
moved {
  from = aws_iam_role.iam_role
  to   = aws_iam_role.role[0]
}

removed {
  from = aws_s3_bucket.s3_bucket

  lifecycle {
    destroy = false
  }
}

import {
  to = aws_sqs_queue.this
  id = "https://sqs.us-east-1.amazonaws.com/123456789012/orders"
}
`
	withReadme(t, readme)
	// Rules that ask for something the module lacks report on any module.
	missing := map[string]bool{"shared_module_create_variable": true, "root_module_backend": true}
	for _, rule := range All() {
		if got := issueLines(t, rule, src); len(got) != 0 && !missing[rule.Name()] {
			t.Errorf("%s: issues on lines %v", rule.Name(), got)
		}
	}
}
