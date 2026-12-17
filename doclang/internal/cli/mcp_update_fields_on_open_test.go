// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPExportUpdateFieldsOnOpen(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		tocDirty    int
		footerDirty int
	}{
		{name: "default", tocDirty: 1, footerDirty: 2},
		{name: "bare", args: []string{"--update-fields-on-open"}, tocDirty: 1, footerDirty: 2},
		{name: "true", args: []string{"--update-fields-on-open=true"}, tocDirty: 1, footerDirty: 2},
		{name: "false", args: []string{"--update-fields-on-open=false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte(updateFieldsFixture), 0o644); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			args := append([]string{"-test.run=^TestMCPExportStdioProcess$", "--", "--root", dir}, tc.args...)
			cmd := exec.CommandContext(ctx, os.Args[0], args...)
			cmd.Env = append(cmd.Environ(), "DOCLANG_TEST_MCP_STDIO=1")
			cmd.Stderr = os.Stderr
			client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
			session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd}, nil)
			if err != nil {
				t.Fatalf("connect to MCP over stdio: %v", err)
			}
			defer func() {
				if err := session.Close(); err != nil {
					t.Errorf("close MCP session: %v", err)
				}
			}()
			result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "export",
				Arguments: map[string]any{"path": "doc.md", "format": "docx", "toc": true},
			})
			if err != nil {
				t.Fatalf("call export: %v", err)
			}
			if result.IsError {
				t.Fatalf("export failed: %+v", result.Content)
			}

			parts := readDOCXParts(t, filepath.Join(dir, "doc.docx"))
			buildParts := buildDOCXParts(t, tc.args...)
			for _, name := range []string{"word/document.xml", "word/footer1.xml", "word/settings.xml"} {
				if parts[name] == "" || parts[name] != buildParts[name] {
					t.Errorf("%s: MCP export differs from build", name)
				}
			}
			if n := strings.Count(parts["word/document.xml"], `w:dirty="true"`); n != tc.tocDirty {
				t.Errorf("TOC dirty fields: got %d, want %d", n, tc.tocDirty)
			}
			if n := strings.Count(parts["word/footer1.xml"], `w:dirty="true"`); n != tc.footerDirty {
				t.Errorf("footer (PAGE, NUMPAGES) dirty fields: got %d, want %d", n, tc.footerDirty)
			}
			if strings.Contains(parts["word/settings.xml"], "w:updateFields") {
				t.Error("settings.xml requests a global field update")
			}
		})
	}
}

// Run the actual Cobra command in a subprocess so stdout carries only MCP frames.
func TestMCPExportStdioProcess(t *testing.T) {
	if os.Getenv("DOCLANG_TEST_MCP_STDIO") != "1" {
		return
	}
	cmd := NewMCPCommand()
	cmd.SetArgs(flag.Args())
	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
