// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"io"
	"path/filepath"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// Los documentos de referencia de llm-kit compilan con doclang build, para que
// la CI vea cuando uno deja de hacerlo. Son Markdown sin frontmatter, que
// slidelang no lee (una presentación exige el "---" del frontmatter), así que
// se compilan como documentos. elements.md dejó de compilar cuando sus cercas
// de cuatro backticks empezaron a cerrar donde deben: la prosa que quedó a la
// vista trae `\ref{...}` dentro de un code span, que xref resolvía igual.
func TestLLMKitReferenceDocumentsBuild(t *testing.T) {
	if !coreReadsFencesAndCodeRefs() {
		t.Skip("this core reads a four-backtick fence or a \\ref inside a code span the earlier way")
	}
	files, err := filepath.Glob(filepath.Join("..", "..", "..", "llm-kit", "reference", "*.md"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no llm-kit reference documents found: %v", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			cmd := NewBuildCommand(nil, nil, nil, nil, nil)
			cmd.SetArgs([]string{file, "--format", "html", "--output", t.TempDir(), "--log-level", "error"})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			if err := cmd.Execute(); err != nil {
				t.Errorf("doclang build %s: %v", file, err)
			}
		})
	}
}

// coreReadsFencesAndCodeRefs dice si el core con el que se compila cierra una
// cerca de cuatro backticks en su ```` y deja literal un \ref dentro de un
// code span. Con el core publicado anterior a esa regla, la prueba se salta.
func coreReadsFencesAndCodeRefs() bool {
	doc, _ := parser.New(util.NewNoop()).ParseDocument("# A\n\n````md\n```\nx\n```\n````\n\nTexto `\\ref{nada}`.\n", "probe.md")
	if doc == nil || len(doc.ContentBlocks) == 0 || len(doc.ContentBlocks[0].Elements) < 2 {
		return false
	}
	if code, ok := doc.ContentBlocks[0].Elements[0].(*ast.CodeElement); !ok || code.Content != "```\nx\n```" {
		return false
	}
	_, err := xref.Transform(doc)
	return err == nil
}
