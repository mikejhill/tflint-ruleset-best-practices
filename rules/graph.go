package rules

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
	"github.com/zclconf/go-cty/cty"
)

// Node kinds in the module dependency graph.
const (
	kindResource  = "resource"
	kindData      = "data"
	kindEphemeral = "ephemeral"
	kindModule    = "module"
	kindLocal     = "local"
)

// node is a referenceable object declared in the module being inspected.
type node struct {
	// Addr is the configuration address, e.g. "aws_s3_bucket.logs",
	// "data.aws_iam_policy_document.x", "module.network", "local.tags".
	Addr string
	Kind string
	// Block is the declaring block. Nil for locals.
	Block *hclsyntax.Block
	// Refs maps each implicitly referenced address to the source ranges of the references.
	// A reference to one instance (x.r[0].id) is keyed "x.r[key]": it orders this object
	// behind that instance only, so it never stands in for depends_on = [x.r], but the
	// instance still waits for everything x.r's configuration references. x.r[0] counts as
	// the whole of x.r when x.r's count is at most 1, because it is then the only instance.
	Refs map[string][]hcl.Range
	// Expansion holds a module call's count and for_each references, keyed like Refs. Every
	// object and output of the module waits for them.
	Expansion map[string][]hcl.Range
	// DependsOn is the parsed depends_on argument, if present.
	DependsOn *dependsOn
	// Overridden marks an object that an override file (override.tf, *_override.tf) also
	// declares. Terraform merges the two, which this graph does not model, so rules skip it
	// and its edges are not followed.
	Overridden bool
}

// dependsOn is a parsed depends_on argument.
type dependsOn struct {
	Attr    *hclsyntax.Attribute
	Entries []dependsOnEntry
}

// dependsOnEntry is one element of a depends_on list.
type dependsOnEntry struct {
	// Addr is the target address, or "" if the element is not a static reference to a
	// whole object.
	Addr string
	// Key identifies the element for duplicate detection; "" if it is not a reference.
	Key   string
	Range hcl.Range
}

// graph is the static dependency graph of a single Terraform module.
//
// Edges are derived only from constructs that Terraform is known to treat as
// dependencies. When in doubt an edge is omitted: a missing edge can only hide
// a finding (false negative), never invent one (false positive).
type graph struct {
	Nodes map[string]*node
	// JSONOverride is true when the folder may hold configuration this graph cannot see: a
	// JSON override, or any OpenTofu .tofu file (TFLint never passes those on). The effective
	// configuration is unknown, so depends_on_redundant stays quiet.
	JSONOverride bool
}

// sortedNodes returns nodes in a stable order so that issues are emitted deterministically.
func (g *graph) sortedNodes() []*node {
	out := make([]*node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		ra, rb := nodeRange(a), nodeRange(b)
		if ra.Filename != rb.Filename {
			return ra.Filename < rb.Filename
		}
		if ra.Start.Byte != rb.Start.Byte {
			return ra.Start.Byte < rb.Start.Byte
		}
		return a.Addr < b.Addr
	})
	return out
}

func nodeRange(n *node) hcl.Range {
	if n.Block != nil {
		return n.Block.DefRange()
	}
	return hcl.Range{}
}

// edges returns the outgoing edges of n: implicit references plus explicit
// depends_on targets. Explicit depends_on entries targeting skipAddr are
// omitted (all of them, so a duplicated entry cannot justify itself).
func (n *node) edges(skipAddr string) []string {
	return n.edgesOver(n.implicitRefs(), skipAddr)
}

// passEdges returns the edges a path follows through n. A path may enter a module call, or one
// of its outputs, and leave through count, for_each, or depends_on: Terraform expands the call
// after those and evaluates everything inside after the expansion.
func (n *node) passEdges() []string {
	if n.Kind == kindModule {
		return n.edgesOver(n.Expansion, "")
	}
	return n.edges("")
}

