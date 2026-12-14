package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRepositoryReadme(t *testing.T) {
	root := t.TempDir()
	want := "# Project guide\n"
	if err := os.WriteFile(filepath.Join(root, readmeFileName), []byte(want), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := loadRepositoryReadme(root)
	if err != nil {
		t.Fatalf("loadRepositoryReadme returned error: %v", err)
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLoadRepositoryReadmeRejectsOversizedFile(t *testing.T) {
	root := t.TempDir()
	content := strings.Repeat("x", maximumReadmeLen+1)
	if err := os.WriteFile(filepath.Join(root, readmeFileName), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRepositoryReadme(root); err == nil {
		t.Fatal("loadRepositoryReadme accepted an oversized README")
	}
}

func TestUpdateRepositoryReadmeRequiresCurrentHash(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, readmeFileName)
	current := []byte("# Current guide\n")
	if err := os.WriteFile(path, current, 0644); err != nil {
		t.Fatal(err)
	}

	updated := []byte("# Updated guide\n")
	result, err := updateRepositoryReadme(root, contentSHA256(current), updated)
	if err != nil {
		t.Fatalf("updateRepositoryReadme returned error: %v", err)
	}
	if result.Path != path {
		t.Fatalf("updated path = %q, want %q", result.Path, path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(updated) {
		t.Fatalf("README = %q, want %q", got, updated)
	}

	if _, err := updateRepositoryReadme(root, contentSHA256(current), []byte("# Stale write\n")); err == nil {
		t.Fatal("updateRepositoryReadme accepted a stale hash")
	}
}

func TestUpdateRepositoryReadmeRejectsEmptyContent(t *testing.T) {
	if _, err := updateRepositoryReadme(t.TempDir(), "", nil); err == nil {
		t.Fatal("updateRepositoryReadme accepted empty content")
	}
}
