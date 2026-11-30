// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/util"
)

// El separador de láminas de una presentación strict lee como SLIDE más que
// el "SLIDE " de columna 0: una línea sangrada menos de dos espacios
// (" SLIDE", "\tSLIDE") o con otro espacio Unicode después de la palabra
// (no-break space, em space, VT, FF). Varios elementos se tragaban esa línea
// como texto y la lámina siguiente se perdía sin diagnóstico. Ahora esa
// línea termina un elemento sin cuerpo delimitado, o uno delimitado que no
// cierra, como el SLIDE escrito en columna 0. Dentro de un cuerpo delimitado
// que cierra (un CODE, un <<mermaid>>, un <<math>> con su <<end>>…) sigue
// siendo contenido, como antes.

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

// slideBoundaryBodies son elementos sin cuerpo delimitado, o delimitados sin
// cerrar, que se tragaban alguna de esas formas.
var slideBoundaryBodies = map[string]string{
	"QUOTE":                 "  QUOTE\n    Una cita.\n",
	"QUOTE con autor":       "  QUOTE\n    Una cita.\n    AUTHOR: Ana\n",
	"@notes":                "  @notes\n    una nota\n",
	":::note sin cerrar":    "  :::note\n  hola\n",
	":::note{typed} abier":  "  :::note{typed}\n  TEXT\n    hola\n",
	"<<plantuml>> abierto":  "  <<plantuml>>\n    @startuml\n    A -> B\n",
	"<<math>> abierto":      "  <<math>>\n    x^2\n",
	"TEXT":                  "  TEXT\n    hola\n",
	"<<metric>>":            "  <<metric>>\n    value: 10\n",
	"<<quiz>>":              "  <<quiz>>\n    question: q\n",
	"<<poll>>":              "  <<poll>>\n    question: q\n",
	"TEXT vacío":            "  TEXT\n",
	"POINTS vacío":          "  POINTS\n",
	"CHECKLIST vacío":       "  CHECKLIST\n",
	"IMAGE sin cuerpo":      "  IMAGE \"a.png\"\n",
	"TABLE vacío":           "  TABLE\n",
	"<<grid>> sin <<end>>":  "  <<grid>>\n    <<column>>\n      a\n",
	":::code-group abierto": "  :::code-group\n  ```js [a]\n  x\n  ```\n",
	"fence sin cerrar":      "  :::code-group\n  ```js [a]\n  x\n",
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

func TestStrictSlideLine_EndsOpenOrUnclosedElementLikeColumnZero(t *testing.T) {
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
// error interno; al final del archivo se leía sin diagnóstico. Ahora termina
// en el bloque siguiente, y en los dos casos da el mismo aviso CODEGROUP004
// en su línea, sin errores.
func TestStrictCodeGroup_UnclosedWarnsBeforeNextBlockAndAtEOF(t *testing.T) {
	group := "  :::code-group\n  ```js [a]\n  x\n  ```\n"
	openFence := "  :::code-group\n  ```js [a]\n  x\n"
	slideA := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	slideB := "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"
	cases := []struct {
		name, dialect, src, where string
		blocks                    int
	}{
		{"pegado", "slides", slideA + group + slideB, "the next block (SLIDE content)", 2},
		{"línea en blanco", "slides", slideA + group + "\n" + slideB, "the next block (SLIDE content)", 2},
		{"fence sin cerrar", "slides", slideA + openFence + slideB, "the next block (SLIDE content)", 2},
		{"SLIDE con tab", "slides", slideA + group + "\t" + slideB, "the next block (SLIDE content)", 2},
		{"fin del archivo", "slides", slideA + group, "the end of what contains it", 1},
		{"fin del archivo, fence sin cerrar", "slides", slideA + openFence, "the end of what contains it", 1},
		{"documento", "document", quoteBoundaryFrontMatter + "SECTION \"A\"\n" + group + "SECTION \"B\"\n  TEXT\n    fin\n", "the next block (SECTION \"B\")", 2},
		{"documento, fence sin cerrar", "document", quoteBoundaryFrontMatter + "SECTION \"A\"\n" + openFence + "SECTION \"B\"\n  TEXT\n    fin\n", "the next block (SECTION \"B\")", 2},
		{"documento, fin del archivo", "document", quoteBoundaryFrontMatter + "SECTION \"A\"\n" + group, "the end of what contains it", 1},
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
			if errs := errorsOf(diags); len(errs) > 0 {
				t.Errorf("want no errors, got %q", errs)
			}
			groupLine := strings.Count(tc.src[:strings.Index(tc.src, ":::code-group")], "\n") + 1
			var warns []string
			for _, d := range diags {
				if d.RuleID == elements.UnclosedCodeGroupRuleID {
					warns = append(warns, d.Message)
					if !d.IsWarning() || d.Position.Line != groupLine || !strings.Contains(d.Message, `":::code-group" is never closed with ":::": it takes everything up to `+tc.where) {
						t.Errorf("want the never-closed warning up to %s on line %d, got %s %q on line %d", tc.where, groupLine, d.Severity, d.Message, d.Position.Line)
					}
				}
			}
			if len(warns) != 1 {
				t.Errorf("want one %s, got %q", elements.UnclosedCodeGroupRuleID, warns)
			}
			if doc == nil || len(doc.ContentBlocks) != tc.blocks {
				t.Fatalf("want %d blocks, got %+v", tc.blocks, doc)
			}
			// Una fence sin cerrar al final del archivo se queda con su salto
			// de línea final, como antes.
			if cg, ok := doc.ContentBlocks[0].Elements[0].(*ast.CodeGroupElement); !ok || len(cg.CodeBlocks) != 1 || strings.TrimSuffix(cg.CodeBlocks[0].Content, "\n") != "x" {
				t.Errorf("want the group with its fence, got %+v", doc.ContentBlocks[0].Elements[0])
			}
		})
	}

	// Con su ":::", nada.
	_, diags := New(util.NewNoop()).Parse(slideA+group+"  :::\n", "s.slidelang")
	if len(diags) > 0 {
		t.Errorf("a closed group: want no diagnostics, got %v", diags)
	}
}

