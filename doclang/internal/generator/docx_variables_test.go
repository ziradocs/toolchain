// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/renderer"
)

// Oráculo de docxProseVariables: para cada texto, el DOCX sustituye
// exactamente las mismas {{variables}} que el HTML de core con código literal
// (RenderElementToHTML con LiteralCode). Cada variable sale una vez por texto
// y vale un centinela, así que alcanza con ver qué centinelas llegaron. Los
// textos se arman al azar, con semilla fija, de los pedazos que mueven la
// partición en código: backticks sueltos y en corridas, cercas, saltos de
// línea, items de lista, sangrías de continuación y barras invertidas.
func TestDocxProseVariablesMatchesCoreHTML(t *testing.T) {
	const names = 8
	vars := map[string]interface{}{}
	for i := 0; i < names; i++ {
		vars[fmt.Sprintf("v%d", i)] = fmt.Sprintf("ZQ%dZ", i)
	}
	pieces := []string{"x", "y z", " ", "`", "`", "``", "```", "```go", "\n", "\n", "\n", "\n  ", "\n- ", "\n1. ", "\n2. ", "\n   ", "\\", "*", "\n\n"}
	rng := rand.New(rand.NewSource(565))
	ctx := renderer.NewDefaultRenderContext()
	ctx.LiteralCode = true
	pos := diagnostics.NewPosition(1, 1)
	for n := 0; n < 4000; n++ {
		var b strings.Builder
		next := 0
		for k := rng.Intn(14) + 2; k > 0; k-- {
			if next < names && rng.Intn(3) == 0 {
				fmt.Fprintf(&b, "{{v%d}}", next)
				next++
				continue
			}
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		text := b.String()
		if next == 0 {
			continue
		}
		for _, c := range []struct {
			layout docxProseLayout
			elem   ast.Element
		}{
			{docxLayoutLines, ast.NewTextElement(pos, text)},
			{docxLayoutLists, &ast.QuoteElement{BaseNode: ast.BaseNode{Position: pos}, Content: text}},
			{docxLayoutLists, &ast.SpecialBlockElement{BaseNode: ast.BaseNode{Position: pos}, BlockType: "info", Content: text}},
		} {
			html := renderer.RenderElementToHTML(c.elem, vars, ctx)
			ours := docxProseVariables(text, vars, c.layout)
			for i := 0; i < next; i++ {
				sentinel := fmt.Sprintf("ZQ%dZ", i)
				if strings.Contains(html, sentinel) != strings.Contains(ours, sentinel) {
					t.Fatalf("%T %q: {{v%d}} substituted by core HTML %v, by DOCX %v\nHTML: %s\nDOCX: %q",
						c.elem, text, i, strings.Contains(html, sentinel), strings.Contains(ours, sentinel), html, ours)
				}
			}
		}
	}
}

// docxVariablesFixture usa {{variables}} del front matter (texto, número,
// fecha y las predefinidas) en encabezados de sección y de nivel 2 a 6,
// párrafos, listas, tareas, celdas, una cita, un callout, un quiz, las dos
// clases de columna de un grid y los pies de una ecuación, un diagrama y un
// video, y también dentro de code spans y de una cerca, donde quedan
// literales. docxVariablesInlined es el mismo documento con cada valor
// escrito a mano donde el HTML lo sustituye, en la forma que le da el HTML
// (la fecha de YAML sale como time.Time).
const docxVariablesFrontMatter = "---\ntitle: Informe\nauthor: Ana\ndate: 2026-11-28\nvariables:\n  cliente: ACME\n  monto: 1500\n  fecha: 2026-01-15\n---\n\n"

const docxVariablesFixture = docxVariablesFrontMatter + "# Resumen {{cliente}}\n\n" +
	"Texto de {{title}} para {{cliente}} por {{monto}} el {{fecha}}, con `{{title}}` literal. Ver [el anexo](#anexo-informe).\n\n" +
	"```go\nx := \"{{title}}\"\n```\n\n" +
	"## Nivel 2 {{title}} y `{{title}}`\n\n### Nivel 3 {{cliente}}\n\n#### Nivel 4 {{author}}\n\n##### Nivel 5 {{date}}\n\n###### Nivel 6 {{monto}}\n\n" +
	"- Item {{cliente}}\n  - Sub {{title}} con `{{title}}`\n- Otro **{{author}}**\n\n1. Orden {{monto}}\n\n" +
	"- [ ] Tarea {{cliente}}\n- [x] Hecha {{title}}\n\n" +
	"| Col {{title}} | B |\n|---|---|\n| {{cliente}} | `{{cliente}}` |\n\n" +
	"> Cita de {{author}} sobre {{title}}\n> — {{author}}\n\n" +
	"::: info Aviso {{cliente}}\nProsa del bloque {{title}}.\n- item del bloque {{cliente}} y `{{cliente}}`\n:::\n\n" +
	"<<math>>\nE = mc^2\ncaption: \"Ecuación de {{cliente}}\"\n<<end>>\n\n" +
	"<<mermaid title=\"Diagrama de {{cliente}}\">>\nflowchart LR\n  A --> B\n<<end>>\n\n" +
	"<<video src=\"https://example.com/demo.mp4\" caption=\"Video de {{cliente}}\">>\n\n" +
	"::: grid\n::: column\nColumna de {{cliente}} y `{{cliente}}`\n## Col {{title}}\n:::\n::: column typed\nTipada de {{author}}.\n:::\n:::\n\n" +
	"<<quiz>>\nquestion: \"¿Quién firma {{title}}?\"\noptions: [\"{{author}}\", \"Otro\"]\nanswer: 0\nexplanation: \"Lo firma {{author}}.\"\n<<end>>\n\n" +
	"# Anexo {{title}}\n\nMás texto de {{title}}.\n"

const docxVariablesInlined = docxVariablesFrontMatter + "# Resumen ACME\n\n" +
	"Texto de Informe para ACME por 1500 el 2026-01-15 00:00:00 +0000 UTC, con `{{title}}` literal. Ver [el anexo](#anexo-informe).\n\n" +
	"```go\nx := \"{{title}}\"\n```\n\n" +
	"## Nivel 2 Informe y `{{title}}`\n\n### Nivel 3 ACME\n\n#### Nivel 4 Ana\n\n##### Nivel 5 2026-11-28\n\n###### Nivel 6 1500\n\n" +
	"- Item ACME\n  - Sub Informe con `{{title}}`\n- Otro **Ana**\n\n1. Orden 1500\n\n" +
	"- [ ] Tarea ACME\n- [x] Hecha Informe\n\n" +
	"| Col Informe | B |\n|---|---|\n| ACME | `{{cliente}}` |\n\n" +
	"> Cita de Ana sobre Informe\n> — Ana\n\n" +
	"::: info Aviso ACME\nProsa del bloque Informe.\n- item del bloque ACME y `{{cliente}}`\n:::\n\n" +
	"<<math>>\nE = mc^2\ncaption: \"Ecuación de ACME\"\n<<end>>\n\n" +
	"<<mermaid title=\"Diagrama de ACME\">>\nflowchart LR\n  A --> B\n<<end>>\n\n" +
	"<<video src=\"https://example.com/demo.mp4\" caption=\"Video de ACME\">>\n\n" +
	"::: grid\n::: column\nColumna de ACME y `{{cliente}}`\n## Col Informe\n:::\n::: column typed\nTipada de Ana.\n:::\n:::\n\n" +
	"<<quiz>>\nquestion: \"¿Quién firma Informe?\"\noptions: [\"Ana\", \"Otro\"]\nanswer: 0\nexplanation: \"Lo firma Ana.\"\n<<end>>\n\n" +
	"# Anexo Informe\n\nMás texto de Informe.\n"

// docxVariablesOpts: TOC y numeración (el TOC estático repite los
// encabezados) y sin Chromium (la ecuación sale como marcador con su pie).
func docxVariablesOpts(t *testing.T) GeneratorOptions {
	return GeneratorOptions{TOC: true, Numbering: true, ChromiumPath: filepath.Join(t.TempDir(), "no-chromium")}
}

// Issue #565: el DOCX de un documento con {{variables}} es, byte a byte, el
// DOCX del mismo documento con los valores escritos a mano donde el HTML los
// sustituye: mismos textos en el cuerpo, la tabla de contenido y los
// encabezados, mismos marcadores y mismos vínculos internos. Antes el DOCX
// decía {{title}} en todos esos lugares.
func TestDOCXVariablesMatchInlinedValues(t *testing.T) {
	got, _ := generateDocxFromSource(t, docxVariablesFixture, docxVariablesOpts(t))
	want, _ := generateDocxFromSource(t, docxVariablesInlined, docxVariablesOpts(t))
	if got != want {
		t.Errorf("document.xml with {{variables}} differs from the one with the values written in:\n%s\nwant:\n%s", docxVisibleText(got), docxVisibleText(want))
	}
	// Lo que queda literal es solo el código: dos code spans de {{title}} en
	// el cuerpo, uno en el encabezado de nivel 2 y otro en su entrada del
	// TOC, la cerca, y tres code spans de {{cliente}}.
	text := docxVisibleText(got)
	if n := strings.Count(text, "{{"); n != 8 {
		t.Errorf("want 8 literal {{…}} (all of them code), got %d:\n%s", n, text)
	}
	for _, want := range []string{"1. Anexo Informe", "Nivel 6 1500", "2026-01-15 00:00:00 +0000 UTC", "Más texto de Informe.", "Diagrama de ACME", "Video de ACME", "Columna de ACME", "Col Informe", "Tipada de Ana."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q:\n%s", want, text)
		}
	}
}

