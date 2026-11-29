// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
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

// Con el normalizador completo, las fórmulas son las que el parser lee sin
// normalizar: después de un ":::" cuyo bloque termina en un "<<end>>" pegado a
// su ":::" de cierre, también en una lámina o sección posterior, y con
// math-source-v1 donde el cierre literal y el de siempre difieren (#566).
func TestFullNormalizerFormulasAsTheParserReadsThem(t *testing.T) {
	const formula = "$$\nf: A \\to B\ng: B \\to C\nh: C \\to D\n$$\n\nDespués.\n"
	const literal = "---\nast_capabilities:\n  - math-source-v1\n---\n# Action Items\n"
	for _, tc := range []struct{ name, body string }{
		{"grid with a chart", "::: grid\n::: column\nTexto.\n:::\n::: column\n<<chart>>\ntype: bar\ndata:\n  labels: [a, b]\n  values: [1, 2]\n<<end>>\n:::\n:::\n\n## Dos\n\n" + formula},
		{"grid with a mermaid", "::: grid\n::: column\n<<mermaid>>\ngraph TD\n  A --> B\n<<end>>\n:::\n:::\n\n## Dos\n\n" + formula},
		{"note with a mermaid", ":::note\n<<mermaid>>\ngraph TD\n  A --> B\n<<end>>\n:::\n\n## Dos\n\n" + formula},
		{"note with a formula", ":::note\n<<math>>\nx\n<<end>>\n:::\n\n" + formula},
		{"grid, then a later block", "::: grid\n::: column\n<<chart>>\ntype: bar\ndata:\n  labels: [a, b]\n  values: [1, 2]\n<<end>>\n:::\n:::\n\n# Dos\n\n" + formula},
	} {
		for _, ctx := range []struct{ name, prefix, file string }{
			{"slides auto", "---\ntitle: T\n---\n\n# S\n\n", "s.slidelang"},
			{"document without frontmatter", "# S\n\n", "d.md"},
		} {
			t.Run(tc.name+"/"+ctx.name, func(t *testing.T) {
				assertFormulasAsParsed(t, ctx.prefix+tc.body, ctx.file)
			})
		}
	}
	for name, src := range map[string]string{
		"literal one-line formula with trailing spaces":  literal + "$$ x $$  \nk0: 1\nk1: 2\nk2: 3\n$$\n",
		"literal closing line with trailing spaces":      literal + "$$\nk0: 1\nk1: 2\nk2: 3 $$  \n\nTexto.\n$$\ny\n$$\n",
		"literal bare closing line with trailing spaces": literal + "$$\nk0: 1\nk1: 2\nk2: 3\n$$   \n\nTexto.\n",
		"literal $$$$": literal + "$$$$\nk0: 1\nk1: 2\nk2: 3\n\n$$\ny\n$$\n",
	} {
		t.Run(name, func(t *testing.T) {
			assertFormulasAsParsed(t, src, "d.doclang")
		})
	}
	// En una presentación en modo auto, el cuerpo se normaliza sin el
	// frontmatter que declara math-source-v1: el parser se lo pasa a la regla.
	t.Run("literal one-line formula with trailing spaces in slides", func(t *testing.T) {
		assertFormulasAsParsed(t, "---\ntitle: T\nast_capabilities:\n  - math-source-v1\n---\n\n# S\n\n$$ x $$  \nk0: 1\nk1: 2\nk2: 3\n$$\n", "s.slidelang")
	})
}

func assertFormulasAsParsed(t *testing.T, src, file string) {
	t.Helper()
	parse := func(normalize bool) []string {
		p := New(util.NewNoop())
		p.SetNormalization(normalize)
		var doc *ast.AST
		if strings.HasSuffix(file, ".slidelang") {
			doc, _ = p.Parse(src, file)
		} else {
			doc, _ = p.ParseDocument(src, file)
		}
		if doc == nil {
			t.Fatalf("parse failed:\n%s", src)
		}
		formulas, _ := formulasAndTables(doc)
		return formulas
	}
	raw, normalized := parse(false), parse(true)
	if len(raw) == 0 {
		t.Fatalf("without normalizing, the parser reads no formula:\n%s", src)
	}
	if strings.Join(normalized, "\x00") != strings.Join(raw, "\x00") {
		t.Errorf("with the full normalizer the formulas are %q, want %q as the parser reads them", normalized, raw)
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

// Un documento con math-source-v1 y CRLF compila como su versión LF: con el
// front matter reconocido en "---\r", la regla de tablas y MathParser cierran
// el bloque en "k2: 2 $$\r" igual que en "k2: 2 $$". Antes el parser no lo
// cerraba y daba "literal math requires a closing delimiter" (#566). Las
// líneas con texto de la fórmula conservan su "\r".
func TestLiteralMathCRLFMatchesLF(t *testing.T) {
	const lf = "---\nast_capabilities:\n  - math-source-v1\n---\n# Action Items\n$$\nk0: 0\nk1: 1\nk2: 2 $$\n\nTexto.\n$$\ny\n$$\n"
	parse := func(src string) ([]string, []string) {
		doc, diags := New(util.NewNoop()).ParseDocument(src, "d.md")
		var errs []string
		for _, d := range diags {
			if d.Severity == diagnostics.Error {
				errs = append(errs, d.Message)
			}
		}
		if doc == nil {
			t.Fatalf("parse failed: %v", diags)
		}
		formulas, _ := formulasAndTables(doc)
		return formulas, errs
	}
	want, errs := parse(lf)
	if len(errs) != 0 {
		t.Fatalf("LF: errors %q", errs)
	}
	got, errs := parse(strings.ReplaceAll(lf, "\n", "\r\n"))
	if len(errs) != 0 {
		t.Fatalf("CRLF: errors %q", errs)
	}
	for i := range got {
		got[i] = strings.ReplaceAll(got[i], "\r", "")
	}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("CRLF formulas %q, want the LF ones %q", got, want)
	}
}
