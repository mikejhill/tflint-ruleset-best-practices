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
				if key := overrideKey(b); key != "" && key == overrideKey(o) {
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

// overrideKey identifies the block an override file's block applies to, or "".
func overrideKey(b *Block) string {
	if b.Type != "provider" || len(b.Labels) != 1 {
		return b.Address()
	}
	alias := ""
	if a := b.Attr("alias"); a != nil {
		alias, _ = stringValue(a.Expr)
	}
	return "provider." + b.Labels[0] + "." + alias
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
		if o := over.Attributes[name]; o == nil || (name == "ignore_changes" && addsToIgnored(a, o)) {
			c.Attributes[name] = a
		}
	}
	replaced := map[string]*hclsyntax.Block{}
	for _, nb := range over.Blocks {
		kind := blockKind(nb)
		replaced[kind] = nb
		// A backend and a cloud block exclude each other.
		switch kind {
		case "backend":
			replaced["cloud"] = nb
		case "cloud":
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

// addsToIgnored reports whether an ignore_changes argument stays in force beside the one in
// an override file: Terraform keeps "all", and keeps the list when the override's is empty.
func addsToIgnored(base, over *hclsyntax.Attribute) bool {
	if hcl.ExprAsKeyword(base.Expr) == "all" {
		return true
	}
	list, diags := hcl.ExprList(over.Expr)
	return !diags.HasErrors() && len(list) == 0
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
