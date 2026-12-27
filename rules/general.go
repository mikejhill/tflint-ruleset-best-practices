package rules

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
	"github.com/zclconf/go-cty/cty"
)

// NameRepeatsTypeRule reports block names that repeat their type.
type NameRepeatsTypeRule struct{ base }

// NewNameRepeatsTypeRule returns the rule.
func NewNameRepeatsTypeRule() *NameRepeatsTypeRule {
	return &NameRepeatsTypeRule{base{name: "name_repeats_type", severity: tflint.ERROR}}
}

var kindSuffixes = map[string][]string{"variable": {"_var", "_variable"}, "output": {"_output", "_out"}}

func singular(w string) string {
	if len(w) > 4 && strings.HasSuffix(w, "ies") {
		return w[:len(w)-3] + "y"
	}
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
		return w[:len(w)-1]
	}
	return w
}

// repeatedWords returns the words of a block's name that repeat its type, or nil.
func repeatedWords(kind string, labels []string) []string {
	if len(labels) == 0 {
		return nil
	}
	name := strings.ToLower(labels[len(labels)-1])
	words := map[string]bool{}
	switch kind {
	case "resource", "data", "ephemeral":
		parts := strings.Split(strings.ToLower(labels[0]), "_")
		if len(parts) > 1 {
			// The first word is the provider name, which a role name may share.
			for _, p := range parts[1:] {
				if p != "" {
					words[singular(p)] = true
				}
			}
		}
	case "module":
		words["module"], words["mod"] = true, true
	}
	var hit []string
	seen := map[string]bool{}
	for _, w := range strings.Split(name, "_") {
		if words[singular(w)] && !seen[w] {
			hit = append(hit, w)
			seen[w] = true
		}
	}
	for _, s := range kindSuffixes[kind] {
		if strings.HasSuffix(name, s) {
			hit = append(hit, strings.TrimPrefix(s, "_"))
		}
	}
	return hit
}

// Check runs the rule.
func (r *NameRepeatsTypeRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.Blocks {
		hit := repeatedWords(b.Type, b.Labels)
		if len(hit) == 0 {
			continue
		}
		what := "block type " + b.Type
		if b.Type == "resource" || b.Type == "data" || b.Type == "ephemeral" {
			what = fmt.Sprintf("type %q", b.Labels[0])
		}
		msg := fmt.Sprintf("name %q repeats %s from its %s; name it for its role, or \"this\" when it is the only one",
			b.Labels[len(b.Labels)-1], strings.Join(hit, ", "), what)
		if err := runner.EmitIssue(r, msg, b.Def); err != nil {
			return err
		}
	}
	return nil
}

// CountFromLengthRule reports count derived from length(), which ties instance addresses to
// list positions.
type CountFromLengthRule struct{ base }

