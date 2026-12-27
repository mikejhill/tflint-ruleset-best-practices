package rules

import (
	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// constantValue is a known value with checked accessors.
type constantValue struct{ v cty.Value }

func (c constantValue) null() bool { return c.v.IsNull() }

// bool returns a bool, or a string that Terraform converts to one.
func (c constantValue) bool() (value, ok bool) {
	if s, isString := c.string(); isString {
		return s == "true", s == "true" || s == "false"
	}
	if c.v.IsNull() || c.v.Type() != cty.Bool {
		return false, false
	}
	return c.v.True(), true
}

func (c constantValue) string() (string, bool) {
	if c.v.IsNull() || c.v.Type() != cty.String {
		return "", false
	}
	return c.v.AsString(), true
}

// constant returns the value of an expression that refers to nothing but constant locals,
// or ok = false. Function calls are never constant here.
func (m *Module) constant(expr hclsyntax.Expression) (v constantValue, ok bool) {
	if expr == nil {
		return v, false
	}
	locals := map[string]cty.Value{}
	for _, t := range expr.Variables() {
		if t.RootName() != "local" || len(t) < 2 {
			return v, false
		}
		attr, isAttr := t[1].(hcl.TraverseAttr)
		if !isAttr {
			return v, false
		}
		val, known := m.constantLocal("local." + attr.Name)
		if !known {
			return v, false
		}
		locals[attr.Name] = val.v
	}
	var ctx *hcl.EvalContext
	if len(locals) > 0 {
		ctx = &hcl.EvalContext{Variables: map[string]cty.Value{"local": cty.ObjectVal(locals)}}
	}
	val, diags := expr.Value(ctx)
	if diags.HasErrors() || !val.IsWhollyKnown() || val.IsMarked() {
		return v, false
	}
	return constantValue{val}, true
}

func (m *Module) constantLocal(key string) (constantValue, bool) {
	if done, ok := m.constants[key]; ok {
		if done == nil {
			return constantValue{}, false
		}
		return *done, true
	}
	m.constants[key] = nil // ends cycles
	if v, ok := m.constant(m.locals[key]); ok {
		m.constants[key] = &v
		return v, true
	}
	return constantValue{}, false
}

// live returns the branches of a conditional that can run: one when the condition is
// constant, otherwise both.
func (m *Module) live(e *hclsyntax.ConditionalExpr) []hclsyntax.Expression {
	if v, ok := m.constant(e.Condition); ok {
		if on, ok := v.bool(); ok {
			if on {
				return []hclsyntax.Expression{e.TrueResult}
			}
			return []hclsyntax.Expression{e.FalseResult}
		}
	}
	return []hclsyntax.Expression{e.TrueResult, e.FalseResult}
}

// neverRuns reports whether a for expression has no elements to run for.
func (m *Module) neverRuns(e *hclsyntax.ForExpr) bool {
	if m.emptyValue(e.CollExpr, nil) {
		return true
	}
	if v, ok := m.constant(e.CondExpr); ok {
		on, isBool := v.bool()
		return isBool && !on
	}
	return false
}

// noInstances reports whether a block's count or for_each is always empty.
func (m *Module) noInstances(b *Block) bool {
	for _, name := range []string{"count", "for_each"} {
		if a := b.Attr(name); a != nil && m.emptyValue(a.Expr, nil) {
			return true
		}
	}
	return false
}
