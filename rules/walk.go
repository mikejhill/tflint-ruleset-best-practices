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

// calls returns the calls in expr to any of the named functions, in source order.
func calls(expr hclsyntax.Expression, names map[string]bool) []*hclsyntax.FunctionCallExpr {
	var out []*hclsyntax.FunctionCallExpr
	_ = hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		if c, ok := n.(*hclsyntax.FunctionCallExpr); ok && names[c.Name] {
			out = append(out, c)
		}
		return nil
	})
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

// objectRef splits a reference to an object of this module into the address of the object,
// whether it selects the first instance ([0]), and the steps after the object or instance.
// ok is false for any other reference, including one with another instance key.
func objectRef(tr hcl.Traversal) (addr string, first bool, rest hcl.Traversal, ok bool) {
	pos := 2
	switch tr.RootName() {
	case "data", "ephemeral":
		pos = 3
	case "local", "var", "count", "each", "self", "path", "terraform", "resource":
		return "", false, nil, false
	}
	if len(tr) < pos {
		return "", false, nil, false
	}
	names := attrNames(tr[1:pos])
	if len(names) != pos-1 {
		return "", false, nil, false
	}
	addr = tr.RootName()
	for _, n := range names {
		addr += "." + n
	}
	rest = tr[pos:]
	if len(rest) > 0 {
		if idx, isIndex := rest[0].(hcl.TraverseIndex); isIndex {
			if !isZero(idx.Key) {
				return "", false, nil, false
			}
			return addr, true, rest[1:], true
		}
	}
	return addr, false, rest, true
}
