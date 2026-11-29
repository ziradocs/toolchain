// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/formatter"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

// Con CRLF, el "\r" de cada línea es parte del final de línea, no del texto:
// lo que se lee tal cual (un bloque de código, un code-group, un diagrama,
// una fórmula, una columna sin typed, las notas) queda igual que con LF, en
// todos los dialectos. Hasta v2.62.0 cada línea con texto de esos bloques
// conservaba su "\r" en el AST, y de ahí llegaba al <pre> del HTML y, como
// "&#xD;", al DOCX.

// fence es la cerca de código de las fuentes de abajo, que van entre
// backticks de Go.
const fence = "```"

func withFences(s string) string { return strings.ReplaceAll(s, "'''", fence) }

var crlfSlidesStrict = withFences(`---
title: "T"
mode: strict
ast_capabilities: [math-source-v1]
---

SLIDE s1
  TITLE "Código"
  CODE go
    x := 1

    y := 2
  :::code-group
  '''go
  a

  b
  '''
  '''python
  c
  '''
  :::
  <<mermaid>>
  graph TD
    A --> B
  <<end>>
  <<plantuml>>
  @startuml
  A -> B
  @enduml
  <<end>>
  <<math>>
    x^2

    + y
  <<end>>
  <<grid>>
  <<column>>
  Prosa uno.

  Prosa dos.
  <<column typed>>
    CODE go
      c
  <<end>>
  @notes
    Nota uno.
    Nota dos.
`)

var crlfSlidesFlex = withFences(`---
title: "T"
mode: flex
ast_capabilities: [math-source-v1]
---

# Código

'''go
x := 1

y := 2
'''

:::code-group
'''go
a
'''
'''python
c
'''
:::

'''mermaid
graph TD
  A --> B
'''

'''plantuml
@startuml
A -> B
@enduml
'''

$$
x^2

+ y
$$

::: grid
::: column
Prosa uno.

Prosa dos.
:::
::: column
Otra.
:::
:::

@notes: Nota corta.
`)

var crlfDocFlex = withFences(`---
title: "T"
ast_capabilities: [math-source-v1]
---

# Código

'''go
x := 1

y := 2
'''

:::code-group
'''go
a
'''
'''python
c
'''
:::

'''mermaid
graph TD
  A --> B
'''

'''plantuml
@startuml
A -> B
@enduml
'''

$$
x^2

+ y
$$

~~~math
a + b
~~~

<<math>>
z

w
<<end>>

::: grid
::: column
Prosa uno.

Prosa dos.
:::
::: column
Otra.
:::
:::
`)

var crlfDocStrict = withFences(`---
mode: strict
title: "T"
ast_capabilities: [math-source-v1]
---

SECTION "A"

  CODE go
    a

    b

  :::code-group
  '''go
  a

  b
  '''
  :::

  <<mermaid>>
  graph TD

    A --> B
  <<end>>

  <<plantuml>>
  @startuml
  A -> B
  @enduml
  <<end>>

  <<math>>
    x^2

    + y
  <<end>>

  <<grid>>
  <<column typed>>
    CODE go
      c

      d
  <<column>>
  Prosa uno.

  Prosa dos.
  <<end>>
`)

type crlfCase struct {
	name, src string
	slides    bool
	// want son los tipos de nodo que la fuente debe tener, para que la
	// prueba no pase por no leer el bloque.
	want []string
}

func crlfCases() []crlfCase {
	return []crlfCase{
		{"presentación strict", crlfSlidesStrict, true, []string{"code", "code_group", "mermaid", "plantuml", "math", "column", "directive"}},
		{"presentación flex", crlfSlidesFlex, true, []string{"code", "code_group", "mermaid", "plantuml", "math", "column", "directive"}},
		{"presentación auto", strings.Replace(crlfSlidesFlex, "mode: flex", "mode: auto", 1), true, []string{"code", "code_group", "mermaid", "plantuml", "math", "directive"}},
		{"presentación flex sin math-source-v1", strings.Replace(crlfSlidesFlex, "ast_capabilities: [math-source-v1]\n", "", 1), true, []string{"code", "math"}},
		{"documento flex", crlfDocFlex, false, []string{"code", "code_group", "mermaid", "plantuml", "math", "column"}},
		{"documento flex sin front matter", crlfDocFlex[strings.Index(crlfDocFlex, "# Código"):], false, []string{"code", "code_group", "mermaid", "math"}},
		// Sin el grid, que doclang fmt sin --strict no puede escribir.
		{"documento flex sin grid", crlfDocFlex[:strings.Index(crlfDocFlex, "::: grid")], false, []string{"code", "code_group", "mermaid", "plantuml", "math"}},
		{"documento strict", crlfDocStrict, false, []string{"code", "code_group", "mermaid", "plantuml", "math", "column"}},
		{"documento strict sin math-source-v1", strings.Replace(crlfDocStrict, "ast_capabilities: [math-source-v1]\n", "", 1), false, []string{"code", "math"}},
	}
}

