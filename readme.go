package main

import (
	"fmt"
	"os"
	"path/filepath"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
)

const (
	readmeFileName   = "README.md"
	maximumReadmeLen = 64 * 1024
)

type updateReadmeArgs struct {
	ExpectedHash string `json:"expected_sha256" jsonschema:"SHA-256 returned by read_file for README.md."`
	Content      string `json:"content" jsonschema:"Complete updated README.md content."`
}

func loadRepositoryReadme(workspaceRoot string) (string, error) {
	readmePath := filepath.Join(workspaceRoot, readmeFileName)
	content, err := os.ReadFile(readmePath)
	if err != nil {
		return "", fmt.Errorf("read repository guide %s: %w", readmeFileName, err)
	}
	if len(content) > maximumReadmeLen {
		return "", fmt.Errorf("%s is %d bytes; maximum startup context is %d bytes", readmeFileName, len(content), maximumReadmeLen)
	}
	return string(content), nil
}

func buildUpdateReadmeTool(workspaceRoot string) (tool.Tool, error) {
	root, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace root: %w", err)
	}
	root = filepath.Clean(root)

	return functiontool.New(
		functiontool.Config{
			Name:        "update_readme",
			Description: "Update the repository's README.md after a material workflow, tool, configuration, layout, setup, or contributor-guidance change. First use read_file on README.md and pass its exact sha256. Supply the complete replacement document. Do not use for routine internal changes.",
		},
		func(_ agent.Context, args updateReadmeArgs) (writeFileResult, error) {
			return updateRepositoryReadme(root, args.ExpectedHash, []byte(args.Content))
		},
	)
}

func updateRepositoryReadme(root, expectedHash string, content []byte) (writeFileResult, error) {
	if len(content) == 0 {
		return writeFileResult{}, fmt.Errorf("README content cannot be empty")
	}
	if len(content) > maximumReadmeLen {
		return writeFileResult{}, fmt.Errorf("README content exceeds the %d byte limit", maximumReadmeLen)
	}
	return writeWorkspaceFile(root, readmeFileName, expectedHash, content)
}
