---
name: preact-ui
description:
  Conventions for changing a Preact and TypeScript UI built with bun, covering typed components and state, the existing
  design tokens and components, accessibility, no casual dependencies, and checking through the repository's typecheck
  and build tasks. Use when an engineering agent changes views, components or client-side state in a Preact or
  TypeScript UI, adds a UI flow behind a feature flag, or fixes a UI bug.
---

# Preact UIs

Match the UI that is there: its component patterns, its state handling and its styling. The repository's typecheck and
build, run through the toolchain tasks, are the verdict.

## Building and checking

- The UI is built and type-checked by bun, through the repository's mise tasks: a repo-local `ui` or `build` task, and a
  typecheck wired into `lint`. Use those tasks, not ad-hoc `bun` commands, for the final check.
- Install with the frozen lockfile (`bun install --frozen-lockfile --ignore-scripts`). Never update `bun.lock` unless
  the slice adds a dependency.

## Components

- Function components with typed props. Keep domain types in the shared types module, not redeclared per view.
- Use the existing components and design tokens (colours, spacing, type) before adding new ones. A new visual pattern is
  a design decision: raise an interruption if the plan does not settle it.
- Keep state as local as it can be. Lift it only when two views need it, and follow the store pattern the UI already
  uses.
- Data access goes through the UI's existing API or store layer, never ad-hoc `fetch` calls in a view.

## Accessibility

- Semantic elements first: `button` for actions, `a` for navigation, real headings in order, `label` for every input.
- Everything works by keyboard, with visible focus. Dialogs trap and restore focus.
- Text and controls meet contrast in both themes. Do not convey state by colour alone.
- Images and icons that carry meaning have text alternatives. Decorative ones are hidden from assistive technology.

## Behind a flag

A user-visible change ships dark behind the plan's `rollout.flag`. Both the old and the new path render correctly, and
both are tested. Removing the old path is a later fast-path intent.

## Dependencies

Do not add a runtime dependency for something a few lines of code or the platform can do. When one is needed, it is
pinned in `package.json` and `bun.lock`, and you say why in your report.