func parseAny(src string, slides bool) (*ast.AST, []diagnostics.Diagnostic) {
	p := parser.New(util.NewNoop())
	if slides {
		return p.Parse(src, "s.slidelang")
	}
	return p.ParseDocument(src, "d.doclang")
}

func astJSON(t *testing.T, doc *ast.AST) map[string]any {
	t.Helper()
	if doc == nil {
		t.Fatal("AST nil")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func nodeTypes(v any, into map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		if s, ok := x["type"].(string); ok {
			into[s] = true
		}
		for _, e := range x {
			nodeTypes(e, into)
		}
	case []any:
		for _, e := range x {
			nodeTypes(e, into)
		}
	}
}

// El AST, posiciones incluidas, y los diagnósticos de una fuente con CRLF, con
// LF y CRLF mezclados o con BOM y CRLF son los de su versión LF, y ninguna
// cadena del AST tiene un "\r".
func TestCRLF_VerbatimBlocksMatchLF(t *testing.T) {
	for _, c := range crlfCases() {
		t.Run(c.name, func(t *testing.T) {
			lfDoc, lfDiags := parseAny(c.src, c.slides)
			if msgs := errorMessagesOf(lfDiags); len(msgs) > 0 {
				t.Fatalf("la versión LF debe compilar: %v", msgs)
			}
			want := astJSON(t, lfDoc)
			types := map[string]bool{}
			nodeTypes(want, types)
			for _, ty := range c.want {
				if !types[ty] {
					t.Fatalf("la versión LF no tiene un nodo %q; tiene %v", ty, types)
				}
			}
			variants := map[string]string{
				"CRLF":                 toCRLF(c.src),
				"LF y CRLF mezclados":  mixedEndings(c.src),
				"CRLF sin salto final": toCRLF(strings.TrimSuffix(c.src, "\n")),
			}
			if !c.slides {
				// Una presentación exige el "---" en el primer byte.
				variants["BOM y CRLF"] = "\xef\xbb\xbf" + toCRLF(c.src)
			}
			for name, src := range variants {
				lf := c.src
				if name == "CRLF sin salto final" {
					lf = strings.TrimSuffix(c.src, "\n")
				}
				wantDoc, wantDiags := parseAny(lf, c.slides)
				wantJSON := astJSON(t, wantDoc)
				doc, diags := parseAny(src, c.slides)
				got := astJSON(t, doc)
				for _, p := range stringsWithCR(got, "") {
					t.Errorf("%s: un \\r de la fuente llegó a %s", name, p)
				}
				if !reflect.DeepEqual(got, wantJSON) {
					gj, _ := json.MarshalIndent(got, "", " ")
					wj, _ := json.MarshalIndent(wantJSON, "", " ")
					t.Errorf("%s: el AST difiere del de LF:\n got %s\nwant %s", name, gj, wj)
				}
				if !reflect.DeepEqual(diagKeys(diags), diagKeys(wantDiags)) {
					t.Errorf("%s: diagnósticos distintos a los de LF:\n got %v\nwant %v", name, diagKeys(diags), diagKeys(wantDiags))
				}
			}
		})
	}
}

// fmt de una fuente CRLF escribe lo mismo que fmt de su versión LF: solo LF,
// idempotente y con el mismo AST al volver a leerlo. Las presentaciones con
// FormatStrict (slidelang fmt), los documentos con FormatDocument (doclang
// fmt) y con FormatDocumentStrict (doclang fmt --strict).
func TestCRLF_FormatWritesLF(t *testing.T) {
	type formatter_ struct {
		name   string
		format func(*ast.AST) (string, error)
	}
	for _, c := range crlfCases() {
		formats := []formatter_{{"FormatStrict", formatter.FormatStrict}}
		if !c.slides {
			formats = []formatter_{{"FormatDocument", formatter.FormatDocument}, {"FormatDocumentStrict", formatter.FormatDocumentStrict}}
		}
		for _, f := range formats {
			t.Run(c.name+"/"+f.name, func(t *testing.T) {
				run := func(src string) (string, bool) {
					t.Helper()
					doc, diags := parseAny(src, c.slides)
					if len(errorMessagesOf(diags)) > 0 {
						t.Fatalf("errores: %v", errorMessagesOf(diags))
					}
					out, err := f.format(doc)
					if err != nil {
						// La misma fuente LF tampoco se puede escribir en este
						// dialecto (se comprueba abajo).
						return err.Error(), false
					}
					return out, true
				}
				lfOut, lfOK := run(c.src)
				crlfOut, crlfOK := run(toCRLF(c.src))
				if lfOK != crlfOK || lfOut != crlfOut {
					t.Fatalf("fmt con CRLF difiere de fmt con LF:\n got %q\nwant %q", crlfOut, lfOut)
				}
				if !lfOK {
					t.Skipf("este dialecto no puede escribir la fuente: %s", lfOut)
				}
				if strings.Contains(crlfOut, "\r") {
					t.Errorf("fmt escribió un \\r: %q", crlfOut)
				}
				again, _ := run(crlfOut)
				if again != crlfOut {
					t.Errorf("fmt no es idempotente:\n%q\nluego\n%q", crlfOut, again)
				}
				first, _ := parseAny(crlfOut, c.slides)
				second, _ := parseAny(again, c.slides)
				if !reflect.DeepEqual(astJSON(t, first), astJSON(t, second)) {
					t.Errorf("la salida de fmt no vuelve a dar el mismo AST")
				}
			})
		}
	}
}

// Las API públicas de cada parser leen CRLF como LF, no solo Parse y
// ParseDocument.
func TestCRLF_PublicParsersMatchLF(t *testing.T) {
	body := withFences("'''go\nx := 1\n\ny := 2\n'''\n\n<<mermaid>>\ngraph TD\n  A --> B\n<<end>>\n")
	for name, c := range map[string]struct {
		body  string
		parse func(string) (*ast.AST, []diagnostics.Diagnostic)
	}{
		"NewStrictParser": {"SLIDE s1\n  CODE go\n    x := 1\n\n    y := 2\n", func(s string) (*ast.AST, []diagnostics.Diagnostic) {
			return parser.NewStrictParser(s, util.NewNoop()).Parse()
		}},
		"NewFlexParser": {body, func(s string) (*ast.AST, []diagnostics.Diagnostic) {
			return parser.NewFlexParser(s, util.NewNoop()).Parse()
		}},
		"NewDocumentFlexParser": {body, func(s string) (*ast.AST, []diagnostics.Diagnostic) {
			return parser.NewDocumentFlexParser(s, util.NewNoop()).Parse()
		}},
		"NewDocumentFlexParserWithNormalization": {body, func(s string) (*ast.AST, []diagnostics.Diagnostic) {
			return parser.NewDocumentFlexParserWithNormalization(s, util.NewNoop()).Parse()
		}},
		"NewDocumentStrictParser": {"SECTION \"A\"\n  CODE go\n    x := 1\n\n    y := 2\n", func(s string) (*ast.AST, []diagnostics.Diagnostic) {
			return parser.NewDocumentStrictParser(s, util.NewNoop()).Parse()
		}},
	} {
		t.Run(name, func(t *testing.T) {
			want, wantDiags := c.parse(c.body)
			if msgs := errorMessagesOf(wantDiags); len(msgs) > 0 {
				t.Fatalf("la versión LF debe compilar: %v", msgs)
			}
			got, diags := c.parse(toCRLF(c.body))
			gj, wj := astJSON(t, got), astJSON(t, want)
			for _, p := range stringsWithCR(gj, "") {
				t.Errorf("un \\r de la fuente llegó a %s", p)
			}
			if !reflect.DeepEqual(gj, wj) {
				t.Errorf("el AST con CRLF difiere del de LF")
			}
			if !reflect.DeepEqual(diagKeys(diags), diagKeys(wantDiags)) {
				t.Errorf("diagnósticos distintos a los de LF:\n got %v\nwant %v", diagKeys(diags), diagKeys(wantDiags))
			}
		})
	}
}

// Un "\r" que no va antes de un "\n" no es final de línea: se queda en su
// línea, y un archivo que solo usa "\r" sigue siendo una sola línea. Los
// "\r" seguidos antes de un "\n" son todos del final de línea.
func TestCRLF_LoneCRIsNotALineEnding(t *testing.T) {
	codeOf := func(t *testing.T, src string) string {
		t.Helper()
		doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
		if msgs := errorMessagesOf(diags); len(msgs) > 0 {
			t.Fatalf("errores: %v", msgs)
		}
		var out []string
		_ = ast.Walk(doc, func(n ast.Node) error {
			if c, ok := n.(*ast.CodeElement); ok {
				out = append(out, c.Content)
			}
			return nil
		})
		if len(out) != 1 {
			t.Fatalf("se esperaba un bloque de código, got %q", out)
		}
		return out[0]
	}
	if got := codeOf(t, withFences("# A\r\n\r\n'''\r\na\rb\r\nc\r\r\n'''\r\n")); got != "a\rb\nc" {
		t.Errorf("código = %q, want %q", got, "a\rb\nc")
	}
	doc, _ := parser.New(util.NewNoop()).ParseDocument("---\rmode: strict\r---\r\rSECTION \"A\"\r", "d.doclang")
	if doc != nil && doc.FrontMatter != nil && doc.FrontMatter.Mode == "strict" {
		t.Errorf("un archivo que solo usa \\r se leyó con front matter strict")
	}
}

// Un archivo que termina en "\r", sin "\n" después, con CRLF o con LF en el
// resto: esa racha de "\r" es el final de línea del archivo, así que el AST
// es el del archivo sin ella y fmt es idempotente. Hasta v2.62.0 el "\r" se
// quedaba en el contenido del último bloque. Con la primera versión de
// lineend.ToLF, que lo dejaba, fmt escribía esa línea seguida de "\n" y al
// releer ese "\r\n" era un CRLF: la segunda pasada de fmt (o fmt --check
// después de fmt --write) daba otro texto en un <<mermaid>>, una columna sin
// typed, un :::code-group o una cerca sin cerrar. Un CODE al final ya era
// idempotente, porque fmt no le agrega "\n"; la prueba lo cubre por el AST.
func TestCRLF_TrailingCRAtEndOfFile(t *testing.T) {
	const sp = "---\nmode: strict\n---\nSLIDE content\n  title: \"S\"\n"
	const sd = "---\nmode: strict\n---\nSECTION \"A\"\n"
	cases := []struct {
		name, src string
		slides    bool
	}{
		{"presentación strict, <<mermaid>>", sp + "  <<mermaid>>\n    graph TD\n    A-->B", true},
		{"presentación strict, CODE", sp + "  CODE go\n    x\n    y", true},
		{"presentación strict, columna sin typed", sp + "  <<grid>>\n  <<column>>\n    c1", true},
		{"presentación strict, :::code-group", sp + "  :::code-group\n  " + fence + "go [a]\n  x", true},
		{"presentación flex, cerca mermaid", "---\nmode: flex\n---\n# S\n\n" + fence + "mermaid\ngraph TD\n" + fence, true},
		{"documento strict, <<mermaid>>", sd + "  <<mermaid>>\n    graph TD\n    A-->B", false},
		{"documento strict, CODE", sd + "  CODE go\n    x\n    y", false},
		{"documento strict, columna sin typed", sd + "  <<grid>>\n  <<column>>\n    c1", false},
		{"documento flex, cerca sin cerrar", "# A\n\n" + fence + "go\nx\ny", false},
		{"documento flex, <<mermaid>>", "# A\n\n<<mermaid>>\ngraph TD\nA-->B", false},
	}
	for _, c := range cases {
		format := func(t *testing.T, src string) (string, error) {
			t.Helper()
			doc, diags := parseAny(src, c.slides)
			if msgs := errorMessagesOf(diags); len(msgs) > 0 {
				t.Fatalf("errores: %v\n%q", msgs, src)
			}
			switch {
			case c.slides:
				return formatter.FormatStrict(doc)
			case strings.Contains(src, "mode: strict"):
				return formatter.FormatDocumentStrict(doc)
			default:
				return formatter.FormatDocument(doc)
			}
		}
		for name, src := range map[string]string{"LF": c.src + "\r", "CRLF": toCRLF(c.src) + "\r", "LF, dos \\r": c.src + "\r\r"} {
			t.Run(c.name+"/"+name, func(t *testing.T) {
				want, _ := parseAny(c.src, c.slides)
				got, _ := parseAny(src, c.slides)
				gj := astJSON(t, got)
				for _, p := range stringsWithCR(gj, "") {
					t.Errorf("un \\r del final del archivo llegó a %s", p)
				}
				if !reflect.DeepEqual(gj, astJSON(t, want)) {
					t.Errorf("el AST difiere del del archivo sin el \\r final")
				}
				out, err := format(t, src)
				if err != nil {
					t.Fatalf("fmt: %v", err)
				}
				again, err := format(t, out)
				if err != nil {
					t.Fatalf("fmt de la salida de fmt: %v", err)
				}
				if again != out {
					t.Errorf("fmt no es idempotente:\n%q\nluego\n%q", out, again)
				}
				if strings.Contains(out, "\r") {
					t.Errorf("fmt escribió un \\r: %q", out)
				}
			})
		}
	}
}