// Dentro de un cuerpo delimitado que cierra, una línea que el separador de
// láminas leería como SLIDE es contenido, como antes: el cuerpo de un CODE
// son las líneas más sangradas que él (un tab cuenta cuatro), y el de un
// <<plantuml>> o un ":::" llega a su cierre. Con el límite de la lámina
// aplicado también ahí, el Go de gofmt de abajo partía el CODE en una lámina
// "SLIDE TokenType = iota" y el build fallaba. Los valores son los de
// v2.62.0.
func TestStrictSlideLine_ClosedBodyKeepsTheLine(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	next := "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"
	gofmt := "const (\n\tSLIDE TokenType = iota\n\tSECTION\n)"
	for _, tc := range []struct {
		name, body, want string
		errs             []string
	}{
		{"CODE con el Go de gofmt", "  CODE go\n\tconst (\n\t\tSLIDE TokenType = iota\n\t\tSECTION\n\t)\n", gofmt, nil},
		{"CODE{verbatim} con tab", "  CODE{verbatim} go\n    func f() {\n\tSLIDE = 1\n    }\n", "func f() {\n\tSLIDE = 1\n}", nil},
		{":::code-group con el Go al ras", "  :::code-group\n  ```go [lexer.go]\n" + gofmt + "\n  ```\n  :::\n", gofmt, nil},
		{"<<plantuml>> con tab", "  <<plantuml>>\n\t@startuml\n\tSLIDE -> API: render\n\tAPI --> SLIDE: html\n\t@enduml\n\n", "@startuml\nSLIDE -> API: render\nAPI --> SLIDE: html\n@enduml", nil},
		{"<<plantuml>> con un espacio", "  <<plantuml>>\n    @startuml\n SLIDE -> API: render\n    @enduml\n", "@startuml\nSLIDE -> API: render\n@enduml", nil},
		{"<<mermaid>> con tab y <<end>>", "  <<mermaid>>\n\tsequenceDiagram\n\tSLIDE ->> API: render\n  <<end>>\n", "sequenceDiagram\nSLIDE ->> API: render", nil},
		{"<<mermaid>> con tab, por sangría", "  <<mermaid>>\n\tsequenceDiagram\n\tSLIDE ->> API: render\n", "sequenceDiagram\nSLIDE ->> API: render", nil},
		{"<<math>> con <<end>>", "  <<math>>\n    x^2\n SLIDE content\n  <<end>>\n", "x^2\nSLIDE content", nil},
		{":::note con :::", "  :::note\n  hola\n SLIDE content\n  :::\n", "hola\nSLIDE content", nil},
		{"<<grid>> con <<end>>", "  <<grid>>\n    <<column>>\n      a\n SLIDE content\n    <<column>>\n      b\n  <<end>>\n", "    a\nSLIDE content", nil},
		// Una columna tipada mal sangrada sigue siendo el error de siempre,
		// en vez de un build que descarta la segunda columna.
		{"<<grid>> con columna tipada mal sangrada", "  <<grid>>\n    <<column typed>>\n      TEXT\n        a\n\tSLIDE content\n    <<column>>\n      b\n  <<end>>\n", "    b",
			[]string{"+12 the body of a typed column must be indented under its <<column typed>> marker"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, eol := range []string{"\n", "\r\n"} {
				src := strings.ReplaceAll(head+tc.body+next, "\n", eol)
				doc, diags := New(util.NewNoop()).Parse(src, "s.slidelang")
				var errs []string
				for _, d := range diags {
					if d.IsError() {
						errs = append(errs, fmt.Sprintf("+%d %s", d.Position.Line, d.Message))
					}
					if d.RuleID == "STRICT003" {
						t.Errorf("want no discarded line, got %q", d.Message)
					}
				}
				if !reflect.DeepEqual(errs, tc.errs) {
					t.Errorf("errors: got %q, want %q", errs, tc.errs)
				}
				if doc == nil || len(doc.ContentBlocks) != 2 || doc.ContentBlocks[0].Title != "A" || doc.ContentBlocks[1].Title != "B" {
					t.Fatalf("want slides A and B, got %+v", doc)
				}
				if els := doc.ContentBlocks[0].Elements; len(els) != 1 || delimitedContent(t, els[0]) != tc.want {
					t.Errorf("want one element with %q, got %+v", tc.want, els)
				}
			}
		})
	}
}

