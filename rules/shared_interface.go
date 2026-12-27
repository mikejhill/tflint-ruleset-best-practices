package rules

import (
	"fmt"
	"strings"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// Rules about what a shared module exposes to its callers and takes from them implicitly.

// SharedModuleNullableVariableRule reports variables whose default a caller can replace with
// null by accident.
type SharedModuleNullableVariableRule struct{ base }

// NewSharedModuleNullableVariableRule returns the rule.
func NewSharedModuleNullableVariableRule() *SharedModuleNullableVariableRule {
	return &SharedModuleNullableVariableRule{base{name: "shared_module_nullable_variable", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleNullableVariableRule) Check(runner tflint.Runner) error {
	return r.checkMissing(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			// shared_module_create_variable already covers "create".
			if b.Type != "variable" || len(b.Labels) != 1 || b.Labels[0] == "create" || b.Attr("nullable") != nil {
				continue
			}
			d := b.Attr("default")
			if d == nil {
				continue
			}
			if v, ok := m.constant(d.Expr); ok && v.null() {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("variable %q has a default, but a caller that passes null gets null "+
				"instead of it; set nullable = false, or nullable = true if null has a meaning", b.Labels[0]), b.Def); err != nil {
				return err
			}
		}
		return nil
	})
}

// SharedModuleOutputObjectRule reports outputs that expose a whole resource or data source.
type SharedModuleOutputObjectRule struct{ base }

// NewSharedModuleOutputObjectRule returns the rule.
func NewSharedModuleOutputObjectRule() *SharedModuleOutputObjectRule {
	return &SharedModuleOutputObjectRule{base{name: "shared_module_output_object", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleOutputObjectRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			a := b.Attr("value")
			if b.Type != "output" || len(b.Labels) != 1 || a == nil {
				continue
			}
			if t := b.Attr("type"); t != nil && !readsAny(t.Expr, "any") {
				continue // a declared type keeps only the attributes it names
			}
			addr := m.wholeObject(a.Expr)
			if addr == "" {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("output %q exposes all of %s, so every provider attribute becomes part "+
				"of the module's interface; output the attributes callers need", b.Labels[0], addr), a.Expr.Range()); err != nil {
				return err
			}
		}
		return nil
	})
}

// wholeObject returns the address of the provider object that expr passes on whole, or "". A
// module call is not one: its attributes are the outputs someone chose.
func (m *Module) wholeObject(expr hclsyntax.Expression) string {
	switch e := unparen(expr).(type) {
	case *hclsyntax.ScopeTraversalExpr:
		if addr, _, rest, ok := objectRef(e.Traversal); ok && len(rest) == 0 && m.block(addr) != nil && m.block(addr).Type != "module" {
			return addr
		}
	case *hclsyntax.SplatExpr:
		if _, ok := e.Each.(*hclsyntax.AnonSymbolExpr); ok {
			return m.wholeObject(e.Source)
		}
	case *hclsyntax.ForExpr:
		// { for k, v in aws_x.this : k => v }
		if e.CollExpr != nil && hcl.ExprAsKeyword(e.ValExpr) == e.ValVar {
			return m.wholeObject(e.CollExpr)
		}
	case *hclsyntax.ConditionalExpr:
		for _, x := range m.live(e) {
			if a := m.wholeObject(x); a != "" {
				return a
			}
		}
	case *hclsyntax.FunctionCallExpr:
		switch e.Name {
		case "try", "one", "coalesce":
			for _, arg := range e.Args {
				if a := m.wholeObject(arg); a != "" {
					return a
				}
			}
		}
	}
	return ""
}

// SharedModuleParentSourceRule reports module calls that reach outside the module's folder.
type SharedModuleParentSourceRule struct{ base }

// NewSharedModuleParentSourceRule returns the rule.
func NewSharedModuleParentSourceRule() *SharedModuleParentSourceRule {
	return &SharedModuleParentSourceRule{base{name: "shared_module_parent_source", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleParentSourceRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			a := b.Attr("source")
			if b.Type != "module" || len(b.Labels) != 1 || a == nil {
				continue
			}
			src, ok := stringValue(a.Expr)
			if !ok || !strings.HasPrefix(strings.ReplaceAll(src, "\\", "/"), "../") {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("module.%s reaches outside this module (%q), which ties it to its "+
				"neighbours and breaks when it is published alone; let the root configuration call both, or move the part "+
				"under ./modules", b.Labels[0], src), a.SrcRange); err != nil {
				return err
			}
		}
		return nil
	})
}

