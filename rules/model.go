package rules

import (
	"sort"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
	"github.com/zclconf/go-cty/cty"
)

// Block is one top-level block of the module, in native syntax.
type Block struct {
	Type   string
	Labels []string
	Body   *hclsyntax.Body
	Def    hcl.Range
	File   string
}

// Attr returns a top-level attribute of the block, or nil.
func (b *Block) Attr(name string) *hclsyntax.Attribute {
	return b.Body.Attributes[name]
}

// Module is the parsed content of the module under inspection.
type Module struct {
	Blocks []*Block
	// JSON records what the module's JSON files declare ("terraform", "backend", or "*" when a file
	// could not be read), and JSONVariables their variable names. Rules that report something
	// missing stay quiet when it may be declared there.
	JSON          map[string]bool
	JSONVariables map[string]bool
	// nodes maps a dependency address (aws_s3_bucket.this, data.x.y, module.m, local.l,
	// variable.v, output.o) to the block or local attribute that declares it.
	nodes map[string]bool
	// edges maps an address to the addresses its expressions reference.
	edges map[string]map[string]bool
	// locals maps local.<name> to its expression.
	locals map[string]hclsyntax.Expression
	// Results per local, so locals that share others are followed once: switchRefs,
	// onWithCreate, conditionRefs, OffWhen (keyed by variable and local), and unknownKey and
	// unknownElement.
	switches   map[string]map[string]bool
	createOn   map[string]bool
	conditions map[string]map[string]bool
	off        map[string]bool
	unknown    map[string]string
	constants  map[string]*constantValue
	// comments maps file name to the set of line numbers that hold a comment.
	comments map[string]map[int]bool
}

// gatedKinds are the block types whose count or for_each a shared module must gate.
var gatedKinds = map[string]bool{"resource": true, "data": true, "module": true, "ephemeral": true}

// LoadModule reads every native-syntax file of the module. JSON files are skipped.
func LoadModule(runner tflint.Runner) (*Module, error) {
	files, err := runner.GetFiles()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	m := &Module{
		JSON:          map[string]bool{},
		JSONVariables: map[string]bool{},
		nodes:         map[string]bool{},
		edges:         map[string]map[string]bool{},
		locals:        map[string]hclsyntax.Expression{},
		switches:      map[string]map[string]bool{},
		createOn:      map[string]bool{},
		conditions:    map[string]map[string]bool{},
		off:           map[string]bool{},
		unknown:       map[string]string{},
		constants:     map[string]*constantValue{},
		comments:      map[string]map[int]bool{},
	}
	for _, name := range names {
		file := files[name]
		body, ok := file.Body.(*hclsyntax.Body)
		if !ok {
			m.readJSON(file.Body)
			continue
		}
		m.comments[name] = commentLines(file.Bytes, name)
		for _, b := range body.Blocks {
			m.Blocks = append(m.Blocks, &Block{Type: b.Type, Labels: b.Labels, Body: b.Body, Def: b.DefRange(), File: name})
		}
	}
	m.Blocks = mergeOverrides(m.Blocks)
	m.build()
	return m, nil
}

func commentLines(src []byte, filename string) map[int]bool {
	lines := map[int]bool{}
	tokens, _ := hclsyntax.LexConfig(src, filename, hcl.InitialPos)
	for _, t := range tokens {
		if t.Type != hclsyntax.TokenComment {
			continue
		}
		for l := t.Range.Start.Line; l <= t.Range.End.Line; l++ {
			// A line comment's range ends at the start of the next line.
			if l == t.Range.End.Line && t.Range.End.Column == 1 && l > t.Range.Start.Line {
				continue
			}
			lines[l] = true
		}
	}
	return lines
}

// readJSON records which variables, and whether a backend or cloud block, a JSON file
// declares, read through the HCL JSON body so repeated keys merge as Terraform merges them.
// A file it cannot read counts as declaring everything.
func (m *Module) readJSON(body hcl.Body) {
	content, _, diags := body.PartialContent(&hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
		{Type: "variable", LabelNames: []string{"name"}},
		{Type: "terraform"},
	}})
	if diags.HasErrors() {
		m.JSON["*"] = true
		return
	}
	for _, b := range content.Blocks {
		if b.Type == "variable" {
			m.JSONVariables[b.Labels[0]] = true
			continue
		}
		m.JSON["terraform"] = true
		inner, _, diags := b.Body.PartialContent(&hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
			{Type: "backend", LabelNames: []string{"type"}},
			{Type: "cloud"},
		}})
		if diags.HasErrors() || len(inner.Blocks) > 0 {
			m.JSON["backend"] = true
		}
	}
}

