package rules

import (
	"fmt"
	"slices"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// volatileWalk finds the calls to nondeterministic functions whose result becomes part of an
// argument's value. It follows locals, but only along the attribute that is read, and leaves
// out what cannot change the value: conditions, comparisons, and branches that never run.
type volatileWalk struct {
	m *Module
	// ignored holds the paths in lifecycle.ignore_changes.
	ignored [][]string
	// seen ends cycles and keeps locals that share others from being followed twice.
	seen map[string]bool
	// active holds the locals being followed. A cycle would grow its path forever.
	active map[string]bool
	found  []*hclsyntax.FunctionCallExpr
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
		if nb.Type == "dynamic" {
			if it := nb.Body.Attributes["iterator"]; it != nil && hcl.ExprAsKeyword(it.Expr) == "local" {
				continue
			}
			for _, cb := range nb.Body.Blocks {
				if cb.Type == "content" {
					w.body(cb.Body, join(at, blockKind(nb)), skip)
				}
			}
			continue
		}
		w.body(nb.Body, join(at, nb.Type), skip)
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
		for _, x := range w.m.live(e) {
			w.value(x, read, at, exact)
		}
	case *hclsyntax.ObjectConsExpr:
		w.object(e, read, at, exact)
	case *hclsyntax.TupleConsExpr:
		for i, x := range e.Exprs {
			if len(read) == 0 {
				w.value(x, nil, at, exact)
			} else if read[0] == fmt.Sprintf("#%d", i) {
				w.value(x, read[1:], at, exact)
			}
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
		if len(read) > 0 || w.m.neverRuns(e) || e.KeyVar == "local" || e.ValVar == "local" {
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
			key := item.KeyExpr
			if k, ok := key.(*hclsyntax.ObjectConsKeyExpr); ok {
				key = k.Wrapped
			}
			w.value(key, nil, at, false)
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
	case "merge":
		w.merge(e, read, at, exact)
	case "try", "coalesce":
		// The first argument that has a value is the result.
		for _, a := range e.Args {
			w.value(a, read, at, exact)
			if e.Name == "try" && w.m.alwaysSucceeds(a) {
				return
			}
			// coalesce() passes over null and "".
			if v, ok := w.m.constant(a); ok && e.Name == "coalesce" && !v.null() {
				if s, isString := v.string(); !isString || s != "" {
					return
				}
			}
		}
	case "tomap", "sensitive", "nonsensitive":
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

// merge walks the arguments of merge() from the last, because a later key wins. A key that a
// later argument writes out hides the same key in the ones before.
func (w *volatileWalk) merge(e *hclsyntax.FunctionCallExpr, read, at []string, exact bool) {
	outer := w.ignored
	defer func() { w.ignored = outer }()
	for i := len(e.Args) - 1; i >= 0; i-- {
		w.value(e.Args[i], read, at, exact)
		obj, ok := w.m.resolve(e.Args[i]).(*hclsyntax.ObjectConsExpr)
		if !ok {
			continue
		}
		for _, item := range obj.Items {
			name, known := keyName(item.KeyExpr)
			if !known {
				continue
			}
			if len(read) > 0 && name == read[0] {
				return
			}
			if len(read) == 0 {
				w.ignored = append(slices.Clone(w.ignored), join(at, name))
			}
		}
	}
}

func (w *volatileWalk) local(tr hcl.Traversal, read, at []string, exact bool) {
	if tr.RootName() != "local" || len(tr) < 2 {
		return
	}
	key := referenceAddr(tr[:2])
	le, ok := w.m.locals[key]
	if !ok || w.active[key] {
		return
	}
	read = append(steps(tr[2:]), read...)
	id := fmt.Sprintf("%q %q %q %v %q", key, read, at, exact, w.ignored)
	if w.seen[id] {
		return
	}
	w.seen[id] = true
	w.active[key] = true
	w.value(le, read, at, exact)
	delete(w.active, key)
}

// steps returns the steps of a traversal as text: a name or string key as it is, a list
// number as "#0", and anything else as "#".
func steps(tr hcl.Traversal) []string {
	out := []string{}
	for _, s := range tr {
		step := "#"
		switch s := s.(type) {
		case hcl.TraverseRoot:
			step = s.Name
		case hcl.TraverseAttr:
			step = s.Name
		case hcl.TraverseIndex:
			if key, ok := (constantValue{s.Key}).string(); ok {
				step = key
			} else if s.Key.Type() == cty.Number {
				step = "#" + s.Key.AsBigFloat().Text('f', -1)
			}
		}
		out = append(out, step)
	}
	return out
}
