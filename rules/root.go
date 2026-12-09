package rules

import (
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