// Con typed-headings-v1 los encabezados bajan a su forma legada antes del
// DOCX, y sustituyen igual.
func TestDOCXVariablesTypedHeadings(t *testing.T) {
	typed := strings.Replace(docxVariablesFixture, "variables:\n", "ast_capabilities: [typed-headings-v1]\nvariables:\n", 1)
	got, _ := generateDocxFromSource(t, typed, docxVariablesOpts(t))
	want, _ := generateDocxFromSource(t, docxVariablesInlined, docxVariablesOpts(t))
	if got != want {
		t.Errorf("typed headings: document.xml differs from the inlined one:\n%s\nwant:\n%s", docxVisibleText(got), docxVisibleText(want))
	}
}

// Un valor que trae {{otra}} queda literal, como en el HTML: se sustituye una
// sola vez, también en el alt de una imagen inline que no se encontró.
func TestDOCXVariablesSubstituteOnce(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  a: \"{{b}}\"\n  b: B\n---\n\n# Sección {{a}}\n\n## Sub {{a}}\n\nPárrafo {{a}} y {{b}} con ![alt {{a}}](falta.png).\n\n- item {{a}}\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	text := docxVisibleText(xml)
	for _, want := range []string{"Sección {{b}}", "Sub {{b}}", "Párrafo {{b}} y B con ", "alt {{b}}", "item {{b}}"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q:\n%s", want, text)
		}
	}
}

