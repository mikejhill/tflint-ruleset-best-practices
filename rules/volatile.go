package rules

import (
	"slices"
	"strings"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// volatileWalk finds the calls to nondeterministic functions whose result becomes part of an
// argument's value. It follows locals, but only along the attribute that is read, and leaves
// out what cannot change the value: conditions, comparisons, and branches that never run.
type volatileWalk struct {
	m *Module
	// ignored holds the paths in lifecycle.ignore_changes.
	ignored [][]string
	// seen ends cycles and keeps locals that share others from being followed twice.
	seen  map[string]bool
	found []*hclsyntax.FunctionCallExpr
}

// body walks the arguments of a body and its nested blocks. at is the path of the body.
func (w *volatileWalk) body(b *hclsyntax.Body, at []string, skip map[string]bool) {
	for _, a := range sortedAttrs(b) {
		if len(at) == 0 && skip[a.Name] {
			continue
		}
		w.value(a.Expr, nil, join(at, a.Name), true)
	}
	for _, nb := range b.Blocks {
		if skip[nb.Type] {
			continue
		}
		inner := nb.Body
		if nb.Type == "dynamic" {
			for _, cb := range nb.Body.Blocks {
				if cb.Type == "content" {
					w.body(cb.Body, join(at, blockKind(nb)), skip)
				}
			}
			continue
		}
		w.body(inner, join(at, nb.Type), skip)
	}
}

func join(path []string, name string) []string { return append(slices.Clone(path), name) }

func startsWith(path, prefix []string) bool {
	return len(path) >= len(prefix) && slices.Equal(path[:len(prefix)], prefix)
}

// isIgnored reports whether ignore_changes covers a call at a path. exact is false when the
// call is somewhere below the path, so an ignored path further down may be the one.
func (w *volatileWalk) isIgnored(at []string, exact bool) bool {
	for _, p := range w.ignored {
		if startsWith(at, p) || (!exact && startsWith(p, at)) {
			return true
		}
	}
	return false
}

// value walks an expression whose value, after the steps in read, ends up at the path at.
func (w *volatileWalk) value(expr hclsyntax.Expression, read, at []string, exact bool) {
	switch e := unparen(expr).(type) {
	case nil, *hclsyntax.LiteralValueExpr, *hclsyntax.BinaryOpExpr, *hclsyntax.UnaryOpExpr:
		// Comparing with the time gives the same answer in almost every plan.
	case *hclsyntax.ConditionalExpr:
		for _, x := range live(e) {
			w.value(x, read, at, exact)
		}
	case *hclsyntax.ObjectConsExpr:
		w.object(e, read, at, exact)
	case *hclsyntax.TupleConsExpr:
		for _, x := range e.Exprs {
			w.value(x, read, at, exact)
		}
	case *hclsyntax.TemplateExpr:
		for _, p := range e.Parts {
			w.value(p, nil, at, exact)
		}
	case *hclsyntax.TemplateWrapExpr:
		w.value(e.Wrapped, read, at, exact)
	case *hclsyntax.TemplateJoinExpr:
		w.value(e.Tuple, nil, at, false)
	case *hclsyntax.ForExpr:
		if len(read) > 0 {
			return
		}
		if e.KeyExpr != nil {
			w.value(e.KeyExpr, nil, at, false)
		}
		w.value(e.ValExpr, nil, at, false)
		if hcl.ExprAsKeyword(e.ValExpr) == e.ValVar {
			w.value(e.CollExpr, nil, at, false)
		}
	case *hclsyntax.FunctionCallExpr:
		w.call(e, read, at, exact)
	case *hclsyntax.ScopeTraversalExpr:
		w.local(e.Traversal, read, at, exact)
	}
}

func (w *volatileWalk) object(e *hclsyntax.ObjectConsExpr, read, at []string, exact bool) {
	for _, item := range e.Items {
		name, known := keyName(item.KeyExpr)
		switch {
		case len(read) > 0 && known && name == read[0]:
			w.value(item.ValueExpr, read[1:], at, exact)
		case len(read) > 0:
			// Another attribute than the one that is read, or one that cannot be told.
		case known:
			below := at
			if exact {
				below = join(at, name)
			}
			w.value(item.ValueExpr, nil, below, exact)
		default:
			w.value(item.KeyExpr, nil, at, false)
			w.value(item.ValueExpr, nil, at, false)
		}
	}
}

// keyName returns the name of an object key that is a word or a constant string.
func keyName(key hclsyntax.Expression) (string, bool) {
	if k, ok := key.(*hclsyntax.ObjectConsKeyExpr); ok {
		if !k.ForceNonLiteral {
			if word := hcl.ExprAsKeyword(k.Wrapped); word != "" {
				return word, true
			}
		}
		key = k.Wrapped
	}
	return stringValue(key)
}

func (w *volatileWalk) call(e *hclsyntax.FunctionCallExpr, read, at []string, exact bool) {
	if nondeterministic[e.Name] {
		if !w.isIgnored(at, exact) {
			w.found = append(w.found, e)
		}
		return
	}
	switch e.Name {
	case "length", "keys", "can", "timecmp", "contains", "alltrue", "anytrue", "startswith", "endswith", "type":
		return // the result does not hold the value
	case "merge", "try", "coalesce", "tomap", "sensitive", "nonsensitive":
		// These return an argument, or the attributes of all of them.
		for _, a := range e.Args {
			w.value(a, read, at, exact)
		}
	default:
		if len(read) > 0 {
			return // which part of the result is read cannot be told
		}
		for _, a := range e.Args {
			w.value(a, nil, at, false)
		}
	}
}

func (w *volatileWalk) local(tr hcl.Traversal, read, at []string, exact bool) {
	if tr.RootName() != "local" || len(tr) < 2 {
		return
	}
	key := referenceAddr(tr[:2])
	le, ok := w.m.locals[key]
	if !ok {
		return
	}
	names, ok := pathNames(tr[2:])
	if !ok {
		return
	}
	read = append(names, read...)
	sep := "\x00"
	id := key + sep + strings.Join(read, sep) + sep + sep + strings.Join(at, sep)
	if !exact {
		id += sep + "?"
	}
	if w.seen[id] {
		return
	}
	w.seen[id] = true
	w.value(le, read, at, exact)
}