func (n *node) edgesOver(refs map[string][]hcl.Range, skipAddr string) []string {
	if n.Overridden {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for addr := range refs {
		if !seen[addr] {
			seen[addr] = true
			out = append(out, addr)
		}
	}
	if n.DependsOn != nil {
		for _, e := range n.DependsOn.Entries {
			if e.Addr == "" || e.Addr == skipAddr || seen[e.Addr] {
				continue
			}
			seen[e.Addr] = true
			out = append(out, e.Addr)
		}
	}
	sort.Strings(out)
	return out
}

// implicitRefs returns the references that order the whole object behind their targets.
// A module call's references never stand in for depends_on on the call: inputs order only
// the child objects that read them, and even count and for_each, which order the whole
// call, leave the child's data sources free to read at plan time, which depends_on prevents.
func (n *node) implicitRefs() map[string][]hcl.Range {
	if n.Kind == kindModule {
		return nil
	}
	return n.Refs
}

// Marks on a reference to a single instance of an object: firstSuffix for [0], and
// instanceSuffix for any other key. resolveFirst replaces firstSuffix once every count is known.
const (
	firstSuffix    = "[0]"
	instanceSuffix = "[key]"
	// outputInfix separates a module call from the output in the address of a module output.
	outputInfix = ".output."
)

// pathTo returns the shortest dependency path from `from` to `target`,
// ignoring from's own explicit depends_on entries for `target`. The returned path starts
// with the first hop after `from` and ends with `target`. Nil if unreachable.
func (g *graph) pathTo(from *node, target string) []string {
	parent := map[string]string{}
	visited := map[string]bool{from.Addr: true}
	queue := []string{}
	for _, e := range from.edges(target) {
		if visited[e] {
			continue
		}
		visited[e] = true
		parent[e] = ""
		queue = append(queue, e)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == target {
			var path []string
			for p := cur; p != ""; p = parent[p] {
				path = append([]string{p}, path...)
			}
			return path
		}
		n, ok := g.Nodes[declaredBy(cur)]
		if !ok {
			continue // leaf: an object declared outside this module
		}
		for _, e := range n.passEdges() {
			if visited[e] {
				continue
			}
			visited[e] = true
			parent[e] = cur
			queue = append(queue, e)
		}
	}
	return nil
}

// declaredBy returns the address of the block or local behind an edge: the resource of an
// instance, or the call of a module output.
func declaredBy(addr string) string {
	if rest, ok := strings.CutPrefix(addr, "module."); ok {
		name, _, _ := strings.Cut(rest, ".")
		return "module." + name
	}
	return strings.TrimSuffix(addr, instanceSuffix)
}

// buildGraph parses every native-syntax file of the current module into a graph.
// JSON configuration files (.tf.json) are skipped.
func buildGraph(runner tflint.Runner) (*graph, error) {
	files, err := runner.GetFiles()
	if err != nil {
		return nil, err
	}
	g := &graph{Nodes: map[string]*node{}}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	overridden := map[string]bool{}
	locals := map[string]hclsyntax.Expression{}
	for _, name := range names {
		body, ok := files[name].Body.(*hclsyntax.Body)
		if !ok {
			if isOverrideFile(name) {
				g.JSONOverride = true
			}
			continue
		}
		override := isOverrideFile(name)
		add := func(n *node) {
			if override {
				overridden[n.Addr] = true
			}
			if _, exists := g.Nodes[n.Addr]; exists && override {
				return // keep the primary declaration; it is marked overridden below
			}
			g.Nodes[n.Addr] = n
		}
		for _, block := range body.Blocks {
			switch block.Type {
			case "resource", "data", "ephemeral":
				if len(block.Labels) != 2 {
					continue
				}
				addr := managedAddr(block.Labels[0], block.Labels[1])
				kind := kindResource
				if block.Type != "resource" {
					addr = block.Type + "." + block.Labels[0] + "." + block.Labels[1]
					kind = block.Type
				}
				add(newBlockNode(addr, kind, block))
			case "module":
				if len(block.Labels) != 1 {
					continue
				}
				add(newBlockNode("module."+block.Labels[0], kindModule, block))
			case "locals":
				for attrName, attr := range block.Body.Attributes {
					n := &node{Addr: "local." + attrName, Kind: kindLocal, Refs: map[string][]hcl.Range{}}
					addExprRefs(attr.Expr, n.Refs, nil)
					add(n)
					locals[n.Addr] = attr.Expr
				}
			}
		}
	}
	for addr := range overridden {
		if n, ok := g.Nodes[addr]; ok {
			n.Overridden = true
		}
		delete(locals, addr)
	}
	g.resolveFirst(locals)
	g.JSONOverride = g.JSONOverride || unseenConfig(runner)
	return g, nil
}

// resolveFirst turns every x.r[0] reference into a reference to the whole of x.r when x.r
// can have at most one instance, and into a plain instance reference otherwise.
func (g *graph) resolveFirst(locals map[string]hclsyntax.Expression) {
	proven := map[string]bool{}
	resolve := func(refs map[string][]hcl.Range) {
		for addr, ranges := range refs {
			whole, ok := strings.CutSuffix(addr, firstSuffix)
			if !ok {
				continue
			}
			to := whole + instanceSuffix
			if t := g.Nodes[whole]; t != nil && t.Block != nil && !t.Overridden {
				if count, ok := t.Block.Body.Attributes["count"]; ok && atMostOne(count.Expr, locals, proven) {
					to = whole
				}
			}
			delete(refs, addr)
			refs[to] = append(refs[to], ranges...)
			sortRanges(refs[to])
		}
	}
	for _, n := range g.Nodes {
		resolve(n.Refs)
		resolve(n.Expansion)
	}
}

// sortRanges orders ranges by position, so messages cite the first reference.
func sortRanges(ranges []hcl.Range) {
	sort.SliceStable(ranges, func(i, j int) bool {
		if ranges[i].Filename != ranges[j].Filename {
			return ranges[i].Filename < ranges[j].Filename
		}
		return ranges[i].Start.Byte < ranges[j].Start.Byte
	})
}

// atMostOne reports whether a count is provably 0 or 1: one of those literals, or a
// conditional whose branches both are, directly or through locals. proven caches the answer
// per local, so shared locals are followed once; a local is false while it is being followed,
// which ends cycles.
func atMostOne(expr hclsyntax.Expression, locals map[string]hclsyntax.Expression, proven map[string]bool) bool {
	switch e := unparen(expr).(type) {
	case *hclsyntax.LiteralValueExpr:
		if e.Val.Type() != cty.Number || !e.Val.IsKnown() || e.Val.IsNull() {
			return false
		}
		f, _ := e.Val.AsBigFloat().Float64()
		return f == 0 || f == 1
	case *hclsyntax.ConditionalExpr:
		return atMostOne(e.TrueResult, locals, proven) && atMostOne(e.FalseResult, locals, proven)
	case *hclsyntax.ScopeTraversalExpr:
		if e.Traversal.RootName() != "local" || len(e.Traversal) != 2 {
			return false
		}
		key := referenceAddr(e.Traversal)
		le, ok := locals[key]
		if !ok {
			return false
		}
		if done, ok := proven[key]; ok {
			return done
		}
		proven[key] = false
		proven[key] = atMostOne(le, locals, proven)
		return proven[key]
	}
	return false
}

// Top-level arguments and blocks that are excluded from implicit references.
//
// provider/providers reference provider configurations, not objects.
// lifecycle, provisioner and connection are excluded conservatively: their
// dependency semantics vary by Terraform version, and omitting them can only
// produce false negatives.
var (
	ignoredTopAttrs = map[string]bool{"depends_on": true, "provider": true, "providers": true}
	// source and version of a module call name the module, not objects.
	ignoredModuleAttrs = map[string]bool{"source": true, "version": true}
	ignoredTopBlocks   = map[string]bool{"lifecycle": true, "provisioner": true, "connection": true}
)

func newBlockNode(addr, kind string, block *hclsyntax.Block) *node {
	n := &node{Addr: addr, Kind: kind, Block: block, Refs: map[string][]hcl.Range{}}
	if kind == kindModule {
		n.Expansion = map[string][]hcl.Range{}
	}
	for name, attr := range block.Body.Attributes {
		if kind == kindModule && (name == "count" || name == "for_each") {
			addExprRefs(attr.Expr, n.Expansion, nil)
		}
		if ignoredTopAttrs[name] || (kind == kindModule && ignoredModuleAttrs[name]) {
			continue
		}
		addExprRefs(attr.Expr, n.Refs, nil)
	}
	for _, child := range block.Body.Blocks {
		if ignoredTopBlocks[child.Type] {
			continue
		}
		addBodyRefs(&hclsyntax.Body{Blocks: hclsyntax.Blocks{child}, SrcRange: child.Range()}, n.Refs, nil)
	}
	if attr, ok := block.Body.Attributes["depends_on"]; ok {
		n.DependsOn = parseDependsOn(attr)
	}
	return n
}

// addBodyRefs adds the references of every expression in body. Names a dynamic block
// binds as its iterator are not references inside its content.
func addBodyRefs(body *hclsyntax.Body, refs map[string][]hcl.Range, shadow map[string]bool) {
	for _, attr := range body.Attributes {
		addExprRefs(attr.Expr, refs, shadow)
	}
	for _, child := range body.Blocks {
		if child.Type != "dynamic" || len(child.Labels) != 1 {
			addBodyRefs(child.Body, refs, shadow)
			continue
		}
		iter := child.Labels[0]
		if it, ok := child.Body.Attributes["iterator"]; ok {
			if trav, diags := hcl.AbsTraversalForExpr(it.Expr); !diags.HasErrors() && len(trav) == 1 {
				iter = trav.RootName()
			}
		}
		inner := copySet(shadow)
		inner[iter] = true
		for name, attr := range child.Body.Attributes {
			switch name {
			case "for_each":
				// Evaluated outside the iterator's scope.
				addExprRefs(attr.Expr, refs, shadow)
			case "iterator":
			default:
				addExprRefs(attr.Expr, refs, inner)
			}
		}
		for _, cb := range child.Body.Blocks {
			addBodyRefs(cb.Body, refs, inner)
		}
	}
}

func addExprRefs(expr hclsyntax.Expression, refs map[string][]hcl.Range, shadow map[string]bool) {
	for _, tr := range expr.Variables() {
		if shadow[tr.RootName()] {
			continue
		}
		if addr := referenceAddr(tr); addr != "" {
			addr += instanceMark(tr)
			refs[addr] = append(refs[addr], tr.SourceRange())
		}
	}
}

func parseDependsOn(attr *hclsyntax.Attribute) *dependsOn {
	d := &dependsOn{Attr: attr}
	tuple, ok := attr.Expr.(*hclsyntax.TupleConsExpr)
	if !ok {
		return d
	}
	for _, elem := range tuple.Exprs {
		entry := dependsOnEntry{Range: elem.Range()}
		if st, ok := elem.(*hclsyntax.ScopeTraversalExpr); ok {
			if hasIndex(st.Traversal) {
				entry.Key = traversalKey(st.Traversal)
			} else {
				entry.Addr = dependsOnAddr(st.Traversal)
				entry.Key = entry.Addr
			}
		}
		d.Entries = append(d.Entries, entry)
	}
	return d
}

// instanceMark returns the suffix for a reference that selects one instance of a resource,
// data source, or ephemeral resource (x.r[0].id), or "" for a reference to the whole object.
func instanceMark(tr hcl.Traversal) string {
	pos := 2 // TYPE.NAME[key]
	switch tr.RootName() {
	case "data", "ephemeral", "resource":
		pos = 3 // data.TYPE.NAME[key]
	case "local", "module", "var", "count", "each", "self", "path", "terraform":
		return ""
	}
	if len(tr) <= pos {
		return ""
	}
	idx, ok := tr[pos].(hcl.TraverseIndex)
	if !ok {
		return ""
	}
	if isZero(idx.Key) {
		return firstSuffix
	}
	return instanceSuffix
}

// isZero reports whether an instance key is the number 0.
func isZero(key cty.Value) bool {
	return key.Type() == cty.Number && key.IsKnown() && !key.IsNull() && key.AsBigFloat().Sign() == 0
}

// traversalKey renders a traversal, keys included, for duplicate detection.
func traversalKey(tr hcl.Traversal) string {
	var sb strings.Builder
	switch tr.RootName() {
	case "resource", "data", "ephemeral", "module", "local", "var":
	default:
		// TYPE.NAME is the short form of resource.TYPE.NAME; spell managed resources in
		// full so resource.module.x[0] and module.x[0] stay distinct.
		sb.WriteString("resource.")
	}
	for _, step := range tr {
		switch s := step.(type) {
		case hcl.TraverseRoot:
			sb.WriteString(s.Name)
		case hcl.TraverseAttr:
			sb.WriteString("." + s.Name)
		case hcl.TraverseIndex:
			sb.WriteString("[" + s.Key.GoString() + "]")
		}
	}
	return sb.String()
}

// reservedRoots are reference roots that are not resource types; a managed resource whose
// type has one of these names can only be referenced as resource.TYPE.NAME.
var reservedRoots = map[string]bool{
	"module": true, "data": true, "ephemeral": true, "local": true, "var": true, "count": true,
	"each": true, "self": true, "path": true, "terraform": true, "resource": true,
}

// managedAddr returns the graph address of a managed resource, keeping the resource. prefix
// when the type name would otherwise read as another kind of address (resource.module.x vs
// module.x).
func managedAddr(typ, name string) string {
	if reservedRoots[typ] {
		return "resource." + typ + "." + name
	}
	return typ + "." + name
}

// hasIndex reports whether a traversal selects an instance ([0], ["key"]).
func hasIndex(tr hcl.Traversal) bool {
	for _, step := range tr {
		if _, ok := step.(hcl.TraverseIndex); ok {
			return true
		}
	}
	return false
}

// unseenConfig reports whether the module folder may hold configuration TFLint does not pass
// to plugins: any OpenTofu .tofu or .tofu.json file (OpenTofu loads it instead of a .tf file
// with the same stem) or a JSON override file. It fails closed: an unreadable folder counts.
func unseenConfig(runner tflint.Runner) bool {
	return folderHas(runner, func(name string) bool {
		return strings.HasSuffix(name, ".tofu") || strings.HasSuffix(name, ".tofu.json") ||
			(strings.HasSuffix(name, ".tf.json") && isOverrideFile(name))
	})
}

// hasTofuFiles reports whether the module folder holds OpenTofu files, which TFLint does not
// pass to plugins, or cannot be listed.
func hasTofuFiles(runner tflint.Runner) bool {
	return folderHas(runner, func(name string) bool {
		return strings.HasSuffix(name, ".tofu") || strings.HasSuffix(name, ".tofu.json")
	})
}

// folderHas reports whether the module folder holds a visible file matching match. It fails
// closed: an unreadable folder counts.
func folderHas(runner tflint.Runner, match func(string) bool) bool {
	dir, err := moduleFolder(runner)
	if err != nil {
		return true
	}
	entries, err := readDir(dir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue // Terraform and OpenTofu ignore folders and hidden files
		}
		if match(name) {
			return true
		}
	}
	return false
}

