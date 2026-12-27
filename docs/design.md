# Design

## Purpose

Terraform's own tools check syntax, formatting, and types. Security scanners check resource settings. Neither checks **design**: whether a module composes cleanly, whether `depends_on` is needed, whether a library can be switched off, or whether a root configuration keeps its state safe. This ruleset encodes those practices as deterministic checks, so people and agents get the same answer every time, before `plan`, without credentials.

## Principles

1. **Prefer false negatives to false positives.** When Terraform's semantics for a construct are uncertain, a rule assumes the code is fine. A linter that cries wolf gets disabled; one that is sometimes silent still prevents most mistakes.
2. **Static and local.** Rules read HCL source only. No provider schemas, state, plan, network, or credentials.
3. **Actionable messages.** Every finding names the object, the reason, and the fix, so it is useful without opening the docs. Every rule has a docs page with an example, the reason, and the fix.
4. **Strict by default.** Every rule is enabled at severity `error`. Teams opt out per rule or per finding (`tflint-ignore`), never by default.
5. **Composition over inheritance.** Shared modules are small, switchable building blocks that take dependencies as inputs and never configure providers or state. Root configurations compose them and own versions, providers, and state.
6. **Complement, don't duplicate.** Checks already in `tflint-ruleset-terraform` (naming convention, documented variables, pinned module sources, required versions) or in provider rulesets stay there.

## Module scopes

The plugin locates the module it is checking from the module's own file names, which TFLint gives relative to the folder it was started in. That works however TFLint runs: from the start folder, with `--chdir` or in `--recursive` workers (the process moves to the target folder but names stay relative to the start folder), and for child modules called with `call_module_type` (inspected from the caller's process). The `shared_modules` and `root_modules` globs classify folders; unmatched folders get only the rules that apply everywhere.

| Scope | Owns | Must not |
| --- | --- | --- |
| Shared module | Resources behind `create` / `create_*` switches; inputs and outputs | Configure providers or backends; pin versions |
| Root configuration | Backend, provider configuration, exact versions, lock file | Keep state locally |

## Dependency model

The `depends_on_*` rules build a static graph per module:

| Node | Outgoing edges |
| --- | --- |
| `resource`, `data`, `ephemeral` | References in arguments, nested blocks, and `dynamic` blocks (iterator names excluded), plus `depends_on` |
| `module` call | `depends_on`; for a path that passes through the call or one of its outputs, also `count` and `for_each`, because Terraform expands the call before anything inside it. Inputs order only the child objects that read them, and `count`/`for_each` do not delay the child's data-source reads the way `depends_on` does |
| `local` | References in its expression |
| Output of a `module` call | Those of the call |
| `var.*`, anything outside the module | None (leaf) |

- A reference to `module.x.out` waits only for that output, so it never makes `depends_on = [module.x]` redundant.
- A module call's input references order only the child objects that read those inputs, so they never make the call's own `depends_on` redundant, and paths pass only through its `count`, `for_each`, and `depends_on`.
- A data source's `depends_on` also decides when it is read. Only a duplicate or a direct reference to the same managed resource makes an entry redundant there; paths through locals or other objects do not.
- Objects that an override file also declares are skipped, and paths do not pass through them, because Terraform merges the two declarations. When the module folder holds configuration the plugin never sees (a JSON override, or any OpenTofu `.tofu` file), or cannot be listed, the rule is silent.
- A reference to one instance (`x.r[0].id`) waits for that instance only, while `depends_on = [x.r]` waits for every instance, so instance references never make a whole-object entry redundant. The exception is `x.r[0]` when `count` is provably 0 or 1 (`local.create ? 1 : 0`): that is the only instance, so it counts as the whole object. Paths still continue through the instance to what `x.r`'s configuration references.
- Autofix is offered only when no comment sits inside or directly above the argument, so suppressions and explanations are never deleted.
- `lifecycle`, `provisioner`, `connection`, `provider`, and `providers` add no edges. Their dependency semantics vary, and leaving them out can only hide a finding.
- Removing every entry `depends_on_redundant` reports, all at once, keeps the same ordering: in an acyclic graph an edge implied by another path can be dropped without changing reachability.

## Create switches

A shared module's `create_gate` check proves, syntactically, that each gate expression is empty when `var.create` is false. It follows parentheses, `&&`, `||`, conditionals whose false branch is empty (`0`, `false`, `{}`, `[]`, `toset([])`, `tomap({})`, `tolist([])`, `merge`, `concat`, and `length` of empty values), and locals. Anything it cannot prove is reported, which pushes gates into a small set of readable forms.

## Roadmap

Candidates, each to be added only when it can meet principle 1:

- Resource renames without a `moved` block (needs git history or state).
- Provider-configuration edges in the dependency graph, to find more redundant `depends_on`.
- `validation` blocks for inputs with constrained values.
- Hardcoded regions and availability zones.
- Equivalent hardcoded-identifier rules for Azure subscription IDs and Google project IDs.
