package rules

import (
	"fmt"
	"strings"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
	"github.com/zclconf/go-cty/cty"
)

// Rules for every module about secrets, repeatable plans, and escape hatches.

// SecretVariableNotSensitiveRule reports variables whose name says they carry a secret but
// that are neither sensitive nor ephemeral.
type SecretVariableNotSensitiveRule struct{ base }

// NewSecretVariableNotSensitiveRule returns the rule.
func NewSecretVariableNotSensitiveRule() *SecretVariableNotSensitiveRule {
	return &SecretVariableNotSensitiveRule{base{name: "secret_variable_not_sensitive", severity: tflint.ERROR}}
}

// secretNames are the last words of a variable name that say its value is a secret. A name
// that goes on (secret_name, token_ttl) describes something else.
var secretNames = []string{"password", "passwd", "passphrase", "secret", "token", "private_key", "secret_key", "api_key",
	"secret_access_key", "client_secret", "connection_string"}

func namesSecret(name string) bool {
	name = strings.ToLower(name)
	for _, s := range secretNames {
		if name == s || strings.HasSuffix(name, "_"+s) {
			return true
		}
	}
	return false
}

// notSecret are the names of paging markers and switches, which hold no secret.
func (m *Module) notSecret(b *Block) bool {
	name := strings.ToLower(b.Labels[0])
	for _, s := range []string{"pagination_token", "page_token", "next_token", "continuation_token"} {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	if b.Attr("type") != nil {
		return false
	}
	for _, p := range []string{"create_", "enable_", "use_"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	d := b.Attr("default")
	if d == nil {
		return false
	}
	// An untyped variable has the type of its default.
	v, ok := m.constant(d.Expr)
	if !ok || v.null() {
		return false
	}
	_, isString := v.string()
	return !isString
}

// Check runs the rule.
func (r *SecretVariableNotSensitiveRule) Check(runner tflint.Runner) error {
	return r.checkMissing(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			if b.Type != "variable" || len(b.Labels) != 1 || !namesSecret(b.Labels[0]) || m.notSecret(b) {
				continue
			}
			if t := exprSource(b, "type"); t != "" && t != "string" {
				continue
			}
			if !m.isUnset(b.Attr("sensitive")) || !m.isUnset(b.Attr("ephemeral")) {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("variable %q names a secret but is not marked, so plans print it; "+
				"set sensitive = true, and ephemeral = true when only write-only arguments or providers use it",
				b.Labels[0]), b.Def); err != nil {
				return err
			}
		}
		return nil
	})
}

// SecretDataSourceRule reports data sources that read a secret, because Terraform stores what
// a data source reads in state.
type SecretDataSourceRule struct{ base }

// NewSecretDataSourceRule returns the rule.
func NewSecretDataSourceRule() *SecretDataSourceRule {
	return &SecretDataSourceRule{base{name: "secret_data_source", severity: tflint.ERROR}}
}

// secretDataSources are data sources that return a secret value and have an ephemeral
// resource of the same type.
var secretDataSources = map[string]bool{
	"aws_secretsmanager_secret_version":    true,
	"aws_secretsmanager_random_password":   true,
	"aws_eks_cluster_auth":                 true,
	"aws_ssm_parameter":                    true, // only with with_decryption = true
	"azurerm_key_vault_secret":             true,
	"google_secret_manager_secret_version": true,
	"google_service_account_access_token":  true,
	"google_service_account_id_token":      true,
	"vault_kv_secret_v2":                   true,
}

// Check runs the rule.
func (r *SecretDataSourceRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.WithChecks() {
			if b.Type != "data" || len(b.Labels) != 2 || !secretDataSources[b.Labels[0]] {
				continue
			}
			// Most SSM parameters are plain configuration, so report only a stated decryption.
			if b.Labels[0] == "aws_ssm_parameter" && exprSource(b, "with_decryption") != "true" {
				continue
			}
			if name := b.Attr("name"); b.Labels[0] == "aws_ssm_parameter" && name != nil {
				if strings.HasPrefix(m.literalPrefix(name.Expr), "/aws/service/") {
					continue // published by AWS
				}
			}
			if a := b.Attr("fetch_secret_data"); a != nil && m.isUnset(a) {
				continue // Google: reads the version's metadata only
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("data.%s.%s stores the secret it reads in state; read it with "+
				"ephemeral %q and pass it to a write-only argument or a provider", b.Labels[0], b.Labels[1], b.Labels[0]),
				b.Def); err != nil {
				return err
			}
		}
		return nil
	})
}

