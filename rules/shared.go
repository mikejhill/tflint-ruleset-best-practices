package rules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// Rules for shared modules: the folders matched by the plugin's shared_modules patterns.

// SharedModuleCreateVariableRule requires the master create switch.
type SharedModuleCreateVariableRule struct{ base }

// NewSharedModuleCreateVariableRule returns the rule.
func NewSharedModuleCreateVariableRule() *SharedModuleCreateVariableRule {
	return &SharedModuleCreateVariableRule{base{name: "shared_module_create_variable", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleCreateVariableRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil || len(m.Blocks) == 0 {
		return err
	}
	for _, b := range m.Blocks {
		if b.Type != "variable" || len(b.Labels) != 1 || b.Labels[0] != "create" {
			continue
		}
		if exprSource(b, "type") == "bool" && exprSource(b, "default") == "true" && exprSource(b, "nullable") == "false" {
			return nil
		}
		return runner.EmitIssue(r, `variable "create" needs type = bool, default = true, and nullable = false`, b.Def)
	}
	if m.JSONVariables["create"] || m.JSONVariables["*"] || m.JSON["*"] || hasTofuFiles(runner) {
		return nil // it may be declared in a JSON or OpenTofu file
	}
	return runner.EmitIssue(r, `add variable "create" (type = bool, default = true, nullable = false) to switch the whole module off`,
		m.Blocks[0].Def)
}

// gateExprs returns the expressions that decide whether a gated block exists.
func gateExprs(b *Block) []hcl.Expression {
	var out []hcl.Expression
	for _, n := range []string{"count", "for_each"} {
		if a := b.Attr(n); a != nil {
			out = append(out, a.Expr)
		}
	}
	if b.Type == "module" {
		if a := b.Attr("create"); a != nil {
			out = append(out, a.Expr)
		}
	}
	// OpenTofu's lifecycle { enabled = ... } switches a single resource or module off.
	for _, nb := range b.Body.Blocks {
		if nb.Type == "lifecycle" {
			if a, ok := nb.Body.Attributes["enabled"]; ok {
				out = append(out, a.Expr)
			}
		}
	}
	return out
}

// SharedModuleCreateGateRule requires every resource, data source, ephemeral resource, and
// module call of a shared module to create nothing when var.create is false.
type SharedModuleCreateGateRule struct{ base }

// NewSharedModuleCreateGateRule returns the rule.
func NewSharedModuleCreateGateRule() *SharedModuleCreateGateRule {
	return &SharedModuleCreateGateRule{base{name: "shared_module_create_gate", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleCreateGateRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.Blocks {
		if !gatedKinds[b.Type] {
			continue
		}
		gated := false
		for _, e := range gateExprs(b) {
			if m.OffWhen(e, "create") {
				gated = true
				break
			}
		}
		if gated {
			continue
		}
		msg := fmt.Sprintf("%s %q must create nothing when var.create is false "+
			"(count = local.create && ... ? 1 : 0, or for_each = local.create ? x : {})", b.Type, strings.Join(b.Labels, "."))
		if err := runner.EmitIssue(r, msg, b.Def); err != nil {
			return err
		}
	}
	return nil
}

// SharedModuleCreateFlagRule requires every create_* variable to be a bool that turns
// something off.
type SharedModuleCreateFlagRule struct{ base }

// NewSharedModuleCreateFlagRule returns the rule.
func NewSharedModuleCreateFlagRule() *SharedModuleCreateFlagRule {
	return &SharedModuleCreateFlagRule{base{name: "shared_module_create_flag", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleCreateFlagRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	var gates []hcl.Expression
	for _, b := range m.Blocks {
		if gatedKinds[b.Type] {
			gates = append(gates, gateExprs(b)...)
		}
	}
	for _, b := range m.Blocks {
		if b.Type != "variable" || len(b.Labels) != 1 || !strings.HasPrefix(b.Labels[0], "create_") {
			continue
		}
		name := b.Labels[0]
		if exprSource(b, "type") != "bool" {
			if err := runner.EmitIssue(r, name+" must be type = bool; use another prefix for other settings", b.Def); err != nil {
				return err
			}
			continue
		}
		used := false
		for _, g := range gates {
			// The gate must read the flag and depend on it: a gate that is always empty
			// (count = 0, or flag ? 0 : 0) is off for any flag.
			if m.Closure(g)["variable."+name] && m.OffWhen(g, name) && !m.OffWhen(g, "") {
				used = true
				break
			}
		}
		if !used {
			if err := runner.EmitIssue(r, name+" turns off no count, for_each, or child create input; "+
				"gate the resources it names or rename it", b.Def); err != nil {
				return err
			}
		}
	}
	return nil
}

// SharedModuleSecondaryToggleRule reports a second resource of one type that only var.create
// gates: each secondary resource needs its own create_* switch.
type SharedModuleSecondaryToggleRule struct{ base }

// NewSharedModuleSecondaryToggleRule returns the rule.
func NewSharedModuleSecondaryToggleRule() *SharedModuleSecondaryToggleRule {
	return &SharedModuleSecondaryToggleRule{base{name: "shared_module_secondary_toggle", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleSecondaryToggleRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	seen := map[string]*Block{}
	for _, b := range m.Blocks {
		if b.Type != "resource" || len(b.Labels) != 2 {
			continue
		}
		// The variables a gate decides on are those in its conditions; values that only
		// fill a for_each map or a size are not switches.
		vars := map[string]bool{}
		offByCreate := false
		for _, g := range gateExprs(b) {
			offByCreate = offByCreate || m.OffWhen(g, "create")
			for ref := range m.conditionRefs(g.(hclsyntax.Expression), isBoolGate(b, g)) {
				if name, ok := strings.CutPrefix(ref, "variable."); ok {
					vars[name] = true
				}
			}
		}
		if !offByCreate || len(vars) != 1 || !vars["create"] {
			continue
		}
		first, ok := seen[b.Labels[0]]
		if !ok {
			seen[b.Labels[0]] = b
			continue
		}
		msg := fmt.Sprintf("%s.%s and %s.%s are both gated only by var.create; give the secondary one its own create_* variable",
			b.Labels[0], b.Labels[1], first.Labels[0], first.Labels[1])
		if err := runner.EmitIssue(r, msg, b.Def); err != nil {
			return err
		}
	}
	return nil
}

// isBoolGate reports whether a gate expression is itself a condition (a child module's create
// input or lifecycle.enabled) rather than a count or for_each value.
func isBoolGate(b *Block, g hcl.Expression) bool {
	for _, n := range []string{"count", "for_each"} {
		if a := b.Attr(n); a != nil && a.Expr == g {
			return false
		}
	}
	return true
}

// SharedModuleProviderRule forbids provider configuration in shared modules.
type SharedModuleProviderRule struct{ base }

// NewSharedModuleProviderRule returns the rule.
func NewSharedModuleProviderRule() *SharedModuleProviderRule {
	return &SharedModuleProviderRule{base{name: "shared_module_provider", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleProviderRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.Blocks {
		if b.Type == "provider" {
			if err := runner.EmitIssue(r, "remove the provider block; declare configuration_aliases in required_providers "+
				"and let callers pass providers", b.Def); err != nil {
				return err
			}
		}
	}
	return nil
}

// SharedModuleBackendRule forbids backend and cloud blocks in shared modules.
type SharedModuleBackendRule struct{ base }

// NewSharedModuleBackendRule returns the rule.
func NewSharedModuleBackendRule() *SharedModuleBackendRule {
	return &SharedModuleBackendRule{base{name: "shared_module_backend", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleBackendRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.Blocks {
		if b.Type != "terraform" {
			continue
		}
		for _, nb := range b.Body.Blocks {
			if nb.Type == "backend" || nb.Type == "cloud" {
				if err := runner.EmitIssue(r, "remove the "+nb.Type+" block; state belongs to root configurations",
					nb.DefRange()); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// SharedModuleVersionFloorRule requires shared modules to state only minimum versions for
// Terraform and their providers, so callers can pick any newer version.
type SharedModuleVersionFloorRule struct{ base }

// NewSharedModuleVersionFloorRule returns the rule.
func NewSharedModuleVersionFloorRule() *SharedModuleVersionFloorRule {
	return &SharedModuleVersionFloorRule{base{name: "shared_module_version_floor", severity: tflint.ERROR, scope: scopeShared}}
}

// floorOnly reports whether every part of a version constraint is a ">=" lower bound.
func floorOnly(constraint string) bool {
	parts := strings.Split(constraint, ",")
	for _, p := range parts {
		if !strings.HasPrefix(strings.TrimSpace(p), ">=") {
			return false
		}
	}
	return len(parts) > 0
}

// Check runs the rule.
func (r *SharedModuleVersionFloorRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		return versionConstraints(m, func(what, constraint string, rng hcl.Range) error {
			if floorOnly(constraint) {
				return nil
			}
			return runner.EmitIssue(r, fmt.Sprintf("%s constraint %q must be a minimum only (\">= X.Y\"); upper bounds and "+
				"pins in a shared module block callers from upgrading, so pin in root configurations and the lock file",
				what, constraint), rng)
		})
	})
}

// versionConstraints calls fn with required_version and each provider's version constraint.
func versionConstraints(m *Module, fn func(what, constraint string, rng hcl.Range) error) error {
	check := func(what string, expr hclsyntax.Expression) error {
		if v, ok := stringValue(expr); ok {
			return fn(what, v, expr.Range())
		}
		return nil
	}
	for _, b := range m.Blocks {
		if b.Type != "terraform" {
			continue
		}
		if a := b.Attr("required_version"); a != nil {
			if err := check("required_version", a.Expr); err != nil {
				return err
			}
		}
		for _, nb := range b.Body.Blocks {
			if nb.Type != "required_providers" {
				continue
			}
			for _, a := range sortedAttrs(nb.Body) {
				obj, ok := a.Expr.(*hclsyntax.ObjectConsExpr)
				if !ok {
					// Legacy form: aws = "~> 5.0".
					if err := check(a.Name+" version", a.Expr); err != nil {
						return err
					}
					continue
				}
				for _, item := range obj.Items {
					if key, ok := stringValue(item.KeyExpr); !ok || key != "version" {
						continue
					}
					if err := check(a.Name+" version", item.ValueExpr); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// SharedModuleReadmeRule requires a README with terraform-docs markers in shared modules.
type SharedModuleReadmeRule struct{ base }

// NewSharedModuleReadmeRule returns the rule.
func NewSharedModuleReadmeRule() *SharedModuleReadmeRule {
	return &SharedModuleReadmeRule{base{name: "shared_module_readme", severity: tflint.ERROR, scope: scopeShared}}
}

// readFile is replaced in tests.
var readFile = os.ReadFile

// Check runs the rule.
func (r *SharedModuleReadmeRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil || len(m.Blocks) == 0 {
		return err
	}
	dir, err := moduleFolder(runner)
	if err != nil {
		return err
	}
	text, _ := readFile(filepath.Join(dir, "README.md"))
	if strings.Contains(string(text), "<!-- BEGIN_TF_DOCS -->") && strings.Contains(string(text), "<!-- END_TF_DOCS -->") {
		return nil
	}
	return runner.EmitIssue(r, "add README.md with <!-- BEGIN_TF_DOCS --> and <!-- END_TF_DOCS --> markers "+
		"so terraform-docs keeps the inputs and outputs current", m.Blocks[0].Def)
}