// delimitedContent es el contenido del elemento de cuerpo delimitado el: el
// del código, el diagrama o la fórmula, el de la primera fence de un
// :::code-group, y el de la última columna de un <<grid>> con columnas.
func delimitedContent(t *testing.T, el ast.Element) string {
	t.Helper()
	switch e := el.(type) {
	case *ast.CodeElement:
		return e.Content
	case *ast.CodeGroupElement:
		if len(e.CodeBlocks) > 0 {
			return e.CodeBlocks[0].Content
		}
	case *ast.PlantUMLElement:
		return e.Content
	case *ast.MermaidElement:
		return e.Content
	case *ast.MathElement:
		return e.Content
	case *ast.SpecialBlockElement:
		return e.Content
	case *ast.GridElement:
		for _, c := range e.Columns {
			if c.Content != "" {
				return c.Content
			}
		}
	}
	t.Errorf("unexpected element %T", el)
	return ""
}

// Un bloque ":::x{typed}" sin cerrar antes de un "\tSLIDE" se lee dos veces:
// primero hasta el límite de columna 0 y, como no cierra, otra vez cortado
// antes del "\tSLIDE". Sus encabezados no cuentan dos veces en los anchors
// del deck: el "### Uno" de la lámina B es heading-uno-2, como con el SLIDE en
// columna 0, y no heading-uno-3.
func TestStrictUnclosedTypedBlockAnchorsCountOnce(t *testing.T) {
	a := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n  :::note{typed}\n  ### Uno\n  texto\n"
	b := "  title: \"B\"\n  :::note{typed}\n  ### Uno\n  otro\n  :::\n"
	for _, form := range []string{"SLIDE content", "\tSLIDE content", " SLIDE content", "SLIDE content"} {
		doc, diags := New(util.NewNoop()).Parse(a+form+"\n"+b, "s.slidelang")
		noInternalError(t, diags)
		if doc == nil || len(doc.ContentBlocks) != 2 {
			t.Fatalf("%q: want two slides, got %+v", form, doc)
		}
		var ids []string
		for _, cb := range doc.ContentBlocks {
			sb, ok := cb.Elements[0].(*ast.SpecialBlockElement)
			if !ok || len(sb.Elements) == 0 {
				t.Fatalf("%q: want a typed block, got %+v", form, cb.Elements[0])
			}
			h, _ := sb.Elements[0].(*ast.TextElement)
			if h == nil {
				t.Fatalf("%q: want the heading, got %+v", form, sb.Elements[0])
			}
			ids = append(ids, h.Content)
		}
		want := []string{`<h3 id="heading-uno">Uno</h3>`, `<h3 id="heading-uno-2">Uno</h3>`}
		if !reflect.DeepEqual(ids, want) {
			t.Errorf("%q: headings %q, want %q", form, ids, want)
		}
	}
}