// ProvisionerRule reports provisioner blocks.
type ProvisionerRule struct{ base }

// NewProvisionerRule returns the rule.
func NewProvisionerRule() *ProvisionerRule {
	return &ProvisionerRule{base{name: "provisioner", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *ProvisionerRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			if b.Type != "resource" {
				continue
			}
			for _, nb := range b.Body.Blocks {
				if nb.Type != "provisioner" {
					continue
				}
				if err := runner.EmitIssue(r, fmt.Sprintf("%s runs a provisioner, whose effects never show in a plan or "+
					"in state; use a provider resource, user data, or a step outside Terraform", b.Address()),
					nb.DefRange()); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// NullResourceRule reports null_resource and null_data_source.
type NullResourceRule struct{ base }

// NewNullResourceRule returns the rule.
func NewNullResourceRule() *NullResourceRule {
	return &NullResourceRule{base{name: "null_resource", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *NullResourceRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.WithChecks() {
			if len(b.Labels) != 2 {
				continue
			}
			var fix string
			switch {
			case b.Type == "resource" && b.Labels[0] == "null_resource":
				fix = "use the built-in terraform_data resource"
			case b.Type == "data" && b.Labels[0] == "null_data_source":
				fix = "use a local"
			default:
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("%s needs the null provider for something Terraform does itself; %s",
				b.Address(), fix), b.Def); err != nil {
				return err
			}
		}
		return nil
	})
}

// IgnoreChangesAllRule reports lifecycle { ignore_changes = all }.
type IgnoreChangesAllRule struct{ base }

// NewIgnoreChangesAllRule returns the rule.
func NewIgnoreChangesAllRule() *IgnoreChangesAllRule {
	return &IgnoreChangesAllRule{base{name: "ignore_changes_all", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *IgnoreChangesAllRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			if b.Type != "resource" {
				continue
			}
			for _, nb := range b.Body.Blocks {
				a := nb.Body.Attributes["ignore_changes"]
				if nb.Type != "lifecycle" || a == nil || hcl.ExprAsKeyword(a.Expr) != "all" {
					continue
				}
				if err := runner.EmitIssue(r, fmt.Sprintf("%s ignores every change, so edits to its configuration are never "+
					"applied; list only the arguments another system manages", b.Address()),
					a.SrcRange); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// NondeterministicFunctionRule reports functions that return a new value on every plan.
type NondeterministicFunctionRule struct{ base }

// NewNondeterministicFunctionRule returns the rule.
func NewNondeterministicFunctionRule() *NondeterministicFunctionRule {
	return &NondeterministicFunctionRule{base{name: "nondeterministic_function", severity: tflint.ERROR}}
}

var nondeterministic = map[string]bool{"timestamp": true, "plantimestamp": true, "uuid": true, "bcrypt": true}

// runTriggers are the arguments that rerun something when they change, so a new value on
// every run may be the purpose.
var runTriggers = map[string]string{"terraform_data": "triggers_replace", "null_resource": "triggers"}

// Check runs the rule.
func (r *NondeterministicFunctionRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		reported := map[hcl.Range]bool{}
		for _, b := range m.Blocks {
			if (b.Type != "resource" && b.Type != "module") || len(b.Labels) == 0 || m.noInstances(b) {
				continue
			}
			// Arguments Terraform reads itself are not part of the object.
			skip := map[string]bool{"lifecycle": true, "provisioner": true, "connection": true, "count": true, "for_each": true}
			if trigger := runTriggers[b.Labels[0]]; b.Type == "resource" && trigger != "" {
				skip[trigger] = true
				skip["store"] = m.storeIsVersioned(b)
			}
			ignored, all := ignoredChanges(b)
			if all {
				continue
			}
			w := &volatileWalk{m: m, ignored: ignored, seen: map[string]bool{}, active: map[string]bool{}}
			w.body(b.Body, nil, skip)
			for _, c := range w.found {
				if reported[c.Range()] {
					continue
				}
				reported[c.Range()] = true
				if err := runner.EmitIssue(r, fmt.Sprintf("%s() returns a new value on every run, so %s changes in every "+
					"plan; use time_static, random_uuid, or a value passed in", c.Name, b.Address()), c.Range()); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// storeIsVersioned reports whether a terraform_data store block sets a version, without which
// every change of its input counts.
func (m *Module) storeIsVersioned(b *Block) bool {
	for _, nb := range b.Body.Blocks {
		if a := nb.Body.Attributes["version"]; nb.Type == "store" && a != nil {
			v, ok := m.constant(a.Expr)
			return !ok || !v.null()
		}
	}
	return false
}

// ignoredChanges returns the paths in a resource's lifecycle.ignore_changes, without list
// numbers, and whether it is "all".
func ignoredChanges(b *Block) ([][]string, bool) {
	var out [][]string
	for _, nb := range b.Body.Blocks {
		a := nb.Body.Attributes["ignore_changes"]
		if nb.Type != "lifecycle" || a == nil {
			continue
		}
		if hcl.ExprAsKeyword(a.Expr) == "all" {
			return nil, true
		}
		exprs, _ := hcl.ExprList(a.Expr)
		for _, e := range exprs {
			tr, diags := hcl.RelTraversalForExpr(e)
			if diags.HasErrors() {
				// The deprecated quoted form.
				x, isNative := e.(hclsyntax.Expression)
				s, ok := stringValue(x)
				if !isNative || !ok {
					continue
				}
				if tr, diags = hclsyntax.ParseTraversalAbs([]byte(s), "", hcl.InitialPos); diags.HasErrors() {
					continue
				}
			}
			var path []string
			for _, step := range steps(tr) {
				if !strings.HasPrefix(step, "#") {
					path = append(path, step)
				}
			}
			if len(path) > 0 {
				out = append(out, path)
			}
		}
	}
	return out, false
}

// ExternalDataSourceRule reports data "external".
type ExternalDataSourceRule struct{ base }

// NewExternalDataSourceRule returns the rule.
func NewExternalDataSourceRule() *ExternalDataSourceRule {
	return &ExternalDataSourceRule{base{name: "external_data_source", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *ExternalDataSourceRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.WithChecks() {
			if b.Type != "data" || len(b.Labels) != 2 || b.Labels[0] != "external" {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("%s runs a local program during planning, which is slow, depends on "+
				"the machine, and happens before anyone reviews the plan; use a provider data source or pass the value in",
				b.Address()), b.Def); err != nil {
				return err
			}
		}
		return nil
	})
}

// VariableTypeAnyRule reports variable types that contain any.
type VariableTypeAnyRule struct{ base }

// NewVariableTypeAnyRule returns the rule.
func NewVariableTypeAnyRule() *VariableTypeAnyRule {
	return &VariableTypeAnyRule{base{name: "variable_type_any", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *VariableTypeAnyRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			a := b.Attr("type")
			if b.Type != "variable" || len(b.Labels) != 1 || a == nil || !readsAny(a.Expr, "any") {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("variable %q has a type with any, so a wrong value fails deep inside "+
				"the module instead of at the call; spell the type out, with optional() for attributes callers may omit",
				b.Labels[0]), a.SrcRange); err != nil {
				return err
			}
		}
		return nil
	})
}

// ForEachUnknownKeyRule reports for_each keys taken from an attribute that is unknown until
// its resource exists.
type ForEachUnknownKeyRule struct{ base }

// NewForEachUnknownKeyRule returns the rule.
func NewForEachUnknownKeyRule() *ForEachUnknownKeyRule {
	return &ForEachUnknownKeyRule{base{name: "for_each_unknown_key", severity: tflint.ERROR}}
}

// computedAttrs are attributes a provider assigns, so they are unknown until apply.
var computedAttrs = map[string]bool{"id": true, "arn": true}

// Check runs the rule.
func (r *ForEachUnknownKeyRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			a := b.Attr("for_each")
			if a == nil || !gatedKinds[b.Type] {
				continue
			}
			addr := m.unknownKey(a.Expr)
			if addr == "" {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("for_each keys come from %s, which is unknown until apply, so the "+
				"first plan fails; key a map by a name from configuration and keep the attribute as the value", addr),
				a.SrcRange); err != nil {
				return err
			}
		}
		return nil
	})
}

// unknownKey returns the computed attribute that a for_each value's keys come from, or "".
func (m *Module) unknownKey(expr hclsyntax.Expression) string {
	switch e := unparen(expr).(type) {
	case *hclsyntax.ConditionalExpr:
		for _, x := range m.live(e) {
			if a := m.unknownKey(x); a != "" {
				return a
			}
		}
	case *hclsyntax.FunctionCallExpr:
		switch e.Name {
		case "toset":
			if len(e.Args) == 1 {
				return m.unknownElement(e.Args[0])
			}
		case "merge", "tomap":
			for _, arg := range e.Args {
				if a := m.unknownKey(arg); a != "" {
					return a
				}
			}
		case "zipmap":
			if len(e.Args) == 2 {
				return m.unknownElement(e.Args[0])
			}
		}
	case *hclsyntax.ObjectConsExpr:
		for _, item := range e.Items {
			key := item.KeyExpr
			if k, ok := key.(*hclsyntax.ObjectConsKeyExpr); ok {
				if !k.ForceNonLiteral && hcl.ExprAsKeyword(k.Wrapped) != "" {
					continue
				}
				key = k.Wrapped
			}
			if a := m.computed(key, "", ""); a != "" {
				return a
			}
		}
	case *hclsyntax.ForExpr:
		if e.KeyExpr != nil && !m.neverRuns(e) {
			return m.computed(e.KeyExpr, e.ValVar, m.collection(e.CollExpr))
		}
	case *hclsyntax.ScopeTraversalExpr:
		if key, le, ok := m.localTarget(e); ok {
			cached := "key " + key
			if done, ok := m.unknown[cached]; ok {
				return done
			}
			m.unknown[cached] = "" // ends cycles
			m.unknown[cached] = m.unknownKey(le)
			return m.unknown[cached]
		}
	}
	return ""
}

// unknownElement returns the computed attribute an element of a list or set comes from, or "".
func (m *Module) unknownElement(expr hclsyntax.Expression) string {
	switch e := unparen(expr).(type) {
	case *hclsyntax.TupleConsExpr:
		for _, x := range e.Exprs {
			if a := m.computed(x, "", ""); a != "" {
				return a
			}
		}
	case *hclsyntax.SplatExpr:
		src := m.collection(e.Source)
		each, ok := e.Each.(*hclsyntax.RelativeTraversalExpr)
		if src == "" || !ok || len(each.Traversal) != 1 {
			return ""
		}
		if s, ok := each.Traversal[0].(hcl.TraverseAttr); ok && m.isComputed(src, s.Name) {
			return src + "." + s.Name
		}
	case *hclsyntax.ForExpr:
		if e.KeyExpr == nil && !m.neverRuns(e) {
			return m.computed(e.ValExpr, e.ValVar, m.collection(e.CollExpr))
		}
	case *hclsyntax.ConditionalExpr:
		for _, x := range m.live(e) {
			if a := m.unknownElement(x); a != "" {
				return a
			}
		}
	case *hclsyntax.FunctionCallExpr:
		switch e.Name {
		case "toset", "tolist", "concat", "compact", "distinct", "flatten", "sort", "setunion":
			for _, arg := range e.Args {
				if a := m.unknownElement(arg); a != "" {
					return a
				}
			}
		}
	case *hclsyntax.ScopeTraversalExpr:
		if key, le, ok := m.localTarget(e); ok {
			cached := "element " + key
			if done, ok := m.unknown[cached]; ok {
				return done
			}
			m.unknown[cached] = "" // ends cycles
			m.unknown[cached] = m.unknownElement(le)
			return m.unknown[cached]
		}
	}
	return ""
}

// collection returns the address of the managed resource that expr names as a whole, or "".
func (m *Module) collection(expr hclsyntax.Expression) string {
	t, ok := unparen(expr).(*hclsyntax.ScopeTraversalExpr)
	if !ok {
		return ""
	}
	addr, inst, rest, ok := objectRef(t.Traversal)
	if !ok || inst != wholeObject || len(rest) != 0 || !m.isResource(addr) {
		return ""
	}
	return addr
}

// computed returns "<resource>.<attribute>" when expr is a computed attribute of a managed
// resource in this module, or of the for expression variable elem that iterates over one.
// A string template with such a part is just as unknown.
func (m *Module) computed(expr hclsyntax.Expression, elem, collection string) string {
	switch e := unparen(expr).(type) {
	case *hclsyntax.TemplateExpr:
		for _, p := range e.Parts {
			if a := m.computed(p, elem, collection); a != "" {
				return a
			}
		}
	case *hclsyntax.TemplateWrapExpr:
		return m.computed(e.Wrapped, elem, collection)
	case *hclsyntax.ScopeTraversalExpr:
		tr := e.Traversal
		if elem != "" && tr.RootName() == elem {
			if len(tr) == 2 && collection != "" {
				if s, ok := tr[1].(hcl.TraverseAttr); ok && m.isComputed(collection, s.Name) {
					return collection + "." + s.Name
				}
			}
			return ""
		}
		if key, le, ok := m.localTarget(e); ok {
			cached := "value " + key
			if done, ok := m.unknown[cached]; ok {
				return done
			}
			m.unknown[cached] = "" // ends cycles
			m.unknown[cached] = m.computed(le, "", "")
			return m.unknown[cached]
		}
		addr, _, rest, ok := objectRef(tr)
		if !ok || len(rest) != 1 || !m.isResource(addr) {
			return ""
		}
		if s, ok := rest[0].(hcl.TraverseAttr); ok && m.isComputed(addr, s.Name) {
			return addr + "." + s.Name
		}
	}
	return ""
}

// isComputed reports whether the provider assigns an attribute of a resource: it is an id or
// arn that the configuration does not set.
func (m *Module) isComputed(addr, name string) bool {
	b := m.block(addr)
	return computedAttrs[name] && b != nil && b.Attr(name) == nil && !m.noInstances(b)
}

func (m *Module) isResource(addr string) bool {
	b := m.block(addr)
	return b != nil && b.Type == "resource"
}

// OutputUnguardedIndexRule reports outputs that read [0] of an object whose count may be 0.
type OutputUnguardedIndexRule struct{ base }

// NewOutputUnguardedIndexRule returns the rule.
func NewOutputUnguardedIndexRule() *OutputUnguardedIndexRule {
	return &OutputUnguardedIndexRule{base{name: "output_unguarded_index", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *OutputUnguardedIndexRule) Check(runner tflint.Runner) error {
	return r.checkModule(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			a := b.Attr("value")
			if b.Type != "output" || len(b.Labels) != 1 || a == nil {
				continue
			}
			w := &indexWalker{m: m, always: map[hclsyntax.Expression]bool{}}
			_ = hclsyntax.Walk(a.Expr, w)
			if w.addr == "" {
				continue
			}
			if err := runner.EmitIssue(r, fmt.Sprintf("output %q fails when %s has no instances; use try(%s[0].<attribute>, null)",
				b.Labels[0], w.addr, w.addr), w.rng); err != nil {
				return err
			}
		}
		return nil
	})
}

// indexWalker finds the first [0] reference to a switchable object that nothing may guard.
type indexWalker struct {
	m      *Module
	guards int
	addr   string
	rng    hcl.Range
	// always are parts of a guard that run whatever it decides: a conditional's condition and
	// the collection of a for expression.
	always map[hclsyntax.Expression]bool
	// loops holds what each enclosing for expression's collection refers to.
	loops []map[string]bool
}

// isGuard reports whether an expression may handle a missing instance in it: try() and
// can(), the branches of a conditional, the right side of && and ||, which may not run, and
// a for expression that has a filter or runs over objects of the module, which may have no
// elements to run for.
func (w *indexWalker) isGuard(n hclsyntax.Node) bool {
	switch e := n.(type) {
	case *hclsyntax.ConditionalExpr:
		return true
	case *hclsyntax.FunctionCallExpr:
		return e.Name == "try" || e.Name == "can"
	case *hclsyntax.BinaryOpExpr:
		return e.Op == hclsyntax.OpLogicalAnd || e.Op == hclsyntax.OpLogicalOr
	case *hclsyntax.ForExpr:
		if e.CondExpr != nil {
			return true
		}
		for ref := range w.m.Closure(e.CollExpr) {
			if w.m.block(ref) != nil {
				return true
			}
		}
	}
	return false
}

// Enter implements hclsyntax.Walker.
func (w *indexWalker) Enter(n hclsyntax.Node) hcl.Diagnostics {
	if x, ok := n.(hclsyntax.Expression); ok && w.always[x] {
		w.guards--
	}
	if w.isGuard(n) {
		w.guards++
	}
	switch e := n.(type) {
	case *hclsyntax.ConditionalExpr:
		w.always[e.Condition] = true
	case *hclsyntax.ForExpr:
		w.loops = append(w.loops, w.m.Closure(e.CollExpr))
		if w.isGuard(e) {
			w.always[e.CollExpr] = true
		}
	}
	t, ok := n.(*hclsyntax.ScopeTraversalExpr)
	if !ok || w.guards > 0 || w.addr != "" {
		return nil
	}
	addr, inst, _, ok := objectRef(t.Traversal)
	if !ok || inst != firstInstance {
		return nil
	}
	b := w.m.block(addr)
	if b == nil || !w.m.maybeZero(b.Attr("count")) {
		return nil
	}
	// A loop over what the count depends on may run only when the instance exists.
	for ref := range w.m.Closure(b.Attr("count").Expr) {
		for _, over := range w.loops {
			if over[ref] {
				return nil
			}
		}
	}
	w.addr, w.rng = addr, t.SrcRange
	return nil
}

// Exit implements hclsyntax.Walker.
func (w *indexWalker) Exit(n hclsyntax.Node) hcl.Diagnostics {
	if _, ok := n.(*hclsyntax.ForExpr); ok {
		w.loops = w.loops[:len(w.loops)-1]
	}
	if w.isGuard(n) {
		w.guards--
	}
	if x, ok := n.(hclsyntax.Expression); ok && w.always[x] {
		w.guards++
	}
	return nil
}

// maybeZero reports whether a count is a conditional with an empty branch, directly or
// through locals.
func (m *Module) maybeZero(count *hclsyntax.Attribute) bool {
	if count == nil {
		return false
	}
	expr := count.Expr
	for seen := map[string]bool{}; ; {
		key, le, ok := m.localTarget(expr)
		if !ok || seen[key] {
			break
		}
		seen[key] = true
		expr = le
	}
	c, ok := unparen(expr).(*hclsyntax.ConditionalExpr)
	if !ok {
		return false
	}
	for _, x := range m.live(c) {
		if m.emptyValue(x, nil) {
			return true
		}
	}
	return false
}

// stringValue returns the value of a constant string expression.
func stringValue(expr hclsyntax.Expression) (string, bool) {
	if expr == nil || len(expr.Variables()) > 0 {
		return "", false
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() || v.Type() != cty.String || !v.IsKnown() || v.IsNull() {
		return "", false
	}
	return v.AsString(), true
}
