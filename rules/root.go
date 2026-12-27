package rules

import (
	"fmt"
	"strings"

	hcl "github.com/hashicorp/hcl/v2"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// Rules for root configurations: the folders matched by the plugin's root_modules patterns.

// RootModuleBackendRule requires a root configuration to keep state in a remote backend.
type RootModuleBackendRule struct{ base }

// NewRootModuleBackendRule returns the rule.
func NewRootModuleBackendRule() *RootModuleBackendRule {
	return &RootModuleBackendRule{base{name: "root_module_backend", severity: tflint.ERROR, scope: scopeRoot}}
}

// Check runs the rule.
func (r *RootModuleBackendRule) Check(runner tflint.Runner) error {
	if ok, err := r.applies(runner); !ok || err != nil {
		return err
	}
	m, err := LoadModule(runner)
	if err != nil || len(m.Blocks) == 0 {
		return err
	}
	for _, b := range m.Blocks {
		if b.Type != "terraform" {
			continue
		}
		for _, nb := range b.Body.Blocks {
			switch {
			case nb.Type == "cloud":
				return nil
			case nb.Type == "backend" && len(nb.Labels) == 1 && nb.Labels[0] != "local":
				return nil
			case nb.Type == "backend":
				return runner.EmitIssue(r, "root configuration uses the local backend; declare a remote "+
					"backend so every person and pipeline works from one shared state", nb.DefRange())
			}
		}
	}
	if m.JSON["backend"] || m.JSON["*"] || hasTofuFiles(runner) {
		return nil // it may be declared in a JSON or OpenTofu file
	}
	return runner.EmitIssue(r, "root configuration declares no backend, so state stays local; "+
		"declare a remote backend (terraform { backend \"...\" {} }) or a cloud block", m.Blocks[0].Def)
}

// RootModuleVersionCeilingRule requires root configurations to bound Terraform and provider
// versions from above.
type RootModuleVersionCeilingRule struct{ base }

// NewRootModuleVersionCeilingRule returns the rule.
func NewRootModuleVersionCeilingRule() *RootModuleVersionCeilingRule {
	return &RootModuleVersionCeilingRule{base{name: "root_module_version_ceiling", severity: tflint.ERROR, scope: scopeRoot}}
}

// hasCeiling reports whether some part of a version constraint excludes later versions.
func hasCeiling(constraint string) bool {
	for _, p := range strings.Split(constraint, ",") {
		p = strings.TrimSpace(p)
		if p != "" && !strings.HasPrefix(p, ">") && !strings.HasPrefix(p, "!=") {
			return true
		}
	}
	return false
}

// Check runs the rule.
func (r *RootModuleVersionCeilingRule) Check(runner tflint.Runner) error {
	return r.checkMissing(runner, func(m *Module) error {
		if m.JSON["terraform"] {
			return nil // a JSON file may hold the upper bound
		}
		// Terraform applies every constraint in the module together, so one ceiling is enough.
		bounded := map[string]bool{}
		_ = versionConstraints(m, func(what, constraint string, _ hcl.Range) error {
			bounded[what] = bounded[what] || hasCeiling(constraint)
			return nil
		})
		for _, b := range m.Blocks {
			// A provider block's version argument is deprecated but still applies.
			if a := b.Attr("version"); b.Type == "provider" && len(b.Labels) == 1 && a != nil {
				if v, ok := stringValue(a.Expr); ok && hasCeiling(v) {
					bounded[b.Labels[0]+" version"] = true
				}
			}
		}
		return versionConstraints(m, func(what, constraint string, rng hcl.Range) error {
			if bounded[what] {
				return nil
			}
			return runner.EmitIssue(r, fmt.Sprintf("%s constraint %q admits the next major version; pin it with ~> in a "+
				"root configuration and upgrade on purpose", what, constraint), rng)
		})
	})
}

// RootModuleStateLockRule requires an S3 backend to lock state.
type RootModuleStateLockRule struct{ base }

// NewRootModuleStateLockRule returns the rule.
func NewRootModuleStateLockRule() *RootModuleStateLockRule {
	return &RootModuleStateLockRule{base{name: "root_module_state_lock", severity: tflint.ERROR, scope: scopeRoot}}
}

// Check runs the rule.
func (r *RootModuleStateLockRule) Check(runner tflint.Runner) error {
	return r.checkMissing(runner, func(m *Module) error {
		for _, b := range m.Blocks {
			if b.Type != "terraform" {
				continue
			}
			for _, nb := range b.Body.Blocks {
				if nb.Type != "backend" || len(nb.Labels) != 1 || nb.Labels[0] != "s3" {
					continue
				}
				s3 := &Block{Body: nb.Body}
				// Without a bucket or key the block is partial: -backend-config may set the lock too.
				if s3.Attr("bucket") == nil || s3.Attr("key") == nil || !m.isUnset(s3.Attr("dynamodb_table")) || !m.isUnset(s3.Attr("use_lockfile")) {
					continue
				}
				if err := runner.EmitIssue(r, "the S3 backend does not lock state, so two runs at once can corrupt it; "+
					"set use_lockfile = true", nb.DefRange()); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
