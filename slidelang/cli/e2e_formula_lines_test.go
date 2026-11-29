// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
)

// coreKeepsFormulaLines dice si el core con el que se compila deja como se
// escribieron las líneas "|a| = 1" de un bloque $$ en una presentación en
// modo auto cuyo cuerpo empieza con "# " (ahí corre el normalizador
// completo). Contra un core publicado que todavía las reescribe como tabla,
// la prueba de abajo se salta. La guarda pregunta lo mismo que la prueba
// afirma, así que con GOWORK=off no prueba nada: la cubre el job que compila
// contra el core del árbol. Se quita cuando slidelang requiera un core
// publicado con el arreglo.
func coreKeepsFormulaLines() bool {
	doc, _ := parser.New(nil).Parse("---\ntitle: T\n---\n\n# S\n\n$$\n|a| = 1\n|b| = 2\n|c| = 3\n$$\n", "s.slidelang")
	kept := false
	_ = ast.Walk(doc, func(n ast.Node) error {
		if m, ok := n.(*ast.MathElement); ok {
			kept = m.Content == "|a| = 1\n|b| = 2\n|c| = 3"
		}
		return nil
	})
	return kept
}

// Issue #557: en una presentación sin `mode:` (modo auto), un bloque $$ con
// tres líneas que empiezan con "|" llega al AST de `build --format json` como
// se escribió, sin tabla, y `fmt` lo escribe en lugar de terminar con
// "legacy math cannot preserve whitespace".
func TestE2E_FormulaLinesStartingWithPipe(t *testing.T) {
	if !coreKeepsFormulaLines() {
		t.Skip("this core rewrites formula lines as a table when the full normalizer runs")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "d.slidelang")
	if err := os.WriteFile(in, []byte("---\ntitle: \"D\"\n---\n\n# Resultados\n\n$$\n|a| = 1\n|b| = 2\n|c| = 3\n$$\n\nDespues.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := runCLI(t, Options{}, []string{"build", in, "--format", "json", "--output", out}); err != nil {
		t.Fatalf("build: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "d.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		ContentBlocks []struct {
			Elements []struct {
				Type    string `json:"type"`
				Content string `json:"content"`
			} `json:"elements"`
		} `json:"contentBlocks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("AST: %v", err)
	}
	var types, formulas []string
	for _, block := range doc.ContentBlocks {
		for _, el := range block.Elements {
			types = append(types, el.Type)
			if el.Type == "math" {
				formulas = append(formulas, el.Content)
			}
		}
	}
	if len(formulas) != 1 || formulas[0] != "|a| = 1\n|b| = 2\n|c| = 3" || strings.Contains(strings.Join(types, " "), "table") {
		t.Errorf("elements %q, formulas %q: want one formula as written and no table", types, formulas)
	}
	if err := runCLI(t, Options{}, []string{"fmt", in, "--write"}); err != nil {
		t.Fatalf("fmt: %v", err)
	}
	src, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "|a| = 1\n") || !strings.Contains(string(src), "|c| = 3\n") || strings.Contains(string(src), "---|") {
		t.Errorf("fmt did not keep the formula lines:\n%s", src)
	}
}
