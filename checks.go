package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

const (
	checksDirectoryName   = "checks"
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

type checkProcessResult struct {
	exitCode int
	err      error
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
			Description: "Run every .sh script under checks/ in sorted order, one at a time, using Bash from the workspace root. Stops at the first failure and returns combined stdout/stderr (up to 32 KiB) and the exit status. Failed output must be addressed before passing review.",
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
	scripts, err := discoverCheckScripts(workspaceRoot)
	if err != nil {
		return checkFailure("bash checks/*.sh", err)
	}
	if len(scripts) == 0 {
		return runChecksResult{
			Status:   "not_configured",
			Command:  "bash checks/*.sh",
			ExitCode: -1,
			Error:    "no Bash scripts were found in checks/",
		}
	}

	bashPath, err := exec.LookPath("bash")
	if err != nil {
		return checkFailure("bash checks/*.sh", fmt.Errorf("Bash is required to run repository checks: %w", err))
	}

	checkCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var output limitedOutput
	for _, scriptPath := range scripts {
		relativePath, err := filepath.Rel(workspaceRoot, scriptPath)
		if err != nil {
			return checkFailure("bash checks/*.sh", fmt.Errorf("resolve check script path: %w", err))
		}
		relativePath = filepath.ToSlash(relativePath)
		_, _ = fmt.Fprintf(&output, "\n=== %s ===\n", relativePath)

		processResult := runCheckScript(checkCtx, bashPath, scriptPath, workspaceRoot, &output)
		if processResult.err != nil {
			_, _ = fmt.Fprintf(&output, "=== exit code: %d ===\n", processResult.exitCode)
			errorMessage := processResult.err.Error()
			if checkCtx.Err() != nil {
				errorMessage = fmt.Sprintf("check sequence timed out or was canceled: %v", checkCtx.Err())
			}
			return runChecksResult{
				Status:   "failed",
				Command:  "bash " + relativePath,
				Passed:   false,
				ExitCode: processResult.exitCode,
				Output:   output.String(),
				Error:    errorMessage,
			}
		}
		_, _ = fmt.Fprintf(&output, "=== exit code: 0 ===\n")
	}

	return runChecksResult{
		Status:   "passed",
		Command:  "bash checks/*.sh",
		Passed:   true,
		ExitCode: 0,
		Output:   output.String(),
	}
}

func discoverCheckScripts(workspaceRoot string) ([]string, error) {
	checksPath, err := resolveWorkspacePath(workspaceRoot, checksDirectoryName)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(checksPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("inspect checks directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("checks path must be a directory")
	}

	var scripts []string
	err = filepath.WalkDir(checksPath, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("inspect checks entry %q: %w", path, walkErr)
		}
		if entry.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".sh") {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("check script %q must not be a symlink", path)
		}
		entryInfo, err := entry.Info()
		if err != nil {
			return fmt.Errorf("inspect check script %q: %w", path, err)
		}
		if !entryInfo.Mode().IsRegular() {
			return fmt.Errorf("check script %q must be a regular file", path)
		}
		resolved, err := resolveWorkspacePath(workspaceRoot, path)
		if err != nil {
			return err
		}
		scripts = append(scripts, resolved)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(scripts, func(i, j int) bool {
		return filepath.ToSlash(scripts[i]) < filepath.ToSlash(scripts[j])
	})
	return scripts, nil
}

func runCheckScript(ctx context.Context, bashPath, scriptPath, workspaceRoot string, output *limitedOutput) checkProcessResult {
	cmd := exec.CommandContext(ctx, bashPath, "--noprofile", "--norc", scriptPath)
	cmd.Dir = workspaceRoot
	cmd.Stdout = output
	cmd.Stderr = output

	done := make(chan checkProcessResult, 1)
	go func() {
		err := cmd.Run()
		exitCode := 0
		if err != nil {
			exitCode = -1
			if cmd.ProcessState != nil {
				exitCode = cmd.ProcessState.ExitCode()
			}
		}
		done <- checkProcessResult{exitCode: exitCode, err: err}
	}()
	return <-done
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
