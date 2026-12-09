# End-to-end fixture: `make e2e` runs TFLint with this file from this folder.
# The plugin block has no source or version, so TFLint loads the binary from
# TFLINT_PLUGIN_DIR (the Makefile points it at the fresh build).
plugin "best-practices" {
  enabled        = true
  shared_modules = ["modules/*"]
  root_modules   = ["live/*"]
}

# Only this plugin's findings belong in expected.txt.
plugin "terraform" {
  enabled = false
}