// SharedModuleEnvironmentSwitchRule reports behaviour that depends on an environment name.
type SharedModuleEnvironmentSwitchRule struct{ base }

// NewSharedModuleEnvironmentSwitchRule returns the rule.
func NewSharedModuleEnvironmentSwitchRule() *SharedModuleEnvironmentSwitchRule {
	return &SharedModuleEnvironmentSwitchRule{base{name: "shared_module_environment_switch", severity: tflint.ERROR, scope: scopeShared}}
}

// environmentVars are variable names that hold an environment's name.
var environmentVars = map[string]bool{"env": true, "environment": true, "environment_name": true, "env_name": true, "stage": true}

func isEnvironmentVar(expr hclsyntax.Expression) bool {
	t, ok := unparen(expr).(*hclsyntax.ScopeTraversalExpr)
	if !ok || t.Traversal.RootName() != "var" || len(t.Traversal) != 2 {
		return false
	}
	s, ok := t.Traversal[1].(hcl.TraverseAttr)
	return ok && environmentVars[s.Name]
}

// Check runs the rule.
func (r *SharedModuleEnvironmentSwitchRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			if !gatedKinds[b.Type] && b.Type != "locals" && b.Type != "output" {
				continue // a variable's validation may list the allowed names
			}
			for _, a := range attrsIn(b.Body, nil) {
				for _, rng := range environmentTests(a.Expr) {
					if err := runner.EmitIssue(r, "behaviour depends on the environment's name, so callers cannot choose it and "+
						"a new environment needs a module release; take the setting itself as a variable", rng); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

// environmentNames are the usual names of environments, and stages whose variable may mean
// something else, such as a build stage.
var environmentNames = map[string]bool{"prod": true, "production": true, "prd": true, "live": true, "staging": true,
	"stage": true, "stg": true, "preprod": true, "dev": true, "development": true, "test": true, "qa": true, "uat": true,
	"sandbox": true}

// namesEnvironment reports whether name is a constant environment name and v an environment
// variable. An empty name only tests whether the variable is set.
func namesEnvironment(name, v hclsyntax.Expression) bool {
	s, ok := stringValue(name)
	if !ok || s == "" || !isEnvironmentVar(v) {
		return false
	}
	t := unparen(v).(*hclsyntax.ScopeTraversalExpr)
	return attrNames(t.Traversal[1:])[0] != "stage" || environmentNames[strings.ToLower(s)]
}

// environmentTests returns the places where expr compares an environment variable with a
// constant, or looks it up in a constant list.
func environmentTests(expr hclsyntax.Expression) []hcl.Range {
	var out []hcl.Range
	_ = hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		switch e := n.(type) {
		case *hclsyntax.BinaryOpExpr:
			if e.Op != hclsyntax.OpEqual && e.Op != hclsyntax.OpNotEqual {
				return nil
			}
			if namesEnvironment(e.LHS, e.RHS) || namesEnvironment(e.RHS, e.LHS) {
				out = append(out, e.SrcRange)
			}
		case *hclsyntax.FunctionCallExpr:
			if e.Name != "contains" || len(e.Args) != 2 {
				return nil
			}
			list, ok := unparen(e.Args[0]).(*hclsyntax.TupleConsExpr)
			if !ok {
				return nil
			}
			for _, x := range list.Exprs {
				if namesEnvironment(x, e.Args[1]) {
					out = append(out, e.Range())
					break
				}
			}
		}
		return nil
	})
	return out
}

// SharedModuleWorkspaceRule reports terraform.workspace in shared modules.
type SharedModuleWorkspaceRule struct{ base }

// NewSharedModuleWorkspaceRule returns the rule.
func NewSharedModuleWorkspaceRule() *SharedModuleWorkspaceRule {
	return &SharedModuleWorkspaceRule{base{name: "shared_module_workspace", severity: tflint.ERROR, scope: scopeShared}}
}

// Check runs the rule.
func (r *SharedModuleWorkspaceRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			for _, a := range attrsIn(b.Body, nil) {
				for _, t := range a.Expr.Variables() {
					names := attrNames(t[1:])
					if (t.RootName() != "terraform" && t.RootName() != "tofu") || len(names) != 1 || names[0] != "workspace" {
						continue
					}
					if err := runner.EmitIssue(r, "terraform.workspace is an input the caller never sees; take the value as a "+
						"variable and let the root configuration pass it", t.SourceRange()); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}
