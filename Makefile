# ktiro: an end-to-end, intent-driven software factory.
#
# Everything lives in mise tasks: the go archetype (test/lint/release
# machinery) and the common tasks come from the shared toolchain submodule at
# .mise/, selected in the root mise.toml; tasks.toml carries the repo-local
# tasks (ui, dev, codegen, envtest, ...). This Makefile is only the thin
# forwarding shim: `make <task>` == `mise run <task>`.
MISE_TASKS += ui dev screenshots codegen envtest image-check
include .mise/archetypes/go/include.mk
