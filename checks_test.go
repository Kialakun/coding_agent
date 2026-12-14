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

func writeCheckScript(t *testing.T, root, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, checkScriptName), []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
}

func requireBash(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("Bash is not installed")
	}
}

func TestRunRepositoryChecksCapturesOutputAndSuccess(t *testing.T) {
	requireBash(t)
	root := t.TempDir()
	writeCheckScript(t, root, "#!/usr/bin/env bash\necho stdout-check\necho stderr-check >&2\n")

	result := runRepositoryChecks(context.Background(), root)
	if result.Status != "passed" || !result.Passed || result.ExitCode != 0 {
		t.Fatalf("result = %+v, want passed", result)
	}
	if !strings.Contains(result.Output, "stdout-check") || !strings.Contains(result.Output, "stderr-check") {
		t.Fatalf("captured output = %q", result.Output)
	}
	if result.Command != "bash checks.sh" {
		t.Fatalf("command = %q, want bash checks.sh", result.Command)
	}
}

func TestRunRepositoryChecksReportsFailureAndOutput(t *testing.T) {
	requireBash(t)
	root := t.TempDir()
	writeCheckScript(t, root, "#!/usr/bin/env bash\necho failing-check\nexit 7\n")

	result := runRepositoryChecks(context.Background(), root)
	if result.Status != "failed" || result.Passed || result.ExitCode != 7 {
		t.Fatalf("result = %+v, want failure with exit code 7", result)
	}
	if !strings.Contains(result.Output, "failing-check") {
		t.Fatalf("captured output = %q", result.Output)
	}
}

func TestRunRepositoryChecksReportsMissingScript(t *testing.T) {
	result := runRepositoryChecks(context.Background(), t.TempDir())
	if result.Status != "not_configured" {
		t.Fatalf("status = %q, want not_configured", result.Status)
	}
	if result.Error == "" {
		t.Fatal("missing script result must explain why checks did not run")
	}
}

func TestRunRepositoryChecksRejectsScriptSymlinkOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeCheckScript(t, outside, "echo should-not-run\n")
	if err := os.Symlink(filepath.Join(outside, checkScriptName), filepath.Join(root, checkScriptName)); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	result := runRepositoryChecks(context.Background(), root)
	if result.Status != "failed" {
		t.Fatalf("status = %q, want failed", result.Status)
	}
	if !strings.Contains(result.Error, "outside the workspace") {
		t.Fatalf("error = %q, want workspace path rejection", result.Error)
	}
}

func TestRunRepositoryChecksHonorsTimeout(t *testing.T) {
	requireBash(t)
	root := t.TempDir()
	writeCheckScript(t, root, "#!/usr/bin/env bash\nsleep 2\n")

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