// Un cuerpo delimitado sin su cierre, antes de una línea SLIDE no canónica y
// de una lámina con un elemento que trae ese mismo cierre, tomaba ese cierre
// como suyo: un <<math>> sin <<end>> antes de "\tSLIDE content" y de un
// <<chart>> cerrado se quedaba con la lámina B entera como fórmula, sin
// diagnóstico. Ahora el cierre es del elemento que abre después de la línea
// SLIDE, y el de arriba termina en ella, igual que antes de un SLIDE en
// columna 0.
var foreignCloserOuters = map[string]string{
	"<<math>> sin <<end>>":     "  <<math>>\n    x^2\n",
	"<<grid>> sin <<end>>":     "  <<grid>>\n    <<column>>\n      a\n",
	"<<plantuml>> sin @enduml": "  <<plantuml>>\n    @startuml\n    A -> B\n",
	":::code-group sin :::":    "  :::code-group\n  ```js [a]\n  x\n  ```\n",
	"fence sin cerrar":         "  :::code-group\n  ```js [a]\n  x\n",
	":::note sin :::":          "  :::note\n  hola\n",
}

var foreignCloserInners = map[string]string{
	"<<chart>>":             "  <<chart: bar>>\n    data: [[\"Q1\", 45], [\"Q2\", 52]]\n    series: [\"A\"]\n  <<end>>\n",
	"<<math>>":              "  <<math>>\n    y^2\n  <<end>>\n",
	"<<grid>>":              "  <<grid>>\n    <<column>>\n      b\n  <<end>>\n",
	"<<mermaid>>":           "  <<mermaid>>\n    graph LR\n    C-->D\n  <<end>>\n",
	"<<quiz>>":              "  <<quiz>>\n    question: \"q\"\n    options: [\"a\", \"b\"]\n    answer: 0\n  <<end>>\n",
	"<<metric>>":            "  <<metric>>\n    value: 20\n    label: \"x\"\n  <<end>>\n",
	"<<plantuml>>":          "  <<plantuml>>\n    @startuml\n    C -> D\n    @enduml\n",
	"<<plantuml>> <<end>>":  "  <<plantuml>>\n    C -> D\n  <<end>>\n",
	":::warning":            "  :::warning\n  cuidado\n  :::\n",
	":::code-group cerrado": "  :::code-group\n  ```py [b]\n  y\n  ```\n  :::\n",
}

