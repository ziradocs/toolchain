// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// Issue #557: cuando corre el normalizador completo, TablesRule reescribía
// como tabla Markdown tres o más líneas de una fórmula que empiezan con "|"
// ("|a| = 1"), y la fórmula llegaba al AST con un separador "|---|---|" y
// celdas de más. Pasaba con $$, con ~~~math y con un <<math>> que tiene una
// línea vacía adentro. La fórmula llega como se escribió, en los cuatro
// contextos en los que corre el normalizador completo.
func TestFullNormalizerKeepsFormulaLines(t *testing.T) {
	const want = "|a| = 1\n|b| = 2\n|c| = 3"
	for _, form := range []struct{ name, body, want string }{
		{"dollar", "$$\n|a| = 1\n|b| = 2\n|c| = 3\n$$\n\nDespues.\n", want},
		{"tilde fence", "~~~math\n|a| = 1\n|b| = 2\n|c| = 3\n~~~\n\nDespues.\n", want},
		{"angle block", "<<math>>\nx\n\n|a| = 1\n|b| = 2\n|c| = 3\n<<end>>\n\nDespues.\n", "x\n" + want},
	} {
		for _, ctx := range singleCellContexts() {
			t.Run(form.name+"/"+ctx.name, func(t *testing.T) {
				doc, diags := ctx.parse(form.body)
				if doc == nil {
					t.Fatalf("parse failed: %v", diags)
				}
				formulas, tables := formulasAndTables(doc)
				if len(formulas) != 1 || formulas[0] != form.want {
					t.Errorf("formulas = %q, want [%q]", formulas, form.want)
				}
				if tables != 0 {
					t.Errorf("%d tables, want none", tables)
				}
			})
		}
	}
}

// La regla deja una fórmula como está solo donde el parser lee una fórmula:
// al principio de un elemento. Para cada línea que puede ir justo antes de un
// "$$", la tabla de abajo dice si el parser, sin normalizar, lee ahí la
// fórmula; donde la lee, con el normalizador completo llega igual, y donde no
// (el "$$" sigue un párrafo, o está en el cuerpo de un ":::"), la regla
// convierte como antes.
func TestFullNormalizerFormulaAfterEachKindOfLine(t *testing.T) {
	const formula = "|a| = 1\n|b| = 2\n|c| = 3"
	for _, tc := range []struct {
		name, before string
		parsed       bool // el parser, sin normalizar, lee la fórmula
		fixed        bool // con el normalizador completo, la fórmula llega como se escribió
	}{
		{"blank line", "", true, true},
		{"heading", "## H", true, true},
		{"list item", "- uno", true, true},
		{"numbered item", "2. dos", true, true},
		{"lazy list line", "- uno\nsigue", true, true},
		{"quote", "> cita", true, true},
		{"image", "![alt](img.png)", true, true},
		{"table row", "| a | b |", true, true},
		{"row without a closing pipe", "| a | b", true, true},
		{"closed code fence", "```\nx\n```", true, true},
		{"closed note", ":::note\nx\n:::", true, true},
		{"directive", "@center", true, true},
		{"closed formula", "$$\nq\n$$", true, true},
		{"one-line formula", "$$q$$", true, true},
		{"paragraph", "Texto plano.", false, false},
		{"key: value line", "Nombre: Ana", false, false},
		{"one-pipe line", "| a", false, false},
		{"lazy quote line", "> cita\nsigue", false, false},
		{"numbered line in a paragraph", "Texto\n2. dos", false, false},
		{"plain line below a table row", "| a | b |\nsigue", false, false},
		{"note body", ":::note", false, false},
		{"inline HTML", "<div>x</div>", false, false},
		// Hasta la siguiente línea vacía, lo que sigue a una etiqueta ya era
		// un bloque especial para la regla.
		{"closing <<end>>", "<<mermaid>>\ngraph TD\n<<end>>", true, true},
	} {
		for _, ctx := range []struct{ name, prefix, file string }{
			{"slides auto", "---\ntitle: T\n---\n\n# S\n\nIntro.\n\n", "s.slidelang"},
			{"document without frontmatter", "# S\n\nIntro.\n\n", "d.md"},
		} {
			t.Run(tc.name+"/"+ctx.name, func(t *testing.T) {
				src := ctx.prefix + tc.before + "\n$$\n" + formula + "\n$$\n"
				parse := func(normalize bool) *ast.AST {
					p := New(util.NewNoop())
					p.SetNormalization(normalize)
					var doc *ast.AST
					if strings.HasSuffix(ctx.file, ".slidelang") {
						doc, _ = p.Parse(src, ctx.file)
					} else {
						doc, _ = p.ParseDocument(src, ctx.file)
					}
					if doc == nil {
						t.Fatalf("parse failed:\n%s", src)
					}
					return doc
				}
				raw, _ := formulasAndTables(parse(false))
				if got := contains(raw, formula); got != tc.parsed {
					t.Fatalf("without normalizing, the parser reads the formula: %v, want %v (formulas %q)", got, tc.parsed, raw)
				}
				normalized, tables := formulasAndTables(parse(true))
				if got := contains(normalized, formula); got != tc.fixed {
					t.Errorf("with the full normalizer, the formula is kept: %v, want %v (formulas %q)", got, tc.fixed, normalized)
				}
				if !tc.fixed && !tc.parsed && tables == 0 {
					t.Errorf("with the full normalizer, the lines are not a table: the rule did not convert as before")
				}
			})
		}
	}
}

func formulasAndTables(doc *ast.AST) ([]string, int) {
	var formulas []string
	tables := 0
	_ = ast.Walk(doc, func(n ast.Node) error {
		switch e := n.(type) {
		case *ast.MathElement:
			formulas = append(formulas, e.Content)
		case *ast.TableElement:
			tables++
		case *ast.SpecialBlockElement:
			// El cuerpo de un ":::" lleva su tabla en Elements o en Content.
			if strings.Contains(e.Content, "| a | = 1 |") {
				tables++
			}
		}
		return nil
	})
	return formulas, tables
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
