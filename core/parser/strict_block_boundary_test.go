// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/util"
)

// El separador de láminas de una presentación strict lee como SLIDE más que
// el "SLIDE " de columna 0: una línea sangrada menos de dos espacios
// (" SLIDE", "\tSLIDE") o con otro espacio Unicode después de la palabra
// (no-break space, em space, VT, FF). Varios elementos se tragaban esa línea
// como texto y la lámina siguiente se perdía sin diagnóstico. Ahora esa
// línea es el límite de bloque para todos (elements.OpensStrictBlock): la
// fuente se lee igual que con el SLIDE escrito en columna 0.

// slideLineForms son las formas de la línea SLIDE que el separador lee y que
// no son el "SLIDE " de columna 0.
var slideLineForms = map[string]string{
	"un espacio":     " SLIDE content",
	"tab":            "\tSLIDE content",
	"espacio y tab":  " \tSLIDE content",
	"no-break space": "SLIDE content",
	"em space":       "SLIDE content",
	"VT":             "SLIDE\vcontent",
	"FF":             "SLIDE\fcontent",
	"NBSP antes":     " SLIDE content",
}

// slideBoundaryBodies son elementos que se tragaban alguna de esas formas.
var slideBoundaryBodies = map[string]string{
	"QUOTE":                "  QUOTE\n    Una cita.\n",
	"QUOTE con autor":      "  QUOTE\n    Una cita.\n    AUTHOR: Ana\n",
	"@notes":               "  @notes\n    una nota\n",
	":::note sin cerrar":   "  :::note\n  hola\n",
	":::note{typed} abier": "  :::note{typed}\n  TEXT\n    hola\n",
	"<<plantuml>> abierto": "  <<plantuml>>\n    @startuml\n    A -> B\n",
	"<<math>> abierto":     "  <<math>>\n    x^2\n",
	"TEXT":                 "  TEXT\n    hola\n",
	"CODE":                 "  CODE python\n    x = 1\n",
	"<<mermaid>>":          "  <<mermaid>>\n    graph TD\n      A-->B\n",
	"<<metric>>":           "  <<metric>>\n    value: 10\n",
	"<<quiz>>":             "  <<quiz>>\n    question: q\n",
	"<<poll>>":             "  <<poll>>\n    question: q\n",
	"TEXT vacío":           "  TEXT\n",
	"POINTS vacío":         "  POINTS\n",
	"CHECKLIST vacío":      "  CHECKLIST\n",
	"IMAGE sin cuerpo":     "  IMAGE \"a.png\"\n",
	"TABLE vacío":          "  TABLE\n",
	"<<grid>> sin <<end>>": "  <<grid>>\n    <<column>>\n      a\n",
}

// canonicalSlideErrors son los errores con su línea; en el mensaje, la forma
// de la línea SLIDE se escribe como "SLIDE content", porque un mensaje que la
// cita la cita como está escrita.
func canonicalSlideErrors(diags []diagnostics.Diagnostic, form string) []string {
	var out []string
	for _, d := range diags {
		if d.IsError() {
			msg := strings.ReplaceAll(d.Message, strings.TrimSpace(form), "SLIDE content")
			out = append(out, strings.Repeat("+", d.Position.Line)+msg)
		}
	}
	return out
}

func TestStrictSlideLine_EndsEveryElementLikeColumnZero(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	rest := "\n  title: \"B\"\n  TEXT\n    fin\n"
	for bodyName, body := range slideBoundaryBodies {
		for formName, form := range slideLineForms {
			t.Run(bodyName+"/"+formName, func(t *testing.T) {
				src := head + body + form + rest
				canonical := head + body + "SLIDE content" + rest
				doc, diags := New(util.NewNoop()).Parse(src, "s.slidelang")
				noInternalError(t, diags)
				want, wantDiags := New(util.NewNoop()).Parse(canonical, "s.slidelang")
				if want == nil || len(want.ContentBlocks) != 2 || want.ContentBlocks[1].Title != "B" {
					t.Fatalf("the canonical source should give slides A and B, got %+v", want)
				}
				if got, exp := astWithoutPositions(t, doc), astWithoutPositions(t, want); !reflect.DeepEqual(got, exp) {
					t.Errorf("AST differs from the same source with SLIDE at column 0:\n got %v\nwant %v", got, exp)
				}
				if got, exp := canonicalSlideErrors(diags, form), canonicalSlideErrors(wantDiags, "SLIDE content"); !reflect.DeepEqual(got, exp) {
					t.Errorf("errors differ from the same source with SLIDE at column 0:\n got %q\nwant %q", got, exp)
				}
			})
		}
	}
}

