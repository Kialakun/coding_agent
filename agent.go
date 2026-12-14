package main

import (
	"context"
	"iter"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/agent/workflowagents/loopagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
	"google.golang.org/genai"
)

const maximumReviewAttempts = 5

func buildCodingWorkflow(ctx context.Context, m model.LLM) (agent.Agent, error) {
	workspaceRoot, err := os.Getwd()
	if err != nil {
		return nil, err
	}

	readTool, writeTool, err := buildWorkspaceTools(workspaceRoot)
	if err != nil {
		return nil, err
	}
	repositoryReadme, err := loadRepositoryReadme(workspaceRoot)
	if err != nil {
		return nil, err
	}
	updateReadmeTool, err := buildUpdateReadmeTool(workspaceRoot)
	if err != nil {
		return nil, err
	}
	runChecksTool, err := buildRunChecksTool(workspaceRoot)
	if err != nil {
		return nil, err
	}

	skillsRoot := filepath.Join(workspaceRoot, "skills")
	if err := os.MkdirAll(skillsRoot, 0755); err != nil {
		return nil, err
	}
	skillSource := skill.NewFileSystemSource(os.DirFS(skillsRoot))
	skillToolset, err := skilltoolset.New(ctx, skilltoolset.Config{Source: skillSource})
	if err != nil {
		return nil, err
	}

	codeRefiner, err := llmagent.New(llmagent.Config{
		Name: "CodeRefiner",
		Instruction: `You are an expert full-stack developer working in a pnpm workspace monorepo (Go backend + SvelteKit 5 + shadcn-svelte frontend).

Target File: {file_path}

Task:
{requirements}

Current File Content:
{current_code}

Review Feedback from Previous Iteration (if any):
{review_feedback?}

Strict Stack & Architecture Rules:
1. Comment-Driven Action: Read inline comments (// TODO, // FIX, // DEBUG, // GENERATE, <!-- ... -->) inside the file to determine whether to generate new code, fix bugs, or refactor. Remove or update resolved instruction comments in your final code. Never leave an actionable marker as the first word in a comment; rewrite remaining prose in sentence case.
2. Monorepo Layout: Respect 'apps/' and 'packages/' boundaries (e.g., shared UI components in 'packages/ui', shared types in 'packages/types').
3. Package Management: Use 'pnpm' and 'workspace:*' protocol for internal workspace packages. Never use npm or yarn.
4. Frontend (Svelte 5 & shadcn-svelte): Use Svelte 5 runes ($state, $derived, $effect, $props) exclusively. Import shadcn-svelte components from the shared UI workspace package rather than duplicating them.
5. Backend (Go): Write idiomatic Go with explicit error handling.
6. Before editing, call read_file for the target. Then call write_file with the exact sha256 returned by read_file and the complete updated content. If the file changed or the write is rejected, reread it and reconcile rather than overwriting.
7. When a change materially changes the workflow, tools, configuration, file layout, setup, or contributor guidance, read README.md and update it using update_readme with the exact hash from read_file. Keep the README descriptive and accurate; do not update it for routine internal implementation changes.
8. Output the complete updated file content cleanly after writing it so the quality checker can review the result.

Repository guide loaded from README.md at startup:
` + repositoryReadme,
		OutputKey: "current_code",
		Model:     m,
		Tools:     []tool.Tool{readTool, writeTool, updateReadmeTool},
		Toolsets:  []tool.Toolset{skillToolset},
	})
	if err != nil {
		return nil, err
	}

	qualityChecker, err := llmagent.New(llmagent.Config{
		Name: "QualityChecker",
		Instruction: `Audit the updated code for {file_path} against the comments and stack rules.

Updated Code:
{current_code}

Repository guide loaded from README.md at startup:
` + repositoryReadme + `

Checklist:
- Were all inline comment instructions (TODO, FIX, DEBUG, GENERATE) addressed?
- Does the updated source avoid actionable markers at the start of comments? Rewrite any remaining prose in sentence case.
- Are pnpm workspace conventions ('workspace:*', 'apps/' vs 'packages/') respected?
- Does Svelte code strictly use Svelte 5 runes ($state, $derived, $props) without Svelte 4 syntax?
- Is Go code idiomatic and free of unhandled errors?
- If the task materially changes workflow, tools, configuration, layout, setup, or contributor guidance, use read_file to inspect the current README.md and verify it was updated accurately. If it was not, fail the review and explain what documentation is missing.

Call run_checks after reviewing the updated code. It runs every .sh script under checks/ in sorted order, one at a time, and returns combined stdout/stderr and the exit status. It stops at the first failed script. Set status to "pass" only when all scripts succeed and the review succeeds. If a script fails, set status to "fail" and include its path and returned output in feedback so CodeRefiner can fix it on the next iteration. Note if the tool reports truncated output. Checks restart from the first script after each fix. The workflow allows at most five review attempts; if checks still fail, do not claim they passed. If checks/ has no scripts or Bash is unavailable, state that clearly and do not claim command checks passed.`,
		OutputKey: "quality_review",
		Tools:     []tool.Tool{runChecksTool, readTool},
		OutputSchema: &genai.Schema{
			Type: genai.TypeObject,
			Properties: map[string]*genai.Schema{
				"status": {
					Type:        genai.TypeString,
					Enum:        []string{"pass", "fail"},
					Description: "Whether the code passes all checks.",
				},
				"feedback": {
					Type:        genai.TypeString,
					Description: "Actionable fixes required if status is fail.",
				},
			},
			Required: []string{"status", "feedback"},
		},
		Model: m,
	})
	if err != nil {
		return nil, err
	}

	checkStatusAndEscalate, err := agent.New(agent.Config{
		Name: "StopChecker",
		Run: func(ctx agent.InvocationContext) iter.Seq2[*session.Event, error] {
			return func(yield func(*session.Event, error) bool) {
				rawReview, err := ctx.Session().State().Get("quality_review")
				shouldStop := false

				if err == nil {
					if reviewMap, ok := rawReview.(map[string]any); ok {
						if status, ok := reviewMap["status"].(string); ok {
							shouldStop = strings.EqualFold(strings.TrimSpace(status), "pass")
						}
						if fb, ok := reviewMap["feedback"].(string); ok {
							_ = ctx.Session().State().Set("review_feedback", fb)
						}
					}
				}

				ev := session.NewEvent(ctx, ctx.InvocationID())
				ev.Author = "StopChecker"
				ev.Actions = session.EventActions{
					Escalate: shouldStop,
				}
				yield(ev, nil)
			}
		},
	})
	if err != nil {
		return nil, err
	}

	return loopagent.New(loopagent.Config{
		MaxIterations: maximumReviewAttempts,
		AgentConfig: agent.Config{
			Name: "MonorepoCodingLoop",
			SubAgents: []agent.Agent{
				codeRefiner,
				qualityChecker,
				checkStatusAndEscalate,
			},
		},
	})
}
