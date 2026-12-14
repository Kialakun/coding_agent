package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeCheckScript(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, checksDirectoryName, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
}

func requireBash(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("Bash is not installed")
	}
}

func TestRunRepositoryChecksRunsScriptsInOrderAndCapturesOutput(t *testing.T) {
	requireBash(t)
	root := t.TempDir()
	writeCheckScript(t, root, "01-first.sh", "#!/usr/bin/env bash\necho first-check\n")
	writeCheckScript(t, root, filepath.Join("nested", "02-second.sh"), "#!/usr/bin/env bash\necho stdout-check\necho stderr-check >&2\n")

	result := runRepositoryChecks(context.Background(), root)
	if result.Status != "passed" || !result.Passed || result.ExitCode != 0 {
		t.Fatalf("result = %+v, want passed", result)
	}
	if !strings.Contains(result.Output, "first-check") || !strings.Contains(result.Output, "stdout-check") || !strings.Contains(result.Output, "stderr-check") {
		t.Fatalf("captured output = %q", result.Output)
	}
	firstScript := strings.Index(result.Output, "checks/01-first.sh")
	secondScript := strings.Index(result.Output, "checks/nested/02-second.sh")
	if firstScript < 0 || secondScript < 0 || firstScript >= secondScript {
		t.Fatalf("scripts did not run in sorted order: %q", result.Output)
	}
	if result.Command != "bash checks/*.sh" {
		t.Fatalf("command = %q, want bash checks/*.sh", result.Command)
	}
}

func TestRunRepositoryChecksStopsAtFirstFailureAndReturnsOutput(t *testing.T) {
	requireBash(t)
	root := t.TempDir()
	writeCheckScript(t, root, "01-pass.sh", "echo passing-check\n")
	writeCheckScript(t, root, "02-fail.sh", "echo failing-check >&2\nexit 7\n")
	writeCheckScript(t, root, "03-not-run.sh", "echo unexpected-later-check\n")

	result := runRepositoryChecks(context.Background(), root)
	if result.Status != "failed" || result.Passed || result.ExitCode != 7 {
		t.Fatalf("result = %+v, want failure with exit code 7", result)
	}
	if result.Command != "bash checks/02-fail.sh" {
		t.Fatalf("command = %q, want failing script", result.Command)
	}
	if !strings.Contains(result.Output, "passing-check") || !strings.Contains(result.Output, "failing-check") {
		t.Fatalf("captured output = %q", result.Output)
	}
	if strings.Contains(result.Output, "unexpected-later-check") {
		t.Fatalf("later scripts ran after a failure: %q", result.Output)
	}
}

func TestRunRepositoryChecksReportsMissingScripts(t *testing.T) {
	result := runRepositoryChecks(context.Background(), t.TempDir())
	if result.Status != "not_configured" {
		t.Fatalf("status = %q, want not_configured", result.Status)
	}
	if !strings.Contains(result.Error, "checks/") {
		t.Fatal("missing script result must explain why checks did not run")
	}
}

func TestRunRepositoryChecksRejectsScriptSymlinkOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeCheckScript(t, outside, "escape.sh", "echo should-not-run\n")
	checksPath := filepath.Join(root, checksDirectoryName)
	if err := os.MkdirAll(checksPath, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, checksDirectoryName, "escape.sh"), filepath.Join(checksPath, "escape.sh")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	result := runRepositoryChecks(context.Background(), root)
	if result.Status != "failed" {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if !strings.Contains(result.Error, "symlink") {
		t.Fatalf("error = %q, want symlink rejection", result.Error)
	}
}

func TestRunRepositoryChecksHonorsTimeout(t *testing.T) {
	requireBash(t)
	root := t.TempDir()
	writeCheckScript(t, root, "timeout.sh", "#!/usr/bin/env bash\nsleep 2\n")

	result := runRepositoryChecksWithTimeout(context.Background(), root, 30*time.Millisecond)
	if result.Status != "failed" || !strings.Contains(result.Error, "timed out") {
		t.Fatalf("result = %+v, want timeout failure", result)
	}
}

func TestCheckOutputIsBounded(t *testing.T) {
	var output limitedOutput
	if n, err := output.Write(make([]byte, maximumCheckOutputLen+1)); err != nil || n != maximumCheckOutputLen+1 {
		t.Fatalf("Write() = (%d, %v)", n, err)
	}
	if got := output.String(); len(got) > maximumCheckOutputLen || !strings.HasSuffix(got, "[check output truncated]") {
		t.Fatalf("unexpected truncated output: len=%d", len(got))
	}
}
