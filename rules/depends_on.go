package rules

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// DependsOnRedundantRule reports depends_on entries whose ordering references already
// guarantee, directly, through other objects, or by being listed twice.
type DependsOnRedundantRule struct{ base }

type dependsOnRedundantConfig struct {
	// Transitive enables detection through chains of references and other depends_on
	// entries. Defaults to true.
	Transitive *bool `hclext:"transitive,optional"`
}

// NewDependsOnRedundantRule returns the rule.
func NewDependsOnRedundantRule() *DependsOnRedundantRule {
	return &DependsOnRedundantRule{base{name: "depends_on_redundant", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *DependsOnRedundantRule) Check(runner tflint.Runner) error {
	cfg := dependsOnRedundantConfig{}
	if err := runner.DecodeRuleConfig(r.Name(), &cfg); err != nil {
		return err
	}
	transitive := cfg.Transitive == nil || *cfg.Transitive

	g, err := buildGraph(runner)
	if err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	if g.JSONOverride {
		return nil
	}
	for _, n := range g.sortedNodes() {
		if n.DependsOn == nil || len(n.DependsOn.Entries) == 0 || n.Overridden {
			continue
		}
		// A data source's depends_on also controls when it is read: any pending change in a
		// target defers the read to apply time. Only a direct reference to the same managed
		// resource keeps that timing, so paths through locals or other objects do not count.
		// OpenTofu opens ephemeral resources by the same rule.
		timed := n.Kind == kindData || n.Kind == kindEphemeral
		viaPaths := transitive && !timed
		implicit := n.implicitRefs()
		entries := n.DependsOn.Entries
		reasons := make([]string, len(entries))
		seen := map[string]bool{}
		for i, e := range entries {
			if e.Key == "" {
				continue
			}
			switch {
			case seen[e.Key]:
				reasons[i] = fmt.Sprintf("%q is listed more than once in depends_on", e.Key)
			case e.Addr == "":
				// One instance: only a duplicate can make it redundant.
			case len(implicit[e.Addr]) > 0 && (!timed || isManaged(e.Addr)):
				ref := implicit[e.Addr][0]
				reasons[i] = fmt.Sprintf("%s already references %s (%s:%d), which implies this dependency",
					n.Addr, e.Addr, ref.Filename, ref.Start.Line)
			case viaPaths:
				if path := g.pathTo(n, e.Addr); path != nil {
					reasons[i] = fmt.Sprintf("dependency on %s is already implied via %s -> %s",
						e.Addr, n.Addr, formatPath(path))
				}
			}
			seen[e.Key] = true
		}

		// Comments inside or above the argument may suppress an entry or explain one that
		// stays, and a removal could delete them: report without a fix.
		fixes := make([]func(tflint.Fixer) error, len(entries))
		rng := n.DependsOn.Attr.SrcRange
		if !m.HasComment(rng.Filename, rng.Start.Line-1, rng.End.Line) {
			fixes = planRemovals(n.DependsOn, reasons)
		}
		for i, reason := range reasons {
			if reason == "" {
				continue
			}
			msg := "Redundant depends_on entry: " + reason
			if fixes[i] == nil {
				if err := runner.EmitIssue(r, msg, entries[i].Range); err != nil {
					return err
				}
				continue
			}
			if err := runner.EmitIssueWithFix(r, msg, entries[i].Range, fixes[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

func planRemovals(d *dependsOn, reasons []string) []func(tflint.Fixer) error {
	entries := d.Entries
	fixes := make([]func(tflint.Fixer) error, len(entries))

	lastKept := -1
	for i := range entries {
		if reasons[i] == "" {
			lastKept = i
		}
	}
	if lastKept == -1 {
		for i := range entries {
			if reasons[i] != "" {
				attr := d.Attr.AsHCLAttribute()
				fixes[i] = func(f tflint.Fixer) error { return f.RemoveAttribute(attr) }
				break
			}
		}
		return fixes
	}

	for i, e := range entries {
		if reasons[i] == "" {
			continue
		}
		var rng hcl.Range
		if i < lastKept {
			next := entries[i+1].Range
			rng = hcl.Range{Filename: e.Range.Filename, Start: e.Range.Start, End: next.Start}
		} else {
			prev := entries[i-1].Range
			rng = hcl.Range{Filename: e.Range.Filename, Start: prev.End, End: e.Range.End}
		}
		fixes[i] = func(f tflint.Fixer) error { return f.Remove(rng) }
	}
	return fixes
}

// isManaged reports whether an address names a managed resource.
func isManaged(addr string) bool {
	if strings.HasPrefix(addr, "resource.") {
		return true
	}
	return !strings.HasPrefix(addr, "data.") && !strings.HasPrefix(addr, "ephemeral.") &&
		!strings.HasPrefix(addr, "module.") && !strings.HasPrefix(addr, "local.")
}

// DependsOnDataSourceRule reports depends_on on data sources, which defers their reads to
// apply time whenever a target has pending changes.
type DependsOnDataSourceRule struct{ base }

// NewDependsOnDataSourceRule returns the rule.
func NewDependsOnDataSourceRule() *DependsOnDataSourceRule {
	return &DependsOnDataSourceRule{base{name: "depends_on_data_source", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *DependsOnDataSourceRule) Check(runner tflint.Runner) error {
	g, err := buildGraph(runner)
	if err != nil {
		return err
	}
	for _, n := range g.sortedNodes() {
		if n.Kind != kindData || n.DependsOn == nil || len(n.DependsOn.Entries) == 0 {
			continue
		}
		msg := fmt.Sprintf("%s uses depends_on, which defers its read to apply time whenever a dependency has pending changes; "+
			"reference the needed attributes instead so values stay known at plan time", n.Addr)
		if err := runner.EmitIssue(r, msg, n.DependsOn.Attr.NameRange); err != nil {
			return err
		}
	}
	return nil
}

// DependsOnModuleRule reports depends_on on module calls, which serializes the whole module.
type DependsOnModuleRule struct{ base }

// NewDependsOnModuleRule returns the rule.
func NewDependsOnModuleRule() *DependsOnModuleRule {
	return &DependsOnModuleRule{base{name: "depends_on_module", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *DependsOnModuleRule) Check(runner tflint.Runner) error {
	g, err := buildGraph(runner)
	if err != nil {
		return err
	}
	for _, n := range g.sortedNodes() {
		if n.Kind != kindModule || n.DependsOn == nil || len(n.DependsOn.Entries) == 0 {
			continue
		}
		msg := fmt.Sprintf("%s uses depends_on, which serializes every object in the module behind its targets "+
			"and defers the module's data sources to apply time; pass the needed outputs as input variables instead", n.Addr)
		if err := runner.EmitIssue(r, msg, n.DependsOn.Attr.NameRange); err != nil {
			return err
		}
	}
	return nil
}

// dependsOnKinds are the blocks whose depends_on is a meta-argument.
var dependsOnKinds = map[string]bool{"resource": true, "data": true, "ephemeral": true, "module": true, "output": true}

// DependsOnUndocumentedRule requires a comment that names the hidden dependency a
// depends_on encodes, on the line above the argument or inside it.
type DependsOnUndocumentedRule struct{ base }

// NewDependsOnUndocumentedRule returns the rule.
func NewDependsOnUndocumentedRule() *DependsOnUndocumentedRule {
	return &DependsOnUndocumentedRule{base{name: "depends_on_undocumented", severity: tflint.ERROR}}
}

// Check runs the rule.
func (r *DependsOnUndocumentedRule) Check(runner tflint.Runner) error {
	m, err := LoadModule(runner)
	if err != nil {
		return err
	}
	for _, b := range m.WithChecks() {
		a := b.Attr("depends_on")
		if a == nil || !dependsOnKinds[b.Type] {
			continue
		}
		if t, ok := a.Expr.(*hclsyntax.TupleConsExpr); ok && len(t.Exprs) == 0 {
			continue
		}
		if m.HasComment(b.File, a.SrcRange.Start.Line-1, a.SrcRange.End.Line) {
			continue
		}
		if err := runner.EmitIssue(r, "add a comment above depends_on naming the hidden dependency it encodes",
			a.SrcRange); err != nil {
			return err
		}
	}
	return nil
}
