package rules

import (
	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// checkModule loads the module and calls fn when the rule applies to it.
func (b *base) checkModule(runner tflint.Runner, fn func(m *Module) error) error {
	if ok, err := b.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	return fn(m)
}

// checkMissing is checkModule for a rule that reports something missing. It stays silent
// when the folder holds configuration the plugin does not see, which may declare it.
func (b *base) checkMissing(runner tflint.Runner, fn func(m *Module) error) error {
	return b.checkModule(runner, func(m *Module) error {
		if m.JSON["*"] || unseenConfig(runner) {
			return nil
		}
		return fn(m)
	})
}

// isUnset reports whether an argument is absent or a constant null, false, or "".
func (m *Module) isUnset(a *hclsyntax.Attribute) bool {
	if a == nil {
		return true
	}
	v, ok := m.constant(a.Expr)
	if !ok {
		return false
	}
	on, isBool := v.bool()
	s, isString := v.string()
	return v.null() || (isBool && !on) || (isString && s == "")
}

// attrsIn returns the arguments of a body and its nested blocks in source order, skipping
// nested blocks whose type is in skip.
func attrsIn(body *hclsyntax.Body, skip map[string]bool) []*hclsyntax.Attribute {
	out := sortedAttrs(body)
	for _, nb := range body.Blocks {
		if !skip[nb.Type] {
			out = append(out, attrsIn(nb.Body, skip)...)
		}
	}
	return out
}

// localTarget returns the address and expression of the local that expr is a plain
// reference to, or ok = false.
func (m *Module) localTarget(expr hclsyntax.Expression) (string, hclsyntax.Expression, bool) {
	t, ok := unparen(expr).(*hclsyntax.ScopeTraversalExpr)
	if !ok || len(t.Traversal) != 2 || t.Traversal.RootName() != "local" {
		return "", nil, false
	}
	key := referenceAddr(t.Traversal)
	e, ok := m.locals[key]
	return key, e, ok
}

// block returns the declaration of a resource, data source, ephemeral resource, or module
// call by address, or nil.
func (m *Module) block(addr string) *Block {
	for _, b := range m.Blocks {
		if gatedKinds[b.Type] && b.Address() == addr {
			return b
		}
	}
	return nil
}

// instance says which part of a resource or module call a reference selects.
type instance int

const (
	wholeObject   instance = iota // x.y
	firstInstance                 // x.y[0]
	otherInstance                 // x.y["key"], x.y[1]
)

// objectRef splits a reference to an object of this module into the address of the object,
// the instance it selects, and the steps after that. ok is false for any other reference.
func objectRef(tr hcl.Traversal) (addr string, inst instance, rest hcl.Traversal, ok bool) {
	pos := 2
	switch tr.RootName() {
	case "data", "ephemeral":
		pos = 3
	case "local", "var", "count", "each", "self", "path", "terraform", "resource":
		return "", wholeObject, nil, false
	}
	if len(tr) < pos {
		return "", wholeObject, nil, false
	}
	names := attrNames(tr[1:pos])
	if len(names) != pos-1 {
		return "", wholeObject, nil, false
	}
	addr = tr.RootName()
	for _, n := range names {
		addr += "." + n
	}
	rest = tr[pos:]
	if len(rest) > 0 {
		if idx, isIndex := rest[0].(hcl.TraverseIndex); isIndex {
			if isZero(idx.Key) {
				return addr, firstInstance, rest[1:], true
			}
			return addr, otherInstance, rest[1:], true
		}
	}
	return addr, wholeObject, rest, true
}
