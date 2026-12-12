package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

type readFileArgs struct {
	Path string `json:"path" jsonschema:"Relative or absolute path inside the current workspace."`
}

type readFileResult struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	SHA256  string `json:"sha256"`
	Exists  bool   `json:"exists"`
}

type writeFileArgs struct {
	Path         string `json:"path" jsonschema:"Relative or absolute path inside the current workspace."`
	ExpectedHash string `json:"expected_sha256" jsonschema:"SHA-256 returned by read_file. Use an empty string only when read_file reported exists=false."`
	Content      string `json:"content" jsonschema:"Complete file content to write."`
}

type writeFileResult struct {
	Path string `json:"path"`
	Size int    `json:"size"`
}

func buildWorkspaceTools(workspaceRoot string) (tool.Tool, tool.Tool, error) {
	root, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	root = filepath.Clean(root)

	readTool, err := functiontool.New(
		functiontool.Config{
			Name:        "read_file",
			Description: "Read a text file inside the current workspace. Returns a SHA-256 hash for safe write-back; a missing file is reported with exists=false.",
		},
		func(_ agent.Context, args readFileArgs) (readFileResult, error) {
			target, err := resolveWorkspacePath(root, args.Path)
			if err != nil {
				return readFileResult{}, err
			}
			content, err := os.ReadFile(target)
			if err != nil {
				if os.IsNotExist(err) {
					return readFileResult{Path: target, Exists: false}, nil
				}
				return readFileResult{}, fmt.Errorf("read %q: %w", args.Path, err)
			}
			return readFileResult{
				Path:    target,
				Content: string(content),
				SHA256:  contentSHA256(content),
				Exists:  true,
			}, nil
		})
	if err != nil {
		return nil, nil, fmt.Errorf("create read_file tool: %w", err)
	}

	writeTool, err := functiontool.New(
		functiontool.Config{
			Name:        "write_file",
			Description: "Atomically write complete text content inside the current workspace. Requires the expected_sha256 from read_file (empty only for a file reported as missing). Refuses stale edits and actionable comments in watched source files.",
		},
		func(_ agent.Context, args writeFileArgs) (writeFileResult, error) {
			return writeWorkspaceFile(root, args.Path, args.ExpectedHash, []byte(args.Content))
		})
	if err != nil {
		return nil, nil, fmt.Errorf("create write_file tool: %w", err)
	}

	return readTool, writeTool, nil
}

func writeWorkspaceFile(root, requested, expectedHash string, content []byte) (writeFileResult, error) {
	target, err := resolveWorkspacePath(root, requested)
	if err != nil {
		return writeFileResult{}, err
	}
	if isWatchedSourcePath(target) && hasActionableComment(string(content)) {
		return writeFileResult{}, fmt.Errorf("refusing to write %q: actionable comments must be resolved or rewritten without a leading uppercase marker (TODO, FIX, DEBUG, GENERATE, or @ai)", requested)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return writeFileResult{}, fmt.Errorf("create parent directory for %q: %w", requested, err)
	}

	current, err := os.ReadFile(target)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return writeFileResult{}, fmt.Errorf("read current file %q: %w", requested, err)
	}
	if !exists && expectedHash != "" {
		return writeFileResult{}, fmt.Errorf("refusing to write %q: file no longer exists; reread it before retrying", requested)
	}
	if exists && (expectedHash == "" || contentSHA256(current) != expectedHash) {
		return writeFileResult{}, fmt.Errorf("refusing to write %q: file changed since it was read; reread it and reconcile before retrying", requested)
	}

	mode := os.FileMode(0644)
	if info, err := os.Stat(target); err == nil {
		mode = info.Mode().Perm()
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".copilot-write-*")
	if err != nil {
		return writeFileResult{}, fmt.Errorf("create temporary file for %q: %w", requested, err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return writeFileResult{}, fmt.Errorf("set permissions for %q: %w", requested, err)
	}
	if _, err := temp.Write(content); err != nil {
		temp.Close()
		return writeFileResult{}, fmt.Errorf("write temporary file for %q: %w", requested, err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return writeFileResult{}, fmt.Errorf("sync temporary file for %q: %w", requested, err)
	}
	if err := temp.Close(); err != nil {
		return writeFileResult{}, fmt.Errorf("close temporary file for %q: %w", requested, err)
	}

	latest, err := os.ReadFile(target)
	if exists {
		if err != nil || contentSHA256(latest) != expectedHash {
			return writeFileResult{}, fmt.Errorf("refusing to write %q: file changed during the write; reread it and reconcile before retrying", requested)
		}
	} else if err == nil {
		return writeFileResult{}, fmt.Errorf("refusing to write %q: file was created during the write; reread it and reconcile before retrying", requested)
	} else if !os.IsNotExist(err) {
		return writeFileResult{}, fmt.Errorf("check current file %q before write: %w", requested, err)
	}

	if err := os.Rename(tempPath, target); err != nil {
		return writeFileResult{}, fmt.Errorf("replace %q atomically: %w", requested, err)
	}
	return writeFileResult{Path: target, Size: len(content)}, nil
}

func contentSHA256(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func isWatchedSourcePath(path string) bool {
	switch filepath.Ext(path) {
	case ".go", ".svelte", ".ts", ".js", ".css":
		return true
	default:
		return false
	}
}

func resolveWorkspacePath(root, requested string) (string, error) {
	if strings.TrimSpace(requested) == "" {
		return "", fmt.Errorf("path cannot be empty")
	}

	target := requested
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	target = filepath.Clean(target)

	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", requested, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q is outside the workspace", requested)
	}

	if existing, err := filepath.EvalSymlinks(target); err == nil {
		target = existing
		rel, err = filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return "", fmt.Errorf("path %q resolves outside the workspace", requested)
		}
	} else {
		parent := filepath.Dir(target)
		for {
			if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
				relativeParent, err := filepath.Rel(root, resolvedParent)
				if err != nil || relativeParent == ".." || strings.HasPrefix(relativeParent, ".."+string(filepath.Separator)) || filepath.IsAbs(relativeParent) {
					return "", fmt.Errorf("path %q resolves outside the workspace", requested)
				}
				remainder, err := filepath.Rel(parent, target)
				if err != nil {
					return "", fmt.Errorf("resolve path %q: %w", requested, err)
				}
				target = filepath.Join(resolvedParent, remainder)
				break
			}
			next := filepath.Dir(parent)
			if next == parent {
				break
			}
			parent = next
		}
	}

	return target, nil
}
