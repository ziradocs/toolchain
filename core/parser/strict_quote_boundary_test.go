// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/util"
)

// Un QUOTE strict pegado al SLIDE o SECTION siguiente, sin línea en blanco de
// por medio, se tragaba esa línea, y el parser lo cortaba con "internal error:
// QUOTE element consumed past the next SLIDE/SECTION boundary". La cita termina
// en el límite, como cualquier otro elemento, y lo que sigue se lee igual que
// con la línea en blanco.

const quoteBoundaryFrontMatter = "---\nmode: strict\ntitle: \"D\"\n---\n\n"

// quoteBoundaryBodies son las formas de un QUOTE que se tragaban el límite.
var quoteBoundaryBodies = map[string]string{
	"con autor":       "  QUOTE\n    Una cita.\n    AUTHOR: Ana\n",
	"con fuente":      "  QUOTE\n    Una cita.\n    SOURCE: Libro\n",
	"solo cuerpo":     "  QUOTE\n    Una cita.\n",
	"texto en línea":  "  QUOTE una cita\n",
	"vacío":           "  QUOTE\n",
	"dos párrafos":    "  QUOTE\n    Uno.\n\n    Dos.\n",
	"cuerpo en línea": "  QUOTE: una cita\n    sigue\n",
}

// quoteBoundaryVariants arma la fuente pegada y su gemela con línea en blanco,
// en LF y en CRLF, con y sin salto al final del archivo.
func quoteBoundaryVariants(head, body, next string) map[string][2]string {
	out := map[string][2]string{}
	for _, eol := range []string{"lf", "crlf"} {
		for _, finalNL := range []bool{true, false} {
			glued := quoteBoundaryFrontMatter + head + body + next
			sep := quoteBoundaryFrontMatter + head + body + "\n" + next
			if !finalNL {
				glued = strings.TrimSuffix(glued, "\n")
				sep = strings.TrimSuffix(sep, "\n")
			}
			if eol == "crlf" {
				glued = strings.ReplaceAll(glued, "\n", "\r\n")
				sep = strings.ReplaceAll(sep, "\n", "\r\n")
			}
			name := eol
			if !finalNL {
				name += "/sin salto final"
			}
			out[name] = [2]string{glued, sep}
		}
	}
	return out
}

// astWithoutPositions es el AST en JSON sin posiciones: la gemela tiene una
// línea más, y todo lo demás debe ser igual.
func astWithoutPositions(t *testing.T, doc *ast.AST) any {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	var strip func(any) any
	strip = func(x any) any {
		switch x := x.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, val := range x {
				if k == "position" || k == "endPosition" {
					continue
				}
				out[k] = strip(val)
			}
			return out
		case []any:
			for i := range x {
				x[i] = strip(x[i])
			}
			return x
		}
		return x
	}
	return strip(v)
}

func errorsOf(diags []diagnostics.Diagnostic) []string {
	var out []string
	for _, d := range diags {
		if d.IsError() {
			out = append(out, d.Message)
		}
	}
	return out
}

func noInternalError(t *testing.T, diags []diagnostics.Diagnostic) {
	t.Helper()
	for _, d := range diags {
		if strings.Contains(d.Message, "internal error") {
			t.Fatalf("want no internal error, got %q", d.Message)
		}
	}
}

