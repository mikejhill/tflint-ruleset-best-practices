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
				return runner.EmitIssue(r, "the local backend keeps state in a file that other people and "+
					"pipelines cannot share or lock; use a remote backend with locking and encryption", nb.DefRange())
			}
		}
	}
	if m.HasJSON {
		return nil // it may be declared in a JSON file
	}
	return runner.EmitIssue(r, "declare a remote backend (terraform { backend \"...\" {} }) or a cloud block; "+
		"without one, state stays in a local file that other people and pipelines cannot share or lock", m.Blocks[0].Def)
}