// NewCountFromLengthRule returns the rule.
func NewCountFromLengthRule() *CountFromLengthRule {
	return &CountFromLengthRule{base{name: "count_from_length", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *CountFromLengthRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.Blocks {
		a := b.Attr("count")
		if a == nil || !gatedKinds[b.Type] {
			continue
		}
		// Only a count whose value is length(...); length() inside a condition
		// (length(x) > 0 ? 1 : 0) is a toggle.
		if !countIsLength(a.Expr) {
			continue
		}
		if err := runner.EmitIssue(r, "count uses length(); use for_each over a map or set so instances keep "+
			"stable keys, or a bool toggle (cond ? 1 : 0)", a.SrcRange); err != nil {
			return err
		}
	}
	return nil
}

// countIsLength reports whether a count's value is computed from length(): directly, in
// arithmetic, as a function argument, or as a branch of a conditional. length() inside a
// condition or comparison only decides whether instances exist.
func countIsLength(expr hclsyntax.Expression) bool {
	switch e := unparen(expr).(type) {
	case *hclsyntax.FunctionCallExpr:
		switch e.Name {
		case "length":
			return !fixedLength(e)
		case "can", "signum":
			return false
		case "try", "coalesce":
			// The first argument that succeeds (try) or is not null (coalesce) is the value,
			// so arguments after one that always has a value are never used.
			for _, a := range e.Args {
				if countIsLength(a) {
					return true
				}
				if alwaysSet(a) {
					return false
				}
			}
			return false
		case "min":
			// min(1, length(x)) creates at most one instance: a toggle.
			for _, a := range e.Args {
				if v, d := a.Value(nil); !d.HasErrors() && v.Type() == cty.Number && v.IsKnown() && !v.IsNull() {
					if f, _ := v.AsBigFloat().Float64(); f <= 1 {
						return false
					}
				}
			}
		}
		for _, a := range e.Args {
			if countIsLength(a) {
				return true
			}
		}
	case *hclsyntax.ConditionalExpr:
		return countIsLength(e.TrueResult) || countIsLength(e.FalseResult)
	case *hclsyntax.BinaryOpExpr:
		switch e.Op {
		case hclsyntax.OpModulo:
			// length(x) % 2 creates at most one instance: a toggle. Terraform returns the
			// dividend for % 0.
			if v, d := e.RHS.Value(nil); !d.HasErrors() && v.Type() == cty.Number && v.IsKnown() && !v.IsNull() {
				if f := v.AsBigFloat(); f.Sign() != 0 && f.Cmp(big.NewFloat(-2)) >= 0 && f.Cmp(big.NewFloat(2)) <= 0 {
					return false
				}
			}
			return countIsLength(e.LHS) || countIsLength(e.RHS)
		case hclsyntax.OpAdd, hclsyntax.OpSubtract, hclsyntax.OpMultiply, hclsyntax.OpDivide:
			return countIsLength(e.LHS) || countIsLength(e.RHS)
		}
	}
	return false
}

// alwaysSet reports whether an argument of try() or coalesce() ends the search for a value: a
// number written out, or a plain variable or local. Those may be null in coalesce(), but the
// fallback is then a default size, not the usual one.
func alwaysSet(expr hclsyntax.Expression) bool {
	switch e := unparen(expr).(type) {
	case *hclsyntax.LiteralValueExpr:
		return !e.Val.IsNull()
	case *hclsyntax.ScopeTraversalExpr:
		root := e.Traversal.RootName()
		return len(e.Traversal) == 2 && (root == "var" || root == "local")
	}
	return false
}

// fixedLength reports whether a length() call measures a list written out in place, or a map
// whose keys are all constants (computed keys may collide). length(list...) passes the list's
// elements as arguments, so it measures something else.
func fixedLength(call *hclsyntax.FunctionCallExpr) bool {
	if len(call.Args) != 1 || call.ExpandFinal {
		return false
	}
	switch e := unparen(call.Args[0]).(type) {
	case *hclsyntax.TupleConsExpr:
		return true
	case *hclsyntax.ObjectConsExpr:
		for _, item := range e.Items {
			if v, diags := item.KeyExpr.Value(nil); diags.HasErrors() || !v.IsKnown() {
				return false
			}
		}
		return true
	}
	return false
}

// ---------------------------------------------------------------- hardcoded values

// scannedExprs returns the expressions a hardcoded-value rule reads: every argument of
// resources, data sources, ephemeral resources, module calls, providers, locals, and outputs,
// and variable defaults. Variable validations, import, moved, removed, and check blocks are
// left out: they describe values rather than configure them.
func scannedExprs(m *Module) []hclsyntax.Expression {
	var out []hclsyntax.Expression
	var walk func(body *hclsyntax.Body)
	walk = func(body *hclsyntax.Body) {
		for _, a := range sortedAttrs(body) {
			out = append(out, a.Expr)
		}
		for _, nb := range body.Blocks {
			walk(nb.Body)
		}
	}
	for _, b := range m.Blocks {
		switch b.Type {
		case "resource", "data", "ephemeral", "module", "provider", "locals", "output":
			walk(b.Body)
		case "variable":
			if a := b.Attr("default"); a != nil {
				out = append(out, a.Expr)
			}
		}
	}
	return out
}

// stringLiterals calls fn with the literal text of every string in expr. Interpolations in
// templates become "\x00", so a pattern can tell literal text from computed text.
func stringLiterals(expr hclsyntax.Expression, fn func(text string, rng hcl.Range)) {
	inTemplate := map[hclsyntax.Node]bool{}
	_ = hclsyntax.VisitAll(expr, func(n hclsyntax.Node) hcl.Diagnostics {
		switch e := n.(type) {
		case *hclsyntax.TemplateExpr:
			var sb strings.Builder
			for _, p := range e.Parts {
				lit, ok := p.(*hclsyntax.LiteralValueExpr)
				if ok && lit.Val.Type() == cty.String && lit.Val.IsKnown() && !lit.Val.IsNull() {
					sb.WriteString(lit.Val.AsString())
					inTemplate[p] = true
					continue
				}
				sb.WriteString("\x00")
			}
			fn(sb.String(), e.SrcRange)
		case *hclsyntax.LiteralValueExpr:
			if inTemplate[n] || e.Val.Type() != cty.String || !e.Val.IsKnown() || e.Val.IsNull() {
				return nil
			}
			fn(e.Val.AsString(), e.SrcRange)
		}
		return nil
	})
}

var (
	arnPartition = regexp.MustCompile(`(^|[^A-Za-z0-9])arn:(aws(-[a-z]+)*):`)
	arnAccount   = regexp.MustCompile(`(^|[^A-Za-z0-9])arn:[^:\s"]*:[^:\s"]*:[^:\s"]*:([0-9]{12}):`)
	amiID        = regexp.MustCompile(`^ami-([0-9a-f]{8}|[0-9a-f]{17})$`)
)

// HardcodedARNRule reports ARNs whose partition or account ID is written out.
type HardcodedARNRule struct{ base }

// NewHardcodedARNRule returns the rule.
func NewHardcodedARNRule() *HardcodedARNRule {
	return &HardcodedARNRule{base{name: "hardcoded_arn", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *HardcodedARNRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, e := range scannedExprs(m) {
		var emitErr error
		stringLiterals(e, func(text string, rng hcl.Range) {
			var what []string
			if p := arnPartition.FindStringSubmatch(text); p != nil {
				what = append(what, fmt.Sprintf("partition %q", p[2]))
			}
			if a := arnAccount.FindStringSubmatch(text); a != nil {
				what = append(what, fmt.Sprintf("account ID %s", a[2]))
			}
			if len(what) == 0 || emitErr != nil {
				return
			}
			emitErr = runner.EmitIssue(r, "ARN hardcodes "+strings.Join(what, " and ")+"; reference the object's arn "+
				"attribute, or build it from data.aws_partition and data.aws_caller_identity (or a variable)", rng)
		})
		if emitErr != nil {
			return emitErr
		}
	}
	return nil
}

// HardcodedAMIRule reports literal AMI IDs, which differ per region and go stale.
type HardcodedAMIRule struct{ base }

// NewHardcodedAMIRule returns the rule.
func NewHardcodedAMIRule() *HardcodedAMIRule {
	return &HardcodedAMIRule{base{name: "hardcoded_ami_id", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *HardcodedAMIRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, e := range scannedExprs(m) {
		var emitErr error
		stringLiterals(e, func(text string, rng hcl.Range) {
			if emitErr != nil || !amiID.MatchString(text) {
				return
			}
			emitErr = runner.EmitIssue(r, fmt.Sprintf("AMI ID %q is hardcoded; look it up with data.aws_ami or an SSM "+
				"parameter, or take it as a variable", text), rng)
		})
		if emitErr != nil {
			return emitErr
		}
	}
	return nil
}

// ---------------------------------------------------------------- state and secrets

// RemoteStateDataSourceRule reports terraform_remote_state data sources.
type RemoteStateDataSourceRule struct{ base }

// NewRemoteStateDataSourceRule returns the rule.
func NewRemoteStateDataSourceRule() *RemoteStateDataSourceRule {
	return &RemoteStateDataSourceRule{base{name: "remote_state_data_source", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *RemoteStateDataSourceRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.WithChecks() {
		if b.Type != "data" || len(b.Labels) != 2 || b.Labels[0] != "terraform_remote_state" {
			continue
		}
		if err := runner.EmitIssue(r, "terraform_remote_state needs read access to the other configuration's whole state "+
			"and couples to its output names; read the values through provider data sources, a parameter store, "+
			"or input variables instead", b.Def); err != nil {
			return err
		}
	}
	return nil
}

// SensitiveVariableDefaultRule reports sensitive variables with a default value.
type SensitiveVariableDefaultRule struct{ base }

// NewSensitiveVariableDefaultRule returns the rule.
func NewSensitiveVariableDefaultRule() *SensitiveVariableDefaultRule {
	return &SensitiveVariableDefaultRule{base{name: "sensitive_variable_default", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *SensitiveVariableDefaultRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.Blocks {
		if b.Type != "variable" || len(b.Labels) != 1 || exprSource(b, "sensitive") != "true" {
			continue
		}
		d := b.Attr("default")
		if d == nil {
			continue
		}
		if lit, ok := unparen(d.Expr).(*hclsyntax.LiteralValueExpr); ok && lit.Val.IsNull() {
			continue
		}
		if err := runner.EmitIssue(r, fmt.Sprintf("variable %q is sensitive but has a default, which stores the value in "+
			"source; drop the default (or use null) and supply it at run time", b.Labels[0]), d.SrcRange); err != nil {
			return err
		}
	}
	return nil
}