// WithChecks returns the top-level blocks followed by the data blocks nested in check blocks.
func (m *Module) WithChecks() []*Block {
	out := append([]*Block(nil), m.Blocks...)
	for _, b := range m.Blocks {
		if b.Type != "check" {
			continue
		}
		for _, nb := range b.Body.Blocks {
			if nb.Type == "data" {
				out = append(out, &Block{Type: nb.Type, Labels: nb.Labels, Body: nb.Body, Def: nb.DefRange(), File: b.File})
			}
		}
	}
	return out
}

// Address returns the dependency address a block declares, or "".
func (b *Block) Address() string {
	switch {
	case b.Type == "resource" && len(b.Labels) == 2:
		return b.Labels[0] + "." + b.Labels[1]
	case (b.Type == "data" || b.Type == "ephemeral") && len(b.Labels) == 2:
		return b.Type + "." + b.Labels[0] + "." + b.Labels[1]
	case (b.Type == "module" || b.Type == "output" || b.Type == "variable") && len(b.Labels) == 1:
		return b.Type + "." + b.Labels[0]
	}
	return ""
}

func (m *Module) build() {
	for _, b := range m.Blocks {
		if b.Type == "locals" {
			for name, a := range b.Body.Attributes {
				m.nodes["local."+name] = true
				m.locals["local."+name] = a.Expr
			}
		}
	}
	for _, b := range m.Blocks {
		if addr := b.Address(); addr != "" {
			m.nodes[addr] = true
		}
	}
	for _, b := range m.Blocks {
		if b.Type == "locals" {
			for name, a := range b.Body.Attributes {
				m.edges["local."+name] = m.known(exprRefs(a.Expr, nil), "local."+name)
			}
			continue
		}
		if addr := b.Address(); addr != "" {
			m.edges[addr] = m.known(bodyRefs(b.Body, nil, ""), addr)
		}
	}
}

func (m *Module) known(refs map[string]bool, self string) map[string]bool {
	out := map[string]bool{}
	for r := range refs {
		if m.nodes[r] && r != self {
			out[r] = true
		}
	}
	return out
}

// bodyRefs collects references from every expression in a body, skipping the attribute
// named skip (used to drop depends_on) and names a dynamic block binds.
func bodyRefs(body *hclsyntax.Body, shadow map[string]bool, skip string) map[string]bool {
	out := map[string]bool{}
	for name, a := range body.Attributes {
		if name == skip {
			continue
		}
		for r := range exprRefs(a.Expr, shadow) {
			out[r] = true
		}
	}
	for _, nb := range body.Blocks {
		inner := shadow
		if nb.Type == "dynamic" && len(nb.Labels) == 1 {
			iter := nb.Labels[0]
			if it, ok := nb.Body.Attributes["iterator"]; ok {
				if trav, diags := hcl.AbsTraversalForExpr(it.Expr); !diags.HasErrors() && len(trav) == 1 {
					iter = trav.RootName()
				}
			}
			inner = copySet(shadow)
			inner[iter] = true
			// for_each of the dynamic block itself is outside the iterator's scope.
			if fe, ok := nb.Body.Attributes["for_each"]; ok {
				for r := range exprRefs(fe.Expr, shadow) {
					out[r] = true
				}
			}
			for name, a := range nb.Body.Attributes {
				if name == "for_each" || name == "iterator" {
					continue
				}
				for r := range exprRefs(a.Expr, inner) {
					out[r] = true
				}
			}
			for _, cb := range nb.Body.Blocks {
				for r := range bodyRefs(cb.Body, inner, "") {
					out[r] = true
				}
			}
			continue
		}
		for r := range bodyRefs(nb.Body, inner, "") {
			out[r] = true
		}
	}
	return out
}