func TestStrictSlideLine_CloserOfTheSlideBelowIsNotTaken(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	for outerName, outer := range foreignCloserOuters {
		for innerName, inner := range foreignCloserInners {
			for formName, form := range slideLineForms {
				t.Run(outerName+"/"+innerName+"/"+formName, func(t *testing.T) {
					for _, eol := range []string{"\n", "\r\n"} {
						rest := "\n  title: \"B\"\n" + inner
						src := strings.ReplaceAll(head+outer+form+rest, "\n", eol)
						canonical := strings.ReplaceAll(head+outer+"SLIDE content"+rest, "\n", eol)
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
					}
				})
			}
		}
	}
}

// Un cuerpo que cierra con su propio cierre sigue como antes aunque, después
// de la línea SLIDE, abra un elemento que cierra antes que él: un :::note con
// un :::tip adentro, un :::note{typed} con un <<chart>>, una fence con ":::"
// adentro o el Go de gofmt con otra constante CODE.
func TestStrictSlideLine_NestedElementKeepsTheOwnCloser(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	next := "SLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"
	for _, tc := range []struct{ name, body, kind string }{
		{":::note con :::tip", "  :::note\n  hola\n\tSLIDE content\n  :::tip\n  t\n  :::\n  :::\n", "special_block"},
		{":::note{typed} con <<chart>>", "  :::note{typed}\n  TEXT\n    hola\n\tSLIDE content\n  <<chart: bar>>\n    data: [[\"Q1\", 45]]\n  <<end>>\n  :::\n", "special_block"},
		{"fence con :::", "  :::code-group\n  ```md [a]\n\tSLIDE content\n  :::\n  ```\n  :::\n", "code_group"},
		// Un CODE termina por sangría: la línea SLIDE, el <<math>> y su
		// <<end>> sangrados son código (revisión de #588).
		{"CODE con <<math>> y <<end>> sangrados", "  CODE text\n    a\n\tSLIDE content\n    <<math>>\n      x\n    <<end>>\n", "code"},
		{"<<mermaid>> por sangría con <<chart>> sangrado", "  <<mermaid>>\n    graph TD\n\tSLIDE content\n    <<chart: bar>>\n      data: [[\"Q1\", 45]]\n    A-->B\n", "mermaid"},
		{"Go con CODE", "  :::code-group\n  ```go [a]\nconst (\n\t\tSLIDE TokenType = iota\n\t\tCODE\n\t\tTEXT\n)\n  ```\n  :::\n", "code_group"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, diags := New(util.NewNoop()).Parse(head+tc.body+next, "s.slidelang")
			if errs := errorsOf(diags); len(errs) > 0 {
				t.Fatalf("want no errors, got %q", errs)
			}
			if doc == nil || len(doc.ContentBlocks) != 2 || doc.ContentBlocks[1].Title != "B" {
				t.Fatalf("want slides A and B, got %+v", doc)
			}
			if els := doc.ContentBlocks[0].Elements; len(els) != 1 || string(els[0].GetType()) != tc.kind {
				t.Errorf("want one %s in slide A, got %+v", tc.kind, els)
			}
		})
	}
}

