package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type SourcemapNode struct {
	Name      string           `json:"name"`
	ClassName string           `json:"className"`
	FilePaths []string         `json:"filePaths,omitempty"`
	Children  []*SourcemapNode `json:"children,omitempty"`
}

func handleSourcemap(outputPath string) error {
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(buildSourcemap(loadConfig(), root), "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal sourcemap: %w", err)
	}

	if outputPath != "" {
		if err := os.WriteFile(outputPath, data, 0644); err != nil {
			return fmt.Errorf("failed to write sourcemap to file: %w", err)
		}
		// Quiet in text mode: luau-lsp runs this and reads the file.
		return emitResult(sourcemapResult{Output: outputPath, Bytes: len(data)})
	}
	// With no file, stdout is the sourcemap itself, which is JSON already.
	fmt.Println(string(data))
	return nil
}

// sourcemapResult is what `chainlink sourcemap -o <file> --json` prints. With
// no file the sourcemap itself goes to stdout.
type sourcemapResult struct {
	Output string `json:"output"`
	Bytes  int    `json:"bytes"`
}

// buildSourcemap maps the project at root as `chainlink serve` would sync it.
// File paths under root are relative to it; package files are absolute.
func buildSourcemap(cfg ProjectConfig, root string) *SourcemapNode {
	// Only names, classes and file paths are needed, so skip reading and
	// transforming script contents.
	b := NewBuilder(cfg, root)
	b.namesOnly = true
	b.populatePlace()

	// The root of the sourcemap is a virtual node representing the project.
	rootNode := &SourcemapNode{
		Name:      filepath.Base(root),
		ClassName: "DataModel",
		FilePaths: []string{"chain.toml"},
	}
	for _, inst := range b.top {
		rootNode.Children = append(rootNode.Children, convertToSourcemapNode(inst))
	}
	return rootNode
}

func convertToSourcemapNode(inst *Instance) *SourcemapNode {
	node := &SourcemapNode{
		Name:      inst.Name,
		ClassName: inst.Class,
	}

	if inst.FilePath != "" {
		node.FilePaths = []string{inst.FilePath}
	}

	for _, child := range inst.Children {
		node.Children = append(node.Children, convertToSourcemapNode(child))
	}

	return node
}