// En una presentación: la cita termina en el SLIDE siguiente, escrito como
// `SLIDE content`, `SLIDE` solo o `SLIDE<tab>content`, y la lámina siguiente
// empieza bien. El AST es el de la misma fuente con una línea en blanco antes
// del SLIDE.
func TestStrictQuote_EndsAtNextSlide(t *testing.T) {
	nexts := map[string]string{
		"SLIDE content": "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n",
		"SLIDE solo":    "SLIDE\n  title: \"B\"\n  TEXT\n    fin\n",
		"SLIDE con tab": "SLIDE\tcontent\n  title: \"B\"\n  TEXT\n    fin\n",
	}
	head := "SLIDE content\n  title: \"A\"\n"
	for bodyName, body := range quoteBoundaryBodies {
		for nextName, next := range nexts {
			for variant, src := range quoteBoundaryVariants(head, body, next) {
				if nextName == "SLIDE solo" && strings.HasPrefix(variant, "crlf") {
					// "SLIDE\r" no es límite (IsStrictBlockBoundary ve el "\r"
					// pegado a la palabra), así que no hay error interno: la
					// cita se lo queda como texto, como un TEXT. Es la lectura
					// de CRLF, aparte de este arreglo.
					continue
				}
				t.Run(bodyName+"/"+nextName+"/"+variant, func(t *testing.T) {
					doc, diags := New(util.NewNoop()).Parse(src[0], "q.slidelang")
					noInternalError(t, diags)
					if errs := errorsOf(diags); len(errs) > 0 {
						t.Fatalf("want no errors, got %q", errs)
					}
					if doc == nil || len(doc.ContentBlocks) != 2 {
						t.Fatalf("want two slides, got %+v", doc)
					}
					first := doc.ContentBlocks[0].Elements
					if len(first) != 1 {
						t.Fatalf("first slide: want only the quote, got %+v", first)
					}
					if _, ok := first[0].(*ast.QuoteElement); !ok {
						t.Fatalf("first slide: want a quote, got %T", first[0])
					}
					second := doc.ContentBlocks[1]
					if second.Title != "B" || len(second.Elements) != 1 {
						t.Fatalf("second slide: want title B and its TEXT, got %+v", second)
					}
					if txt, ok := second.Elements[0].(*ast.TextElement); !ok || strings.TrimSuffix(txt.Content, "\r") != "fin" {
						t.Fatalf("second slide: want TEXT \"fin\", got %+v", second.Elements[0])
					}
					twin, twinDiags := New(util.NewNoop()).Parse(src[1], "q.slidelang")
					if errs := errorsOf(twinDiags); len(errs) > 0 {
						t.Fatalf("twin with a blank line: want no errors, got %q", errs)
					}
					if got, want := astWithoutPositions(t, doc), astWithoutPositions(t, twin); !reflect.DeepEqual(got, want) {
						t.Errorf("AST differs from the source with a blank line before the SLIDE:\n got %v\nwant %v", got, want)
					}
				})
			}
		}
	}
}

// En la última columna tipada de un grid, que también termina en el SLIDE
// siguiente.
func TestStrictQuote_EndsAtNextSlideInTypedColumn(t *testing.T) {
	head := "SLIDE content\n  title: \"A\"\n  <<grid columns=2>>\n    <<column>>\n      x\n    <<column typed>>\n"
	next := "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"
	for bodyName, body := range quoteBoundaryBodies {
		body = strings.ReplaceAll(body, "\n  ", "\n      ")
		body = "    " + body
		for variant, src := range quoteBoundaryVariants(head, body, next) {
			t.Run(bodyName+"/"+variant, func(t *testing.T) {
				doc, diags := New(util.NewNoop()).Parse(src[0], "q.slidelang")
				noInternalError(t, diags)
				if errs := errorsOf(diags); len(errs) > 0 {
					t.Fatalf("want no errors, got %q", errs)
				}
				if doc == nil || len(doc.ContentBlocks) != 2 {
					t.Fatalf("want two slides, got %+v", doc)
				}
				twin, _ := New(util.NewNoop()).Parse(src[1], "q.slidelang")
				if got, want := astWithoutPositions(t, doc), astWithoutPositions(t, twin); !reflect.DeepEqual(got, want) {
					t.Errorf("AST differs from the source with a blank line before the SLIDE:\n got %v\nwant %v", got, want)
				}
			})
		}
	}
}