// Sin variables en la prosa, el DOCX no cambia: un encabezado con un code
// span de {{x}} se escribe desde su Content como antes, no se vuelve a armar.
func TestDOCXVariablesLeaveHeadingsWithoutThemAlone(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	heading := ast.NewRawHTMLTextElement(pos, `<h2 id="x">Hecho a mano</h2>`)
	heading.Level = 2
	heading.HeadingSource = "Fuente `{{title}}` distinta"
	heading.HeadingContent = heading.Content
	g := &DOCXGenerator{variables: map[string]interface{}{"title": "T"}}
	if got := g.textWithVariables(heading); got != heading {
		t.Errorf("a heading whose source only has {{title}} in code was rebuilt: %q", got.Content)
	}
	// Un --filter que dejó el HTML sin fuente: se sustituye entre etiquetas y
	// fuera de <code>, como ProcessVariablesEscapeValues con código literal.
	filtered := ast.NewRawHTMLTextElement(pos, `<h3 id="y">De {{title}} y <code>{{title}}</code> &lt;{{title}}&gt;</h3>`)
	filtered.Level = 3
	if got := g.textWithVariables(filtered).Content; got != `<h3 id="y">De T y <code>{{title}}</code> &lt;T&gt;</h3>` {
		t.Errorf("filtered heading = %q", got)
	}
}
