package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveWorkspacePathAllowsWorkspaceFiles(t *testing.T) {
	root := t.TempDir()
	got, err := resolveWorkspacePath(root, "src/main.go")
	if err != nil {
		t.Fatalf("resolveWorkspacePath returned error: %v", err)
	}
	want := filepath.Join(root, "src", "main.go")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestResolveWorkspacePathRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	if _, err := resolveWorkspacePath(root, "../outside.txt"); err == nil {
		t.Fatal("resolveWorkspacePath accepted a path outside the workspace")
	}
}

func TestResolveWorkspacePathRejectsSymlinkOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "outside-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	if _, err := resolveWorkspacePath(root, filepath.Join("outside-link", "file.txt")); err == nil {
		t.Fatal("resolveWorkspacePath accepted a symlink outside the workspace")
	}
}

func TestWriteWorkspaceFileRejectsActionableMarkers(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	original := []byte("package main\n// TODO: finish this\n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}

	_, err := writeWorkspaceFile(root, "main.go", contentSHA256(original), []byte("package main\n// GENERATE more code\n"))
	if err == nil {
		t.Fatal("writeWorkspaceFile accepted an actionable comment")
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != string(original) {
		t.Fatalf("file changed after rejected write: %q", got)
	}
}

func TestWriteWorkspaceFileRejectsStaleContent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	original := []byte("package main\n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package main\n// human edit\n"), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := writeWorkspaceFile(root, "main.go", contentSHA256(original), []byte("package main\nfunc generated() {}\n"))
	if err == nil {
		t.Fatal("writeWorkspaceFile accepted a stale expected hash")
	}
}

func TestWriteWorkspaceFileWritesSentenceCaseComment(t *testing.T) {
	root := t.TempDir()
	result, err := writeWorkspaceFile(root, "nested/main.go", "", []byte("package main\n// Todo: resolved instruction\n"))
	if err != nil {
		t.Fatalf("writeWorkspaceFile returned error: %v", err)
	}
	if result.Size == 0 {
		t.Fatal("writeWorkspaceFile reported an empty write")
	}
	got, err := os.ReadFile(filepath.Join(root, "nested", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if hasActionableComment(string(got)) {
		t.Fatal("written sentence-case comment is still actionable")
	}
}

func TestWriteWorkspaceFileAtomicallyReplacesUnchangedFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	original := []byte("package main\n// old comment\n")
	if err := os.WriteFile(path, original, 0644); err != nil {
		t.Fatal(err)
	}

	updated := []byte("package main\n// Updated comment.\n")
	result, err := writeWorkspaceFile(root, "main.go", contentSHA256(original), updated)
	if err != nil {
		t.Fatalf("writeWorkspaceFile returned error: %v", err)
	}
	if result.Size != len(updated) {
		t.Fatalf("reported size = %d, want %d", result.Size, len(updated))
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(updated) {
		t.Fatalf("file = %q, want %q", got, updated)
	}
}
