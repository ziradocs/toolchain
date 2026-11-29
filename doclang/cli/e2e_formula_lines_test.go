// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
)

// coreKeepsFormulaLines dice si el core con el que se compila deja como se
// escribieron las líneas "|a| = 1" de un bloque $$ cuando corre el
// normalizador completo (un documento sin frontmatter que empieza con "# ").
// Contra un core publicado que todavía las reescribe como tabla, la prueba de
// abajo se salta. La guarda pregunta lo mismo que la prueba afirma, así que
// con GOWORK=off no prueba nada: la cubre el job que compila contra el core
// del árbol. Se quita cuando doclang requiera un core publicado con el
// arreglo.
func coreKeepsFormulaLines() bool {
	doc, _ := parser.New(nil).ParseDocument("# S\n\n$$\n|a| = 1\n|b| = 2\n|c| = 3\n$$\n", "d.md")
	kept := false
	_ = ast.Walk(doc, func(n ast.Node) error {
		if m, ok := n.(*ast.MathElement); ok {
			kept = m.Content == "|a| = 1\n|b| = 2\n|c| = 3"
		}
		return nil
	})
	return kept
}

// Issue #557: un bloque $$ con tres líneas que empiezan con "|" sale en el
// Markdown como se escribió, sin un separador "|---|---|", y `fmt` lo
// escribe en lugar de terminar con "legacy math cannot preserve whitespace",
// en los dos documentos en los que corre el normalizador completo.
func TestE2E_FormulaLinesStartingWithPipe(t *testing.T) {
	if !coreKeepsFormulaLines() {
		t.Skip("this core rewrites formula lines as a table when the full normalizer runs")
	}
	const formula = "$$\n|a| = 1\n|b| = 2\n|c| = 3\n$$\n"
	for _, tc := range []struct{ name, src, ext string }{
		{"markdown without frontmatter", "# S\n\n" + formula, ".md"},
		// "Action Items" hace puntuar al detector aunque haya frontmatter.
		{"doclang with frontmatter", "---\ntitle: \"D\"\n---\n\n# Action Items\n\n" + formula, ".doclang"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			in := filepath.Join(dir, "d"+tc.ext)
			if err := os.WriteFile(in, []byte(tc.src), 0o600); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(dir, "out")
			if err := runCLI(t, Options{Name: "doclang", Version: "test"}, []string{"build", in, "--format", "markdown", "--output", out}); err != nil {
				t.Fatalf("build: %v", err)
			}
			md, err := os.ReadFile(filepath.Join(out, "d.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(md), formula) || strings.Contains(string(md), "---|") {
				t.Errorf("the Markdown does not carry the formula as written:\n%s", md)
			}
			if err := runCLI(t, Options{Name: "doclang", Version: "test"}, []string{"fmt", in, "--write"}); err != nil {
				t.Fatalf("fmt: %v", err)
			}
			src, err := os.ReadFile(in)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(src), "|a| = 1\n") || !strings.Contains(string(src), "|c| = 3\n") || strings.Contains(string(src), "---|") {
				t.Errorf("fmt did not keep the formula lines:\n%s", src)
			}
		})
	}
}