// Lo que no es una línea SLIDE sigue siendo del elemento: sangrada dos
// espacios o más, o una palabra que solo empieza con SLIDE.
func TestStrictSlideLine_IndentedOrGluedWordIsNotABoundary(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	for _, tc := range []struct{ name, body, want string }{
		{"QUOTE, dos espacios", "  QUOTE\n    cita\n  SLIDE content\n", "cita\nSLIDE content"},
		{"QUOTE, cuatro espacios", "  QUOTE\n    cita\n    SLIDE content\n", "cita\nSLIDE content"},
		{"QUOTE, SLIDEfoo", "  QUOTE\n    cita\nSLIDEfoo\n", "cita\nSLIDEfoo"},
		{"QUOTE, SLIDEfoo con un espacio", "  QUOTE\n    cita\n SLIDEfoo\n", "cita\nSLIDEfoo"},
	} {
		doc, diags := New(util.NewNoop()).Parse(head+tc.body, "s.slidelang")
		if errs := errorsOf(diags); len(errs) > 0 {
			t.Fatalf("%s: want no errors, got %q", tc.name, errs)
		}
		if doc == nil || len(doc.ContentBlocks) != 1 || len(doc.ContentBlocks[0].Elements) != 1 {
			t.Fatalf("%s: want one slide with one quote, got %+v", tc.name, doc)
		}
		if q, ok := doc.ContentBlocks[0].Elements[0].(*ast.QuoteElement); !ok || q.Content != tc.want {
			t.Errorf("%s: want the quote %q, got %+v", tc.name, tc.want, doc.ContentBlocks[0].Elements[0])
		}
	}

	// Dentro de un CODE, una línea sangrada más que el CODE con espacios es
	// código aunque diga SLIDE.
	doc, _ := New(util.NewNoop()).Parse(head+"  CODE text\n    SLIDE content\n", "s.slidelang")
	if doc == nil || len(doc.ContentBlocks) != 1 {
		t.Fatalf("CODE: want one slide, got %+v", doc)
	}
	if c, ok := doc.ContentBlocks[0].Elements[0].(*ast.CodeElement); !ok || strings.TrimSuffix(c.Content, "\n") != "SLIDE content" {
		t.Errorf("CODE: want the code line, got %+v", doc.ContentBlocks[0].Elements[0])
	}
}

// En un documento solo cuenta la forma de columna 0, que es la única que el
// separador de secciones abre: un documento no cambia.
func TestStrictSlideLine_DocumentKeepsColumnZeroBoundary(t *testing.T) {
	src := quoteBoundaryFrontMatter + "SECTION \"A\"\n  QUOTE\n    cita\n\tSLIDE content\n"
	doc, diags := New(util.NewNoop()).ParseDocument(src, "d.doclang")
	noInternalError(t, diags)
	if doc == nil || len(doc.ContentBlocks) != 1 {
		t.Fatalf("want one section, got %+v", doc)
	}
	if q, ok := doc.ContentBlocks[0].Elements[0].(*ast.QuoteElement); !ok || q.Content != "cita\nSLIDE content" {
		t.Errorf("want the line inside the quote, as before, got %+v", doc.ContentBlocks[0].Elements[0])
	}
}

// Un :::code-group sin su ":::" antes del SLIDE o SECTION siguiente se
// tragaba ese límite, con o sin línea en blanco, y el parser lo cortaba con un
// error interno. Ahora termina ahí con un error claro en su línea, y el
// bloque siguiente empieza bien.
func TestStrictCodeGroup_UnclosedBeforeNextBlock(t *testing.T) {
	group := "  :::code-group\n  ```js [a]\n  x\n  ```\n"
	openFence := "  :::code-group\n  ```js [a]\n  x\n"
	cases := []struct {
		name, dialect, src string
	}{
		{"pegado", "slides", quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n" + group + "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"},
		{"línea en blanco", "slides", quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n" + group + "\nSLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"},
		{"fence sin cerrar", "slides", quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n" + openFence + "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"},
		{"SLIDE con tab", "slides", quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n" + group + "\tSLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"},
		{"documento", "document", quoteBoundaryFrontMatter + "SECTION \"A\"\n" + group + "SECTION \"B\"\n  TEXT\n    fin\n"},
		{"documento, fence sin cerrar", "document", quoteBoundaryFrontMatter + "SECTION \"A\"\n" + openFence + "SECTION \"B\"\n  TEXT\n    fin\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc *ast.AST
			var diags []diagnostics.Diagnostic
			if tc.dialect == "document" {
				doc, diags = New(util.NewNoop()).ParseDocument(tc.src, "d.doclang")
			} else {
				doc, diags = New(util.NewNoop()).Parse(tc.src, "s.slidelang")
			}
			noInternalError(t, diags)
			groupLine := strings.Count(tc.src[:strings.Index(tc.src, ":::code-group")], "\n") + 1
			var found []string
			for _, d := range diags {
				if d.IsError() {
					found = append(found, d.Message)
					if d.Position.Line != groupLine || !strings.Contains(d.Message, `":::code-group" is never closed with ":::"`) {
						t.Errorf("want only the never-closed error on line %d, got %q on line %d", groupLine, d.Message, d.Position.Line)
					}
				}
			}
			if len(found) != 1 {
				t.Errorf("want one error, got %q", found)
			}
			if doc == nil || len(doc.ContentBlocks) != 2 {
				t.Fatalf("want two blocks, got %+v", doc)
			}
			if cg, ok := doc.ContentBlocks[0].Elements[0].(*ast.CodeGroupElement); !ok || len(cg.CodeBlocks) != 1 || cg.CodeBlocks[0].Content != "x" {
				t.Errorf("want the group with its fence, got %+v", doc.ContentBlocks[0].Elements[0])
			}
		})
	}

	// Al final del archivo se lee como antes, sin diagnóstico.
	_, diags := New(util.NewNoop()).Parse(quoteBoundaryFrontMatter+"SLIDE content\n  title: \"A\"\n"+group, "s.slidelang")
	if errs := errorsOf(diags); len(errs) > 0 {
		t.Errorf("at the end of the file: want no errors, as before, got %q", errs)
	}
}