// isOverrideFile reports whether Terraform treats a file as an override file.
func isOverrideFile(name string) bool {
	base := filepath.Base(name)
	for _, ext := range []string{".tf", ".tf.json", ".tofu", ".tofu.json"} {
		if stem, ok := strings.CutSuffix(base, ext); ok {
			return stem == "override" || strings.HasSuffix(stem, "_override")
		}
	}
	return false
}

// attrNames returns the leading attribute-name steps of a relative traversal.
func attrNames(tr hcl.Traversal) []string {
	var out []string
	for _, step := range tr {
		a, ok := step.(hcl.TraverseAttr)
		if !ok {
			break
		}
		out = append(out, a.Name)
	}
	return out
}

// referenceAddr maps an expression reference to the graph address it depends on.
//
// References to module outputs map to "module.NAME.output.OUTPUT" (or
// "module.NAME.output.*" for the whole object) rather than "module.NAME":
// since Terraform 0.13 a reference to a module output only waits for that
// output's own dependencies, whereas depends_on = [module.NAME] waits for
// every object in the module.
func referenceAddr(tr hcl.Traversal) string {
	if len(tr) == 0 {
		return ""
	}
	root := tr.RootName()
	names := attrNames(tr[1:])
	switch root {
	case "count", "each", "self", "path", "terraform", "var":
		// var.* are module inputs: leaves with no in-module dependencies.
		return ""
	case "local":
		if len(names) >= 1 {
			return "local." + names[0]
		}
	case "module":
		if len(names) >= 2 {
			return "module." + names[0] + outputInfix + names[1]
		}
		if len(names) == 1 {
			return "module." + names[0] + outputInfix + "*"
		}
	case "data", "ephemeral":
		if len(names) >= 2 {
			return root + "." + names[0] + "." + names[1]
		}
	case "resource":
		// resource.TYPE.NAME is the explicit form of TYPE.NAME.
		if len(names) >= 2 {
			return managedAddr(names[0], names[1])
		}
	default:
		if len(names) >= 1 {
			return root + "." + names[0]
		}
	}
	return ""
}

// dependsOnAddr maps a depends_on element to the address it targets.
func dependsOnAddr(tr hcl.Traversal) string {
	if len(tr) == 0 {
		return ""
	}
	root := tr.RootName()
	names := attrNames(tr[1:])
	switch root {
	case "module":
		if len(names) >= 2 {
			// One output waits only for what that output needs, not for the whole module.
			return "module." + names[0] + outputInfix + names[1]
		}
		if len(names) == 1 {
			return "module." + names[0]
		}
	case "data", "ephemeral":
		if len(names) >= 2 {
			return root + "." + names[0] + "." + names[1]
		}
	case "resource":
		if len(names) >= 2 {
			return managedAddr(names[0], names[1])
		}
	case "count", "each", "self", "path", "terraform", "var", "local":
		return ""
	default:
		if len(names) >= 1 {
			return root + "." + names[0]
		}
	}
	return ""
}

// formatPath renders a dependency path for messages.
func formatPath(path []string) string {
	return strings.Join(path, " -> ")
}