// exprRefs returns the dependency addresses an expression references. hclsyntax already
// drops names bound by for expressions; shadow drops dynamic block iterators.
func exprRefs(expr hcl.Expression, shadow map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, t := range expr.Variables() {
		root := t.RootName()
		if shadow[root] {
			continue
		}
		parts := []string{root}
		for _, step := range t[1:] {
			if a, ok := step.(hcl.TraverseAttr); ok {
				parts = append(parts, a.Name)
				continue
			}
			break
		}
		switch root {
		case "data", "ephemeral":
			if len(parts) >= 3 {
				out[root+"."+parts[1]+"."+parts[2]] = true
			}
		case "module", "local":
			if len(parts) >= 2 {
				out[root+"."+parts[1]] = true
			}
		case "var":
			if len(parts) >= 2 {
				out["variable."+parts[1]] = true
			}
		case "count", "each", "self", "path", "terraform":
		default:
			if len(parts) >= 2 {
				out[root+"."+parts[1]] = true
			}
		}
	}
	return out
}

func copySet(s map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k := range s {
		out[k] = true
	}
	return out
}

// conditionRefs returns the references an expression decides on: everything in a condition
// (cond true), and, in a value, the conditions of its conditionals, following locals.
func (m *Module) conditionRefs(expr hclsyntax.Expression, cond bool) map[string]bool {
	out := map[string]bool{}
	if cond {
		return copySet(m.switchRefs(expr))
	}
	switch e := unparen(expr).(type) {
	case *hclsyntax.ConditionalExpr:
		// A condition is a switch only if a branch is empty; otherwise it picks a size.
		if m.emptyValue(e.TrueResult, nil) || m.emptyValue(e.FalseResult, nil) {
			for r := range m.conditionRefs(e.Condition, true) {
				out[r] = true
			}
		}
		for _, x := range []hclsyntax.Expression{e.TrueResult, e.FalseResult} {
			for r := range m.conditionRefs(x, false) {
				out[r] = true
			}
		}
	case *hclsyntax.ForExpr:
		// A part of an if filter that does not look at the element is on or off for all of
		// them: a switch. One that reads the element (k == "base" || ...) may always keep some.
		for _, c := range conjuncts(e.CondExpr) {
			if readsAny(c, e.KeyVar, e.ValVar) {
				continue
			}
			for r := range m.conditionRefs(c, true) {
				out[r] = true
			}
		}
	case *hclsyntax.ScopeTraversalExpr:
		key := referenceAddr(e.Traversal)
		le, ok := m.locals[key]
		if !ok {
			break
		}
		if done, ok := m.conditions[key]; ok {
			return copySet(done)
		}
		m.conditions[key] = nil // ends cycles
		m.conditions[key] = m.conditionRefs(le, false)
		return copySet(m.conditions[key])
	}
	return out
}

// switchRefs returns the references that can turn a condition off, following locals. In
// var.create || x, x cannot: the condition holds whenever the module is on.
func (m *Module) switchRefs(expr hclsyntax.Expression) map[string]bool {
	if m.onWithCreate(expr) {
		return map[string]bool{"variable.create": true}
	}
	switch e := unparen(expr).(type) {
	case *hclsyntax.BinaryOpExpr:
		if e.Op != hclsyntax.OpLogicalAnd && e.Op != hclsyntax.OpLogicalOr {
			break
		}
		out := copySet(m.switchRefs(e.LHS))
		for r := range m.switchRefs(e.RHS) {
			out[r] = true
		}
		return out
	case *hclsyntax.ScopeTraversalExpr:
		key := referenceAddr(e.Traversal)
		le, ok := m.locals[key]
		if !ok || len(e.Traversal) != 2 {
			break
		}
		if done, ok := m.switches[key]; ok {
			return done
		}
		m.switches[key] = nil // ends cycles
		m.switches[key] = m.switchRefs(le)
		return m.switches[key]
	}
	return m.Closure(expr)
}

