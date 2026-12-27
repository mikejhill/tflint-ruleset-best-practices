// Package rules holds the best-practices ruleset and its rules.
package rules

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/terraform-linters/tflint-plugin-sdk/hclext"
	"github.com/terraform-linters/tflint-plugin-sdk/tflint"
)

// Config is the plugin block's own configuration.
type Config struct {
	// SharedModules lists glob patterns (path.Match syntax, forward slashes), relative to
	// the directory TFLint was started in, for folders that hold shared modules (libraries).
	SharedModules []string `hclext:"shared_modules,optional"`
	// RootModules lists glob patterns, in the same form, for folders that hold root
	// configurations (the folders where plan and apply run).
	RootModules []string `hclext:"root_modules,optional"`
}

// RuleSet is the best-practices ruleset with its plugin configuration.
type RuleSet struct {
	tflint.BuiltinRuleSet
	config *Config
}

// Applied plugin configuration, read by the rules.
var (
	sharedPatterns []string
	rootPatterns   []string
	docVersion     = "0.0.0"
)

// NewRuleSet returns the ruleset with every rule.
func NewRuleSet(version string) *RuleSet {
	docVersion = version
	return &RuleSet{
		BuiltinRuleSet: tflint.BuiltinRuleSet{
			Name:    "best-practices",
			Version: version,
			// Autofix needs TFLint v0.50+; the SDK's plugin protocol needs v0.46+.
			Constraint: ">= 0.50.0",
			Rules:      All(),
		},
		config: &Config{},
	}
}

// All returns every rule in the ruleset, in documentation order.
func All() []tflint.Rule {
	return []tflint.Rule{
		// Every module.
		NewDependsOnRedundantRule(),
		NewDependsOnDataSourceRule(),
		NewDependsOnModuleRule(),
		NewDependsOnUndocumentedRule(),
		NewNameRepeatsTypeRule(),
		NewCountFromLengthRule(),
		NewHardcodedARNRule(),
		NewHardcodedAMIRule(),
		NewRemoteStateDataSourceRule(),
		NewSensitiveVariableDefaultRule(),
		NewSecretVariableNotSensitiveRule(),
		NewSecretDataSourceRule(),
		NewVariableTypeAnyRule(),
		NewForEachUnknownKeyRule(),
		NewOutputUnguardedIndexRule(),
		NewNondeterministicFunctionRule(),
		NewIgnoreChangesAllRule(),
		NewProvisionerRule(),
		NewNullResourceRule(),
		NewExternalDataSourceRule(),
		// Shared modules.
		NewSharedModuleCreateVariableRule(),
		NewSharedModuleCreateGateRule(),
		NewSharedModuleCreateFlagRule(),
		NewSharedModuleSecondaryToggleRule(),
		NewSharedModuleProviderRule(),
		NewSharedModuleBackendRule(),
		NewSharedModuleVersionFloorRule(),
		NewSharedModuleReadmeRule(),
		NewSharedModuleNullableVariableRule(),
		NewSharedModuleOutputObjectRule(),
		NewSharedModuleParentSourceRule(),
		NewSharedModuleEnvironmentSwitchRule(),
		NewSharedModuleWorkspaceRule(),
		// Root configurations.
		NewRootModuleBackendRule(),
		NewRootModuleVersionCeilingRule(),
		NewRootModuleStateLockRule(),
	}
}

// ConfigSchema returns the plugin block schema.
func (r *RuleSet) ConfigSchema() *hclext.BodySchema {
	r.config = &Config{}
	return hclext.ImpliedBodySchema(r.config)
}

// ApplyConfig reads the plugin block.
func (r *RuleSet) ApplyConfig(body *hclext.BodyContent) error {
	diags := hclext.DecodeBody(body, nil, r.config)
	if diags.HasErrors() {
		return diags
	}
	for name, list := range map[string][]string{"shared_modules": r.config.SharedModules, "root_modules": r.config.RootModules} {
		for _, p := range list {
			if _, err := path.Match(p, ""); err != nil {
				return fmt.Errorf("%s: bad pattern %q: %w", name, p, err)
			}
		}
	}
	sharedPatterns = r.config.SharedModules
	rootPatterns = r.config.RootModules
	return nil
}

// readDir is replaced in tests.
var readDir = os.ReadDir

// moduleFolder returns the absolute folder of the module under inspection. The plugin
// process does not run in that folder (--chdir, recursive workers, or a called child module
// with call_module_type), so the folder comes from the module's own files. TFLint names them
// relative to the folder it was started in, which GetOriginalwd returns.
func moduleFolder(runner tflint.Runner) (string, error) {
	orig, err := runner.GetOriginalwd()
	if err != nil {
		return "", err
	}
	files, err := runner.GetFiles()
	if err != nil {
		return "", err
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	return folderOf(orig, names), nil
}

// folderOf returns the absolute folder of a module from its file names, which are relative
// to orig unless absolute. With no files it falls back to the working directory.
func folderOf(orig string, names []string) string {
	if len(names) == 0 {
		if cwd, err := os.Getwd(); err == nil {
			return cwd
		}
		return orig
	}
	sort.Strings(names)
	name := names[0]
	if !filepath.IsAbs(name) {
		name = filepath.Join(orig, name)
	}
	return filepath.Dir(filepath.Clean(name))
}

// moduleDir returns the folder of the module under inspection relative to the folder TFLint
// was started in, with forward slashes.
func moduleDir(runner tflint.Runner) (string, error) {
	orig, err := runner.GetOriginalwd()
	if err != nil {
		return "", err
	}
	dir, err := moduleFolder(runner)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(orig, dir)
	if err != nil {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

func matchesAny(runner tflint.Runner, patterns []string) (bool, error) {
	if len(patterns) == 0 {
		return false, nil
	}
	dir, err := moduleDir(runner)
	if err != nil || dir == "" {
		return false, err
	}
	for _, p := range patterns {
		if ok, _ := path.Match(p, dir); ok {
			return true, nil
		}
	}
	return false, nil
}

// scope says which modules a rule checks.
type scope int

const (
	scopeAll scope = iota
	scopeShared
	scopeRoot
)

// base holds what every rule shares.
type base struct {
	tflint.DefaultRule
	name     string
	severity tflint.Severity
	scope    scope
}

func (b *base) Name() string              { return b.name }
func (b *base) Enabled() bool             { return true }
func (b *base) Severity() tflint.Severity { return b.severity }

// Link points at the rule's page for the running version, or at main for dev builds.
func (b *base) Link() string {
	ref := "main"
	if docVersion != "" && docVersion != "0.0.0" {
		ref = "v" + docVersion
	}
	return "https://github.com/mikejhill/tflint-ruleset-best-practices/blob/" + ref + "/docs/rules/" + b.name + ".md"
}

// applies reports whether the rule checks the module under inspection.
func (b *base) applies(runner tflint.Runner) (bool, error) {
	switch b.scope {
	case scopeShared:
		return matchesAny(runner, sharedPatterns)
	case scopeRoot:
		return matchesAny(runner, rootPatterns)
	}
	return true, nil
}
