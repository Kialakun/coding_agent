# Coding Agent

Coding Agent is a local, comment-driven coding assistant built with Go and the
Google Agent Development Kit (ADK). It watches the current workspace for
supported source-file changes, extracts uppercase instructions from comments,
and asks an LLM to update the file directly. Developers review the result with
`git diff`.

## How It Works

1. Start the program from the repository root with `go run .`.
2. The program connects to an OpenAI-compatible model endpoint at
   `http://127.0.0.1:8081` using model ID `gemma-4-26b-a4b-it`.
3. A filesystem watcher debounces edits for 300 ms. It considers Go, Svelte,
   TypeScript, JavaScript, and CSS files, and ignores common generated or
   dependency directories such as `.git`, `node_modules`, `dist`, and `build`.
4. The watcher looks for uppercase directives at the start of source comments:
`TODO`, `FIX`, `DEBUG`, `GENERATE`, or `@ai`. For example:

   ```js
   // GENERATE: a dashboard for monitoring downtime
   ```

   Line (`//`), block (`/* ... */`), and HTML (`<!-- ... -->`) comments are
   recognized. Directives inside quoted strings and sentence-case comments do
   not trigger a run.
5. The agent receives the target file's current content and extracted
   instruction comments. It can read and write workspace files using ADK tools.
6. Writes are restricted to the workspace, checked against the file's
   SHA-256 to avoid overwriting concurrent edits, and applied atomically.
   Watched source files cannot be written while an actionable directive
   remains in a comment.
7. The quality checker runs the repository's `checks.sh` script. Failures are returned
   to the refiner as feedback; the workflow can iterate up to five times.
8. Agent output is not saved to a sidecar file. Review source changes with
   `git diff`.

The quality checker runs the repository-owned `checks.sh` script with Bash.
This script is trusted repository code and can run commands with the same
permissions as the Coding Agent process.

## Repository Layout

| Path | Purpose |
| --- | --- |
| `main.go` | Model setup, ADK runner, filesystem watcher startup, and event dispatch. |
| `watch.go` | Reads changed files, extracts instructions, creates ADK sessions, and runs the workflow. |
| `actionable.go` | Recognizes and extracts actionable comments. |
| `agent.go` | Builds the refiner, quality checker, and bounded review loop. |
| `tools.go` | Workspace-scoped `read_file` and `write_file` tools, including atomic and hash-checked writes. |
| `checks.go` | Runs the repository's `checks.sh` with a timeout and bounded output. |
| `readme.go` | Loads README context at startup and provides a hash-guarded README update tool. |
| `checks_test.go` | Check-script execution, output, timeout, and failure tests. |
| `tools_test.go`, `actionable_test.go` | Workspace file-safety and directive-recognition tests. |
| `skills/` | ADK skills. Add one skill per subfolder containing `SKILL.md`. |
| `checks.sh` | User-editable Bash script run by the quality checker after edits. |
| `go.mod`, `go.sum` | Go module and dependency definitions. |

## Setup

- Install the Go version declared in `go.mod`.
- Start an OpenAI-compatible chat-completions server at
  `http://127.0.0.1:8081` that serves the configured model ID.
- From the repository root, run:

  ```sh
  go run .
  ```

- Stop the watcher with Ctrl+C.

## Configure Checks

Add the commands you want to run to `checks.sh`. The script is executed by Bash
from the repository root, and the same script can run checks for a monorepo or
combine them with shell logic. For example:

```bash
#!/usr/bin/env bash
set -euo pipefail

pnpm --filter app check
pnpm --filter app test
```

The runner allows up to ten minutes, captures combined stdout and stderr, and
returns the exit status and up to 32 KiB of output to the quality checker. The
checker sends failures back to the refiner as feedback. Bash must be available
on `PATH`. If `checks.sh` is missing, checks are reported as not configured.
The script has the same operating-system permissions as the agent, so only
include commands you trust. Changes to the script are picked up when it runs;
restart the program only if you change the agent itself.

## Add a Skill

Create a subfolder under `skills/` with a `SKILL.md` file:

```text
skills/
  my-skill/
    SKILL.md
    references/   # optional supporting material
    assets/       # optional assets
    scripts/      # optional scripts
```

The `SKILL.md` YAML frontmatter must include `name` and `description`, and its
`name` must match the directory name. The ADK skill toolset discovers skills
from this folder and lets the model list and load relevant instructions.

## Contribution Guidance

- Keep changes focused and follow existing Go and ADK patterns.
- Add or update tests for behavior changes.
- Keep `checks.sh` focused on repository validation and review its changes.
- Update this README when the workflow, tools, configuration, file layout,
  setup, or contributor-facing behavior changes materially. Do not update it
  for routine implementation details that do not change how contributors use
  or understand the repository.