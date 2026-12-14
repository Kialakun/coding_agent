package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

const (
	checkScriptName       = "checks.sh"
	checkTimeout          = 10 * time.Minute
	maximumCheckOutputLen = 32 * 1024
	checkOutputSuffix     = "\n[check output truncated]"
)

type runChecksArgs struct{}

type runChecksResult struct {
	Status   string `json:"status"`
	Command  string `json:"command,omitempty"`
	Passed   bool   `json:"passed"`
	ExitCode int    `json:"exit_code"`
	Output   string `json:"output"`
	Error    string `json:"error,omitempty"`
}

func buildRunChecksTool(workspaceRoot string) (tool.Tool, error) {
	root, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	root = filepath.Clean(root)

	return functiontool.New(
		functiontool.Config{
			Name:        "run_checks",
			Description: "Run the repository's checks.sh script using Bash from the workspace root. Returns its exit status and up to 32 KiB of combined stdout and stderr. Failed output must be addressed before passing review.",
		},
		func(ctx agent.Context, _ runChecksArgs) (runChecksResult, error) {
			return runRepositoryChecks(ctx, root), nil
		},
	)
}

func runRepositoryChecks(ctx context.Context, workspaceRoot string) runChecksResult {
	return runRepositoryChecksWithTimeout(ctx, workspaceRoot, checkTimeout)
}

func runRepositoryChecksWithTimeout(ctx context.Context, workspaceRoot string, timeout time.Duration) runChecksResult {
	scriptPath, err := resolveWorkspacePath(workspaceRoot, checkScriptName)
	if err != nil {
		return checkFailure(checkScriptName, err)
	}
	info, err := os.Stat(scriptPath)
	if err != nil {
		if os.IsNotExist(err) {
			return runChecksResult{
				Status:   "not_configured",
				Command:  "bash checks.sh",
				ExitCode: -1,
				Output:   "",
				Error:    "checks.sh was not found in the repository root",
			}
		}
		return checkFailure("bash checks.sh", fmt.Errorf("inspect checks.sh: %w", err))
	}
	if !info.Mode().IsRegular() {
		return checkFailure("bash checks.sh", fmt.Errorf("checks.sh must be a regular file"))
	}

	bashPath, err := exec.LookPath("bash")
	if err != nil {
		return checkFailure("bash checks.sh", fmt.Errorf("Bash is required to run repository checks: %w", err))
	}

	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(checkCtx, bashPath, "--noprofile", "--norc", scriptPath)
	cmd.Dir = workspaceRoot

	var output limitedOutput
	cmd.Stdout = &output
	cmd.Stderr = &output
	err = cmd.Run()

	result := runChecksResult{
		Status:   "passed",
		Command:  "bash checks.sh",
		Passed:   err == nil,
		ExitCode: 0,
		Output:   output.String(),
	}
	if err != nil {
		result.Status = "failed"
		result.ExitCode = -1
		if cmd.ProcessState != nil {
			result.ExitCode = cmd.ProcessState.ExitCode()
		}
		if checkCtx.Err() != nil {
			result.Error = fmt.Sprintf("check script timed out or was canceled: %v", checkCtx.Err())
		} else {
			result.Error = err.Error()
		}
	}
	return result
}

func checkFailure(command string, err error) runChecksResult {
	return runChecksResult{
		Status:   "failed",
		Command:  command,
		Passed:   false,
		ExitCode: -1,
		Error:    err.Error(),
	}
}

type limitedOutput struct {
	mu        sync.Mutex
	buffer    bytes.Buffer
	truncated bool
}

func (o *limitedOutput) Write(value []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	remaining := maximumCheckOutputLen - o.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			o.truncated = true
			maximumContentLen := maximumCheckOutputLen - len(checkOutputSuffix)
			if o.buffer.Len() > maximumContentLen {
				o.buffer.Truncate(maximumContentLen)
			}
			remaining = maximumContentLen - o.buffer.Len()
			_, _ = o.buffer.Write(value[:remaining])
		} else {
			_, _ = o.buffer.Write(value)
		}
	} else if len(value) > 0 {
		o.truncated = true
		maximumContentLen := maximumCheckOutputLen - len(checkOutputSuffix)
		if o.buffer.Len() > maximumContentLen {
			o.buffer.Truncate(maximumContentLen)
		}
	}
	return len(value), nil
}

func (o *limitedOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	result := o.buffer.String()
	if o.truncated {
		result += checkOutputSuffix
	}
	return result
}