// Sintaxis de slidelang escrita dentro de una fence de un :::code-group, con
// una línea SLIDE no canónica, es código: un elemento que abre debajo de esa
// línea dentro de la fence no reclama el ":::" del grupo (revisión de #588).
// Antes de la regla de familias y de fences el grupo se partía en una lámina
// sin título, o el build fallaba.
func TestStrictSlideLine_SlidelangInAFenceStaysCode(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	next := "\nSLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"
	goGroup := "  :::code-group\n  ```go [a.go]\n\tconst (\n\t\tSLIDE TokenType = iota\n\t)\n  ```\n  :::\n"
	for _, tc := range []struct {
		name, body string
		groups     int
	}{
		{"<<math>> sin cerrar", "  :::code-group\n  ```slidelang [ej]\n\tSLIDE content\n  <<math>>\n  x\n  ```\n  :::\n", 1},
		{"<<math>> sin cerrar y otro grupo con Go", "  :::code-group\n  ```slidelang [ej]\n\tSLIDE content\n  <<math>>\n  x\n  ```\n  :::\n" + goGroup, 2},
		{"fragmento sangrado con tab", "  :::code-group\n  ```slidelang [ej]\n\tSLIDE content\n\t  <<math>>\n\t    x\n  ```\n  :::\n", 1},
		{"<<grid>> sangrado con tab", "  :::code-group\n  ```slidelang [ej]\n\tSLIDE content\n\t  <<grid>>\n\t    <<column>>\n\t      a\n  ```\n  :::\n", 1},
		{":::tip sin cerrar", "  :::code-group\n  ```slidelang [ej]\n\tSLIDE content\n  :::tip\n  x\n  ```\n  :::\n", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, eol := range []string{"\n", "\r\n"} {
				doc, diags := New(util.NewNoop()).Parse(strings.ReplaceAll(head+tc.body+next, "\n", eol), "s.slidelang")
				if errs := errorsOf(diags); len(errs) > 0 {
					t.Fatalf("want no errors, got %q", errs)
				}
				if doc == nil || len(doc.ContentBlocks) != 2 || doc.ContentBlocks[1].Title != "B" {
					t.Fatalf("want slides A and B, got %+v", doc)
				}
				els := doc.ContentBlocks[0].Elements
				if len(els) != tc.groups {
					t.Fatalf("want %d code groups in slide A, got %+v", tc.groups, els)
				}
				for _, el := range els {
					if _, ok := el.(*ast.CodeGroupElement); !ok {
						t.Errorf("want a code group, got %T", el)
					}
				}
			}
		})
	}
}

// Una línea SLIDE dentro de un elemento anidado que cierra (el Go de gofmt en
// un :::code-group, el "\tSLIDE ->> API" de un <<mermaid>> con su <<end>>, el
// de un <<plantuml>> que reclama el cierre) es de ese elemento, no la lámina
// que corta al de arriba: queda como en v2.63.0 (revisión de #588).
func TestStrictSlideLine_SlideLineInsideANestedElementDoesNotCut(t *testing.T) {
	head := quoteBoundaryFrontMatter + "SLIDE content\n  title: \"A\"\n"
	next := "\nSLIDE content\n  title: \"B\"\n  TEXT\n    fin\n"
	for _, tc := range []struct{ name, body string }{
		{"Go en un :::code-group", "  <<math>>\n    x\n  :::code-group\n  ```go [a.go]\n\tconst (\n\t\tSLIDE TokenType = iota\n\t)\n  ```\n  :::\n  <<math>>\n    y\n  <<end>>\n"},
		{"<<mermaid>> con tab", "  <<math>>\n    x\n  <<mermaid>>\n\tsequenceDiagram\n\tSLIDE ->> API: render\n  <<end>>\n  <<math>>\n    y\n  <<end>>\n"},
		{"<<plantuml>> que reclama", "  <<plantuml>>\n    C -> D\n  <<end>>\n  :::code-group\n  ```go [a.go]\n\tconst (\n\t\tSLIDE TokenType = iota\n\t)\n  ```\n  :::\n  <<plantuml>>\n\t@startuml\n\tSLIDE -> API: render\n\t@enduml\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, diags := New(util.NewNoop()).Parse(head+tc.body+next, "s.slidelang")
			if errs := errorsOf(diags); len(errs) > 0 {
				t.Fatalf("want no errors, got %q", errs)
			}
			if doc == nil || len(doc.ContentBlocks) != 2 || doc.ContentBlocks[1].Title != "B" {
				t.Fatalf("want slides A and B only, got %+v", doc)
			}
		})
	}
}
