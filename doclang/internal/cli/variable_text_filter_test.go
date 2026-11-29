// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
)

// coreWritesVariablesAsText dice si el core con el que se compila escribe un
// float64 entero sin exponente (issue #560). Contra un core publicado que todavía no lo hace, la prueba de
// abajo se salta; la cubre el job que compila contra el core del árbol.
func coreWritesVariablesAsText() bool {
	fm := &ast.FrontMatterNode{Variables: map[string]interface{}{"n": float64(1000000)}}
	return fmt.Sprintf("%v", fm.BuildVariables()["n"]) == "1000000"
}

var variableTextNonce = regexp.MustCompile(`nonce(-|=")[A-Za-z0-9+/=]+`)

// El caso del issue #560 por `doclang build`: con un --filter que copia la
// entrada, el HTML, el Markdown y el DOCX son los de sin filtro, y el título,
// el id, el encabezado y el párrafo escriben 1000000, 0.00001 y 2026-01-01.
// Antes, sin filtro salía n-1000000-1e-05-2026-01-01-000000-0000-utc y con
// filtro n-1e06-1e-05-2026-01-01t000000z.
func TestRunBuild_VariableTextSameWithFilter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("el filtro es un script de sh")
	}
	if !coreWritesVariablesAsText() {
		t.Skip("this core does not write variable values as text yet")
	}
	dir := t.TempDir()
	src := "---\ntitle: T\nvariables:\n  n: 1000000\n  f: 0.00001\n  d: 2026-01-01\n---\n# T\n\n" +
		"# N {{n}} {{f}} {{d}}\n\n## Sub {{n}} {{d}}\n\nValor: {{n}}, {{f}}, {{d}}.\n\n[ir](#n-1000000-000001-2026-01-01)\n"
	if err := os.WriteFile(filepath.Join(dir, "vars.doclang"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	filter := filepath.Join(dir, "passthru.sh")
	if err := os.WriteFile(filter, []byte("#!/bin/sh\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	build := func(format string, withFilter bool) string {
		t.Helper()
		out := filepath.Join(dir, fmt.Sprintf("out-%s-%v", format, withFilter))
		args := []string{filepath.Join(dir, "vars.doclang"), "--format", format, "--output", out}
		if withFilter {
			args = append(args, "--filter", filter)
		}
		cmd := NewBuildCommand(nil, nil, nil, nil, nil)
		cmd.SetArgs(args)
		cmd.SilenceUsage = true
		cmd.SilenceErrors = true
		if err := cmd.Execute(); err != nil {
			t.Fatalf("build %s (filter %v): %v", format, withFilter, err)
		}
		ext := map[string]string{"html": ".html", "markdown": ".md", "docx": ".docx"}[format]
		data, err := os.ReadFile(filepath.Join(out, "vars"+ext))
		if err != nil {
			t.Fatal(err)
		}
		if format != "docx" {
			return variableTextNonce.ReplaceAllString(string(data), "nonce")
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range zr.File {
			if f.Name == "word/document.xml" {
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				_ = rc.Close()
				return string(b)
			}
		}
		t.Fatal("no word/document.xml")
		return ""
	}

	want := map[string][]string{
		"html": {
			`<h1 id="n-1000000-000001-2026-01-01">`,
			`N 1000000 0.00001 2026-01-01</h1>`,
			`>Sub 1000000 2026-01-01</h2>`,
			`<p>Valor: 1000000, 0.00001, 2026-01-01.</p>`,
		},
		"markdown": {"{#n-1000000-000001-2026-01-01}", "[ir](#n-1000000-000001-2026-01-01)"},
		"docx":     {"N 1000000 0.00001 2026-01-01<", ">Sub 1000000 2026-01-01<", ">Valor: 1000000, 0.00001, 2026-01-01.<"},
	}
	for _, format := range []string{"html", "markdown", "docx"} {
		plain, filtered := build(format, false), build(format, true)
		if plain != filtered {
			t.Errorf("%s differs with the filter", format)
		}
		for _, w := range want[format] {
			if !strings.Contains(plain, w) {
				t.Errorf("%s: no %q", format, w)
			}
		}
	}
}