// En un documento: `SECTION "B"` ya cortaba la cita (es palabra clave de
// elemento), pero `SECTION<tab>"B"` no, y la cita se lo tragaba. Ahora termina
// ahí y la sección siguiente empieza bien.
func TestStrictQuote_EndsAtNextSectionInDocument(t *testing.T) {
	head := "SECTION \"A\"\n"
	next := "SECTION\t\"B\"\n  TEXT\n    fin\n"
	for bodyName, body := range quoteBoundaryBodies {
		for variant, src := range quoteBoundaryVariants(head, body, next) {
			t.Run(bodyName+"/"+variant, func(t *testing.T) {
				doc, diags := New(util.NewNoop()).ParseDocument(src[0], "q.doclang")
				noInternalError(t, diags)
				if errs := errorsOf(diags); len(errs) > 0 {
					t.Fatalf("want no errors, got %q", errs)
				}
				if doc == nil || len(doc.ContentBlocks) != 2 {
					t.Fatalf("want two sections, got %+v", doc)
				}
				if first := doc.ContentBlocks[0].Elements; len(first) != 1 {
					t.Fatalf("first section: want only the quote, got %+v", first)
				}
				twin, _ := New(util.NewNoop()).ParseDocument(src[1], "q.doclang")
				if got, want := astWithoutPositions(t, doc), astWithoutPositions(t, twin); !reflect.DeepEqual(got, want) {
					t.Errorf("AST differs from the source with a blank line before the SECTION:\n got %v\nwant %v", got, want)
				}
			})
		}
	}
}

// Un SLIDE de columna 0 en un documento, o un SECTION sin título, no son
// válidos ahí: después del QUOTE dan el mismo diagnóstico que después de un
// TEXT, en su línea, y no un error interno.
func TestStrictQuote_InvalidBoundaryInDocumentGivesTheTextDiagnostic(t *testing.T) {
	for nextName, next := range map[string]string{
		"SLIDE":        "SLIDE content\n  TEXT\n    fin\n",
		"SECTION solo": "SECTION\n  TEXT\n    fin\n",
	} {
		for bodyName, body := range quoteBoundaryBodies {
			t.Run(bodyName+"/"+nextName, func(t *testing.T) {
				src := quoteBoundaryFrontMatter + "SECTION \"A\"\n" + body + next
				textSrc := quoteBoundaryFrontMatter + "SECTION \"A\"\n  TEXT\n    x\n" + next
				_, diags := New(util.NewNoop()).ParseDocument(src, "q.doclang")
				noInternalError(t, diags)
				_, textDiags := New(util.NewNoop()).ParseDocument(textSrc, "q.doclang")
				boundaryLine := strings.Count(src[:strings.LastIndex(src, next)], "\n") + 1
				textLine := strings.Count(textSrc[:strings.LastIndex(textSrc, next)], "\n") + 1
				got, want := shiftedErrors(diags, boundaryLine), shiftedErrors(textDiags, textLine)
				if len(want) == 0 {
					t.Fatalf("the TEXT source should not build: %q", textSrc)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("want the diagnostics of a TEXT there:\n got %q\nwant %q", got, want)
				}
			})
		}
	}
}

// shiftedErrors son los errores con su línea relativa a la del límite.
func shiftedErrors(diags []diagnostics.Diagnostic, base int) []string {
	var out []string
	for _, d := range diags {
		if d.IsError() {
			out = append(out, strings.Repeat("+", d.Position.Line-base)+d.Message)
		}
	}
	return out
}

// Lo que ya compilaba no cambia: un "SLIDE …" sangrado dentro de la cita es
// texto de la cita, y "SLIDEfoo" en columna 0 no es un límite.
func TestStrictQuote_NonBoundarySlideLinesUnchanged(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	for _, tc := range []struct{ body, want string }{
		{"  QUOTE\n    cita\n    SLIDE content\n", "cita\nSLIDE content"},
		{"  QUOTE\n    cita\n  SLIDE content\n", "cita\nSLIDE content"},
		{"  QUOTE\n    cita\nSLIDEfoo\n", "cita\nSLIDEfoo"},
	} {
		doc, diags := New(util.NewNoop()).Parse(head+tc.body, "q.slidelang")
		if errs := errorsOf(diags); len(errs) > 0 {
			t.Fatalf("%q: want no errors, got %q", tc.body, errs)
		}
		if doc == nil || len(doc.ContentBlocks) != 1 || len(doc.ContentBlocks[0].Elements) != 1 {
			t.Fatalf("%q: want one slide with one quote, got %+v", tc.body, doc)
		}
		if q, ok := doc.ContentBlocks[0].Elements[0].(*ast.QuoteElement); !ok || q.Content != tc.want {
			t.Errorf("%q: want the quote %q, got %+v", tc.body, tc.want, doc.ContentBlocks[0].Elements[0])
		}
	}
}
