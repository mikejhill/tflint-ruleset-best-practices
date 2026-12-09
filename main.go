// Command tflint-ruleset-best-practices is a TFLint plugin that enforces Terraform
// design best practices for shared modules, root configurations, and everything between.
package main

import (
	"github.com/terraform-linters/tflint-plugin-sdk/plugin"

	"github.com/mikejhill/tflint-ruleset-best-practices/rules"
)

// version is set at build time with -ldflags "-X main.version=<version>".
var version = "0.0.0"

func main() {
	plugin.Serve(&plugin.ServeOpts{RuleSet: rules.NewRuleSet(version)})
}
