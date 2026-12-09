package rules

import (
	"sort"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/hashicorp/hcl/v2"
	"github.com/terraform-linters/tflint-plugin-sdk/helper"
)

func TestDependsOnRedundant(t *testing.T) {
	rule := NewDependsOnRedundantRule()

	cases := []struct {
		name    string
		content string
		config  string
		want    []string
		// fixed is the expected main.tf after autofix. Empty means no change expected.
		fixed string
	}{
		{
			name: "direct reference makes depends_on redundant",
			content: `
resource "aws_iam_role" "r" {}

resource "aws_lambda_function" "f" {
  role       = aws_iam_role.r.arn
  depends_on = [aws_iam_role.r]
}
`,
			want: []string{
				`Redundant depends_on entry: aws_lambda_function.f already references aws_iam_role.r (main.tf:5), which implies this dependency`,
			},
			fixed: `
resource "aws_iam_role" "r" {}

resource "aws_lambda_function" "f" {
  role = aws_iam_role.r.arn
}
`,
		},
		{
			name: "hidden dependency without reference is not flagged",
			content: `
resource "aws_iam_role_policy" "p" {}

resource "aws_lambda_function" "f" {
  depends_on = [aws_iam_role_policy.p]
}
`,
		},
		{
			name: "transitive through another resource",
			content: `
resource "aws_vpc" "v" {}

resource "aws_subnet" "s" {
  vpc_id = aws_vpc.v.id
}

resource "aws_instance" "i" {
  subnet_id  = aws_subnet.s.id
  depends_on = [aws_vpc.v]
}
`,
			want: []string{
				`Redundant depends_on entry: dependency on aws_vpc.v is already implied via aws_instance.i -> aws_subnet.s -> aws_vpc.v`,
			},
			fixed: `
resource "aws_vpc" "v" {}

resource "aws_subnet" "s" {
  vpc_id = aws_vpc.v.id
}

resource "aws_instance" "i" {
  subnet_id = aws_subnet.s.id
}
`,
		},
		{
			name: "transitive through a local value",
			content: `
resource "aws_vpc" "v" {}

locals {
  vpc_id = aws_vpc.v.id
}

resource "aws_subnet" "s" {
  vpc_id     = local.vpc_id
  depends_on = [aws_vpc.v]
}
`,
			want: []string{
				`Redundant depends_on entry: dependency on aws_vpc.v is already implied via aws_subnet.s -> local.vpc_id -> aws_vpc.v`,
			},
			fixed: `
resource "aws_vpc" "v" {}

locals {
  vpc_id = aws_vpc.v.id
}

resource "aws_subnet" "s" {
  vpc_id = local.vpc_id
}
`,
		},
		{
			name: "transitive through another explicit depends_on",
			content: `
resource "null_resource" "a" {}

resource "null_resource" "b" {
  depends_on = [null_resource.a]
}

resource "null_resource" "c" {
  depends_on = [null_resource.b, null_resource.a]
}
`,
			want: []string{
				`Redundant depends_on entry: dependency on null_resource.a is already implied via null_resource.c -> null_resource.b -> null_resource.a`,
			},
			fixed: `
resource "null_resource" "a" {}

resource "null_resource" "b" {
  depends_on = [null_resource.a]
}

resource "null_resource" "c" {
  depends_on = [null_resource.b]
}
`,
		},
		{
			name: "transitive detection can be disabled",
			config: `
rule "depends_on_redundant" {
  enabled    = true
  transitive = false
}
`,
			content: `
resource "aws_vpc" "v" {}

resource "aws_subnet" "s" {
  vpc_id = aws_vpc.v.id
}

resource "aws_instance" "i" {
  subnet_id  = aws_subnet.s.id
  depends_on = [aws_vpc.v]
}
`,
		},
		{
			name: "module output reference does not imply whole-module dependency",
			content: `
module "net" {
  source = "./net"
}

resource "aws_instance" "i" {
  subnet_id  = module.net.subnet_id
  depends_on = [module.net]
}
`,
		},
		{
			name: "module dependency implied by another depends_on on the module",
			content: `
module "net" {
  source = "./net"
}

resource "null_resource" "gate" {
  depends_on = [module.net]
}

resource "aws_instance" "i" {
  ami        = null_resource.gate.id
  depends_on = [module.net]
}
`,
			want: []string{
				`Redundant depends_on entry: dependency on module.net is already implied via aws_instance.i -> null_resource.gate -> module.net`,
			},
			fixed: `
module "net" {
  source = "./net"
}

resource "null_resource" "gate" {
  depends_on = [module.net]
}

resource "aws_instance" "i" {
  ami = null_resource.gate.id
}
`,
		},
		{
			name: "duplicate entry",
			content: `
resource "null_resource" "a" {}

resource "null_resource" "b" {
  depends_on = [null_resource.a, null_resource.a]
}
`,
			want: []string{
				`Redundant depends_on entry: "null_resource.a" is listed more than once in depends_on`,
			},
			fixed: `
resource "null_resource" "a" {}

resource "null_resource" "b" {
  depends_on = [null_resource.a]
}
`,
		},
		{
			name: "references in nested and dynamic blocks count",
			content: `
resource "aws_security_group" "sg" {}

resource "aws_instance" "i" {
  dynamic "network_interface" {
    for_each = [1]
    content {
      security_groups = [aws_security_group.sg.id]
    }
  }
  depends_on = [aws_security_group.sg]
}
`,
			want: []string{
				`Redundant depends_on entry: aws_instance.i already references aws_security_group.sg (main.tf:8), which implies this dependency`,
			},
			fixed: `
resource "aws_security_group" "sg" {}

resource "aws_instance" "i" {
  dynamic "network_interface" {
    for_each = [1]
    content {
      security_groups = [aws_security_group.sg.id]
    }
  }
}
`,
		},
		{
			name: "references in lifecycle and provisioner blocks are ignored (conservative)",
			content: `
resource "null_resource" "a" {}

resource "null_resource" "b" {
  lifecycle {
    replace_triggered_by = [null_resource.a]
  }
  provisioner "local-exec" {
    command = "echo ${null_resource.a.id}"
  }
  depends_on = [null_resource.a]
}
`,
		},
		{
			name: "data source and indexed references",
			content: `
data "aws_ami" "x" {}

resource "aws_instance" "i" {
  count      = 2
  ami        = data.aws_ami.x.id
  depends_on = [data.aws_ami.x]
}

resource "aws_eip" "e" {
  instance   = aws_instance.i[0].id
  depends_on = [aws_instance.i]
}
`,
			want: []string{
				`Redundant depends_on entry: aws_eip.e already references aws_instance.i (main.tf:11), which implies this dependency`,
				`Redundant depends_on entry: aws_instance.i already references data.aws_ami.x (main.tf:6), which implies this dependency`,
			},
			fixed: `
data "aws_ami" "x" {}

resource "aws_instance" "i" {
  count = 2
  ami   = data.aws_ami.x.id
}

resource "aws_eip" "e" {
  instance = aws_instance.i[0].id
}
`,
		},
		{
			name: "for-expression iteration symbols are not references",
			content: `
resource "null_resource" "a" {}

resource "null_resource" "b" {
  triggers   = { for null_resource in ["x"] : null_resource => null_resource }
  depends_on = [null_resource.a]
}
`,
		},
		{
			name: "multi-line list keeps unrelated entries",
			content: `
resource "null_resource" "a" {}
resource "null_resource" "b" {}
resource "null_resource" "c" {}

resource "null_resource" "d" {
  triggers = { a = null_resource.a.id, c = null_resource.c.id }
  depends_on = [
    null_resource.a,
    null_resource.b,
    null_resource.c,
  ]
}
`,
			want: []string{
				`Redundant depends_on entry: null_resource.d already references null_resource.a (main.tf:7), which implies this dependency`,
				`Redundant depends_on entry: null_resource.d already references null_resource.c (main.tf:7), which implies this dependency`,
			},
			fixed: `
resource "null_resource" "a" {}
resource "null_resource" "b" {}
resource "null_resource" "c" {}

resource "null_resource" "d" {
  triggers = { a = null_resource.a.id, c = null_resource.c.id }
  depends_on = [
    null_resource.b,
  ]
}
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"main.tf": tc.content}
			if tc.config != "" {
				files[".tflint.hcl"] = tc.config
			}
			runner := helper.TestRunner(t, files)
			if err := rule.Check(runner); err != nil {
				t.Fatalf("unexpected error: %s", err)
			}

			assertMessages(t, tc.want, runner.Issues)

			wantChanges := map[string]string{}
			if tc.fixed != "" {
				wantChanges["main.tf"] = tc.fixed
			}
			helper.AssertChanges(t, wantChanges, runner.Changes())
		})
	}
}

func TestDependsOnRedundantIssueRange(t *testing.T) {
	rule := NewDependsOnRedundantRule()
	runner := helper.TestRunner(t, map[string]string{"main.tf": `resource "a" "x" {}
resource "b" "y" {
  v          = a.x.id
  depends_on = [a.x]
}
`})
	if err := rule.Check(runner); err != nil {
		t.Fatal(err)
	}
	helper.AssertIssues(t, helper.Issues{{
		Rule:    rule,
		Message: `Redundant depends_on entry: b.y already references a.x (main.tf:3), which implies this dependency`,
		Range: hcl.Range{
			Filename: "main.tf",
			Start:    hcl.Pos{Line: 4, Column: 17},
			End:      hcl.Pos{Line: 4, Column: 20},
		},
	}}, runner.Issues)
}

func TestDependsOnRedundantAcrossFiles(t *testing.T) {
	rule := NewDependsOnRedundantRule()
	runner := helper.TestRunner(t, map[string]string{
		"network.tf": `
resource "aws_vpc" "v" {}
resource "aws_subnet" "s" {
  vpc_id = aws_vpc.v.id
}
`,
		"compute.tf": `
resource "aws_instance" "i" {
  subnet_id  = aws_subnet.s.id
  depends_on = [aws_vpc.v]
}
`,
	})
	if err := rule.Check(runner); err != nil {
		t.Fatal(err)
	}
	helper.AssertIssuesWithoutRange(t, helper.Issues{{
		Rule:    rule,
		Message: `Redundant depends_on entry: dependency on aws_vpc.v is already implied via aws_instance.i -> aws_subnet.s -> aws_vpc.v`,
	}}, runner.Issues)
}

// assertMessages compares issue messages order-independently.
func assertMessages(t *testing.T, want []string, issues helper.Issues) {
	t.Helper()
	got := make([]string, 0, len(issues))
	for _, i := range issues {
		got = append(got, i.Message)
	}
	want = append([]string{}, want...)
	sort.Strings(want)
	sort.Strings(got)
	if want == nil {
		want = []string{}
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("issue messages mismatch (-want +got):\n%s", diff)
	}
}
