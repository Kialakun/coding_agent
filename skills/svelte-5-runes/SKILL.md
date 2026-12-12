---
name: svelte-5-runes
description: Implement Svelte 5 components using runes and shadcn-svelte conventions.
---

# Svelte 5 Runes

Use Svelte 5 runes for component state and reactivity.

## Required Patterns

- Use `$state`, `$derived`, `$effect`, and `$props` for Svelte 5 state.
- Do not use Svelte 4 patterns such as `export let`, legacy reactive `$:` statements, or callback-based two-way bindings.
- Import shared UI components from the workspace UI package instead of recreating them.
- Keep event handlers and component props typed.

## Workflow

1. Read the target component before editing.
2. Inspect imports and existing workspace conventions.
3. Apply the smallest complete change.
4. Preserve accessibility and responsive behavior.