// onWithCreate reports whether a condition always holds when var.create is true: var.create
// itself, an || with such a side, or an && of two, directly or through locals.
func (m *Module) onWithCreate(expr hclsyntax.Expression) bool {
	switch e := unparen(expr).(type) {
	case *hclsyntax.BinaryOpExpr:
		switch e.Op {
		case hclsyntax.OpLogicalOr:
			return m.onWithCreate(e.LHS) || m.onWithCreate(e.RHS)
		case hclsyntax.OpLogicalAnd:
			return m.onWithCreate(e.LHS) && m.onWithCreate(e.RHS)
		}
	case *hclsyntax.ScopeTraversalExpr:
		if len(e.Traversal) != 2 {
			return false
		}
		if attr, ok := e.Traversal[1].(hcl.TraverseAttr); ok && e.Traversal.RootName() == "var" {
			return attr.Name == "create"
		}
		key := referenceAddr(e.Traversal)
		le, ok := m.locals[key]
		if !ok {
			return false
		}
		if done, ok := m.createOn[key]; ok {
			return done
		}
		m.createOn[key] = false // ends cycles
		m.createOn[key] = m.onWithCreate(le)
		return m.createOn[key]
	}
	return false
}

// conjuncts splits a condition at its top-level && operators. A nil condition has none.
func conjuncts(expr hclsyntax.Expression) []hclsyntax.Expression {
	if expr == nil {
		return nil
	}
	if e, ok := unparen(expr).(*hclsyntax.BinaryOpExpr); ok && e.Op == hclsyntax.OpLogicalAnd {
		return append(conjuncts(e.LHS), conjuncts(e.RHS)...)
	}
	return []hclsyntax.Expression{expr}
}

// emptyValue is isEmpty that also follows locals.
func (m *Module) emptyValue(expr hclsyntax.Expression, seen map[string]bool) bool {
	if isEmpty(expr) {
		return true
	}
	t, ok := unparen(expr).(*hclsyntax.ScopeTraversalExpr)
	if !ok || t.Traversal.RootName() != "local" || len(t.Traversal) != 2 {
		return false
	}
	attr, ok := t.Traversal[1].(hcl.TraverseAttr)
	key := "local." + attr.Name
	if !ok || seen[key] {
		return false
	}
	le, ok := m.locals[key]
	if !ok {
		return false
	}
	next := copySet(seen)
	next[key] = true
	return m.emptyValue(le, next)
}

// readsAny reports whether expr references any of the given names (empty names ignored).
func readsAny(expr hclsyntax.Expression, names ...string) bool {
	for _, t := range expr.Variables() {
		for _, n := range names {
			if n != "" && t.RootName() == n {
				return true
			}
		}
	}
	return false
}

// HasComment reports whether any line in [from, to] of file holds a comment.
func (m *Module) HasComment(file string, from, to int) bool {
	for l := from; l <= to; l++ {
		if m.comments[file][l] {
			return true
		}
	}
	return false
}

// Closure returns the references of expr, expanding locals transitively.
func (m *Module) Closure(expr hcl.Expression) map[string]bool {
	out := map[string]bool{}
	todo := []string{}
	for r := range exprRefs(expr, nil) {
		todo = append(todo, r)
	}
	for len(todo) > 0 {
		r := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if out[r] {
			continue
		}
		out[r] = true
		if e, ok := m.locals[r]; ok {
			for rr := range exprRefs(e, nil) {
				todo = append(todo, rr)
			}
		}
	}
	return out
}

// OffWhen reports whether expr is false, zero, or empty whenever var.<switch> is false.
// It understands parentheses, &&, ||, conditionals with an empty false branch, and locals;
// anything else counts as not gated.
func (m *Module) OffWhen(expr hcl.Expression, switchVar string) bool {
	if isEmpty(expr) {
		return true
	}
	switch e := expr.(type) {
	case *hclsyntax.ParenthesesExpr:
		return m.OffWhen(e.Expression, switchVar)
	case *hclsyntax.ConditionalExpr:
		if m.OffWhen(e.Condition, switchVar) && isEmpty(e.FalseResult) {
			return true
		}
		return m.OffWhen(e.TrueResult, switchVar) && m.OffWhen(e.FalseResult, switchVar)
	case *hclsyntax.BinaryOpExpr:
		switch e.Op {
		case hclsyntax.OpLogicalAnd:
			return m.OffWhen(e.LHS, switchVar) || m.OffWhen(e.RHS, switchVar)
		case hclsyntax.OpLogicalOr:
			return m.OffWhen(e.LHS, switchVar) && m.OffWhen(e.RHS, switchVar)
		}
	case *hclsyntax.ScopeTraversalExpr:
		t := e.Traversal
		if len(t) != 2 {
			return false
		}
		attr, ok := t[1].(hcl.TraverseAttr)
		if !ok {
			return false
		}
		switch t.RootName() {
		case "var":
			return attr.Name == switchVar
		case "local":
			key := "local." + attr.Name
			le, ok := m.locals[key]
			if !ok {
				return false
			}
			cached := switchVar + " " + key
			if done, ok := m.off[cached]; ok {
				return done
			}
			m.off[cached] = false // ends cycles
			m.off[cached] = m.OffWhen(le, switchVar)
			return m.off[cached]
		}
	}
	return false
}

