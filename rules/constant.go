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
		if a := b.Attr(name); a != nil && m.alwaysEmpty(a.Expr) {
			return true
		}
	}
	return false
}

// alwaysEmpty is emptyValue that also decides conditionals with a constant condition.
func (m *Module) alwaysEmpty(expr hclsyntax.Expression) bool {
	expr = m.resolve(expr)
	if c, ok := expr.(*hclsyntax.ConditionalExpr); ok {
		branches := m.live(c)
		return len(branches) == 1 && m.alwaysEmpty(branches[0])
	}
	return m.emptyValue(expr, nil)
}

// resolve follows plain references to locals to the expression behind them.
func (m *Module) resolve(expr hclsyntax.Expression) hclsyntax.Expression {
	seen := map[string]bool{}
	for {
		key, le, ok := m.localTarget(expr)
		if !ok || seen[key] {
			return unparen(expr)
		}
		seen[key] = true
		expr = le
	}
}

// literalPrefix returns the text a string is known to start with.
func (m *Module) literalPrefix(expr hclsyntax.Expression) string {
	expr = m.resolve(expr)
	if v, ok := m.constant(expr); ok {
		s, _ := v.string()
		return s
	}
	if t, ok := expr.(*hclsyntax.TemplateExpr); ok && len(t.Parts) > 0 {
		if v, ok := m.constant(t.Parts[0]); ok {
			s, _ := v.string()
			return s
		}
	}
	return ""
}

// alwaysSucceeds reports whether an expression cannot fail, so a later argument of try() is
// never used: a constant, a whole variable, or an attribute that a variable's type declares.
func (m *Module) alwaysSucceeds(expr hclsyntax.Expression) bool {
	if _, ok := m.constant(expr); ok {
		return true
	}
	t, ok := unparen(expr).(*hclsyntax.ScopeTraversalExpr)
	if !ok || t.Traversal.RootName() != "var" {
		return false
	}
	names := attrNames(t.Traversal[1:])
	if len(names) != len(t.Traversal)-1 || len(names) == 0 || len(names) > 2 {
		return false
	}
	if len(names) == 1 {
		return true
	}
	for _, b := range m.Blocks {
		if b.Type != "variable" || len(b.Labels) != 1 || b.Labels[0] != names[0] {
			continue
		}
		typ := b.Attr("type")
		if typ == nil || exprSource(b, "nullable") != "false" {
			return false
		}
		object, ok := typ.Expr.(*hclsyntax.FunctionCallExpr)
		if !ok || object.Name != "object" || len(object.Args) != 1 {
			return false
		}
		attrs, ok := object.Args[0].(*hclsyntax.ObjectConsExpr)
		if !ok {
			return false
		}
		for _, item := range attrs.Items {
			if name, known := keyName(item.KeyExpr); known && name == names[1] {
				return true
			}
		}
	}
	return false
}
