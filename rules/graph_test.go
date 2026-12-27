package rules

import (
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

func parseTraversal(t *testing.T, src string) hcl.Traversal {
	t.Helper()
	tr, diags := hclsyntax.ParseTraversalAbs([]byte(src), "", hcl.InitialPos)
	if diags.HasErrors() {
		t.Fatalf("parse %q: %s", src, diags)
	}
	return tr
}

func TestReferenceAddr(t *testing.T) {
	cases := map[string]string{
		"aws_s3_bucket.b.arn":         "aws_s3_bucket.b",
		"aws_instance.i[0].id":        "aws_instance.i",
		`aws_instance.i["a"].id`:      "aws_instance.i",
		"data.aws_ami.x.id":           "data.aws_ami.x",
		"ephemeral.random_password.p": "ephemeral.random_password.p",
		"local.tags":                  "local.tags",
		"module.net.subnet_id":        "module.net.output.subnet_id",
		"module.net":                  "module.net.output.*",
		`module.net["a"].subnet_id`:   "module.net.output.*",
		"var.region":                  "",
		"count.index":                 "",
		"each.value":                  "",
		"self.id":                     "",
		"path.module":                 "",
		"terraform.workspace":         "",
		"data.aws_ami":                "",
	}
	for src, want := range cases {
		if got := referenceAddr(parseTraversal(t, src)); got != want {
			t.Errorf("referenceAddr(%s) = %q, want %q", src, got, want)
		}
	}
}

func TestDependsOnAddr(t *testing.T) {
	cases := map[string]string{
		"aws_s3_bucket.b":             "aws_s3_bucket.b",
		"data.aws_ami.x":              "data.aws_ami.x",
		"module.net":                  "module.net",
		"module.net.subnet_id":        "module.net.output.subnet_id",
		"ephemeral.random_password.p": "ephemeral.random_password.p",
		"var.x":                       "",
		"local.x":                     "",
	}
	for src, want := range cases {
		if got := dependsOnAddr(parseTraversal(t, src)); got != want {
			t.Errorf("dependsOnAddr(%s) = %q, want %q", src, got, want)
		}
	}
}