func isEmpty(expr hcl.Expression) bool {
	switch e := expr.(type) {
	case *hclsyntax.ParenthesesExpr:
		return isEmpty(e.Expression)
	case *hclsyntax.LiteralValueExpr:
		v := e.Val
		if v.IsNull() || !v.IsKnown() {
			return false
		}
		if v.Type().FriendlyName() == "number" {
			bf := v.AsBigFloat()
			return bf.Sign() == 0
		}
		if v.Type().FriendlyName() == "bool" {
			return v.False()
		}
	case *hclsyntax.ObjectConsExpr:
		return len(e.Items) == 0
	case *hclsyntax.TupleConsExpr:
		return len(e.Exprs) == 0
	case *hclsyntax.FunctionCallExpr:
		switch e.Name {
		case "toset", "tomap", "tolist":
			return len(e.Args) == 1 && isEmpty(e.Args[0])
		case "length":
			// Not isEmpty alone: length(true ? 0 : "a") measures the string "0".
			if len(e.Args) != 1 || e.ExpandFinal {
				return false
			}
			switch arg := e.Args[0].(type) {
			case *hclsyntax.ObjectConsExpr, *hclsyntax.TupleConsExpr, *hclsyntax.FunctionCallExpr:
				return isEmpty(arg)
			}
			return false
		case "merge", "concat":
			for _, a := range e.Args {
				if !isEmpty(a) {
					return false
				}
			}
			return len(e.Args) > 0 && !e.ExpandFinal
		}
	}
	// Constant expressions such as 1 - 1.
	if len(expr.Variables()) == 0 {
		v, diags := expr.Value(nil)
		if diags.HasErrors() || v.IsNull() || !v.IsKnown() {
			return false
		}
		switch {
		case v.Type() == cty.Number:
			return v.AsBigFloat().Sign() == 0
		case v.Type() == cty.Bool:
			return v.False()
		case v.CanIterateElements():
			return v.LengthInt() == 0
		}
	}
	return false
}

// sortedAttrs returns a body's attributes in source order.
func sortedAttrs(body *hclsyntax.Body) []*hclsyntax.Attribute {
	out := make([]*hclsyntax.Attribute, 0, len(body.Attributes))
	for _, a := range body.Attributes {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SrcRange.Start.Byte < out[j].SrcRange.Start.Byte })
	return out
}

// exprSource summarizes a top-level argument: the root name of a plain reference
// ("bool" for type = bool), "true" or "false" for a bool literal, "?" for anything else,
// and "" when the argument is absent.
func exprSource(b *Block, name string) string {
	a := b.Attr(name)
	if a == nil {
		return ""
	}
	expr := unparen(a.Expr)
	if t, ok := expr.(*hclsyntax.ScopeTraversalExpr); ok {
		return t.Traversal.RootName()
	}
	if l, ok := expr.(*hclsyntax.LiteralValueExpr); ok && l.Val.Type().FriendlyName() == "bool" && l.Val.IsKnown() && !l.Val.IsNull() {
		if l.Val.True() {
			return "true"
		}
		return "false"
	}
	return "?"
}

// unparen strips any parentheses around an expression.
func unparen(expr hclsyntax.Expression) hclsyntax.Expression {
	for {
		p, ok := expr.(*hclsyntax.ParenthesesExpr)
		if !ok {
			return expr
		}
		expr = p.Expression
	}
}
