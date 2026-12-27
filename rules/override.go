package rules

import (
	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// mergeOverrides applies the blocks of override files to the blocks they override, the way
// Terraform does: an argument replaces the argument of the same name, and nested blocks
// replace all nested blocks of the same type. lifecycle merges by argument, and locals and
// required_providers merge by name.
func mergeOverrides(blocks []*Block) []*Block {
	var out, overrides []*Block
	for _, b := range blocks {
		if isOverrideFile(b.File) {
			overrides = append(overrides, b)
		} else {
			out = append(out, b)
		}
	}
	for _, o := range overrides {
		switch o.Type {
		case "locals", "terraform":
			// These may be split over many blocks, so drop what is replaced wherever it stands.
			for i, b := range out {
				if b.Type == o.Type {
					out[i] = withBody(b, dropReplaced(b.Body, o.Body))
				}
			}
			out = append(out, o)
		default:
			base := -1
			for i, b := range out {
				if b.Type == o.Type && b.Address() != "" && b.Address() == o.Address() {
					base = i
				}
			}
			if base < 0 {
				out = append(out, o)
				continue
			}
			out[base] = withBody(out[base], overlay(out[base].Body, o.Body))
		}
	}
	return out
}

func withBody(b *Block, body *hclsyntax.Body) *Block {
	c := *b
	c.Body = body
	return &c
}

// blockKind returns a nested block's type, seeing through dynamic blocks.
func blockKind(b *hclsyntax.Block) string {
	if b.Type == "dynamic" && len(b.Labels) == 1 {
		return b.Labels[0]
	}
	return b.Type
}

// dropReplaced returns a copy of base without what over declares again.
func dropReplaced(base, over *hclsyntax.Body) *hclsyntax.Body {
	c := *base
	c.Attributes = hclsyntax.Attributes{}
	for name, a := range base.Attributes {
		if over.Attributes[name] == nil {
			c.Attributes[name] = a
		}
	}
	replaced := map[string]*hclsyntax.Block{}
	for _, nb := range over.Blocks {
		kind := blockKind(nb)
		replaced[kind] = nb
		// A backend and a cloud block exclude each other.
		if kind == "backend" {
			replaced["cloud"] = nb
		} else if kind == "cloud" {
			replaced["backend"] = nb
		}
	}
	c.Blocks = nil
	for _, nb := range base.Blocks {
		by := replaced[blockKind(nb)]
		if by == nil {
			c.Blocks = append(c.Blocks, nb)
			continue
		}
		if nb.Type == "lifecycle" || nb.Type == "required_providers" {
			kept := *nb
			kept.Body = dropReplaced(nb.Body, by.Body)
			c.Blocks = append(c.Blocks, &kept)
		}
	}
	return &c
}

// overlay returns base with the arguments and nested blocks of over applied.
func overlay(base, over *hclsyntax.Body) *hclsyntax.Body {
	c := dropReplaced(base, over)
	for name, a := range over.Attributes {
		c.Attributes[name] = a
	}
	c.Blocks = append(c.Blocks, over.Blocks...)
	return c
}

// constant returns the value of an expression that refers to nothing, or ok = false.
func constant(expr hclsyntax.Expression) (v constantValue, ok bool) {
	if expr == nil || len(expr.Variables()) > 0 {
		return v, false
	}
	val, diags := expr.Value(nil)
	if diags.HasErrors() || !val.IsWhollyKnown() {
		return v, false
	}
	return constantValue{val}, true
}

// live returns the branches of a conditional that can run: one when the condition is
// constant, otherwise both.
func live(e *hclsyntax.ConditionalExpr) []hclsyntax.Expression {
	if v, ok := constant(e.Condition); ok {
		if on, ok := v.bool(); ok {
			if on {
				return []hclsyntax.Expression{e.TrueResult}
			}
			return []hclsyntax.Expression{e.FalseResult}
		}
	}
	return []hclsyntax.Expression{e.TrueResult, e.FalseResult}
}

// pathNames returns the names in a traversal's steps, leaving out instance and list numbers.
// ok is false when a step is neither a name nor a constant key.
func pathNames(steps hcl.Traversal) (out []string, ok bool) {
	for _, s := range steps {
		switch s := s.(type) {
		case hcl.TraverseAttr:
			out = append(out, s.Name)
		case hcl.TraverseIndex:
			if key, isString := (constantValue{s.Key}).string(); isString {
				out = append(out, key)
			}
		default:
			return nil, false
		}
	}
	return out, true
}
