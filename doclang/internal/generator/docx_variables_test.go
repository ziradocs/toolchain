// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"html"
	"math"
	"math/rand"
	"path/filepath"
	"regexp"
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
	"Texto de Informe para ACME por 1500 el @FECHA@, con `{{title}}` literal. Ver [el anexo](#anexo-informe).\n\n" +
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

// docxFecha es como escribe {{fecha}} (una fecha sin comillas) el core con el
// que se compila: 2026-01-15 desde el issue #560, y con el formato de
// time.Time ("2026-01-15 00:00:00 +0000 UTC") en un core publicado anterior.
func docxFecha(t *testing.T) string {
	return fmt.Sprintf("%v", parseDocLang(t, docxVariablesFrontMatter+"# T\n").FrontMatter.BuildVariables()["fecha"])
}

// docxVariablesInlinedFor es docxVariablesInlined con la fecha que escribe el
// core con el que se compila.
func docxVariablesInlinedFor(t *testing.T) string {
	return strings.ReplaceAll(docxVariablesInlined, "@FECHA@", docxFecha(t))
}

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
	want, _ := generateDocxFromSource(t, docxVariablesInlinedFor(t), docxVariablesOpts(t))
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
	// Con un core que ya escribe las fechas como texto, la fecha es la que
	// escribió el autor, no la que dice docxFecha.
	if coreWritesVariablesAsText(t) && docxFecha(t) != "2026-01-15" {
		t.Errorf("{{fecha}} = %q, want 2026-01-15", docxFecha(t))
	}
	for _, want := range []string{"1. Resumen ACME", "2. Anexo Informe", "Nivel 6 1500", "el " + docxFecha(t) + ",", "Más texto de Informe.", "Diagrama de ACME", "Video de ACME", "Columna de ACME", "Col Informe", "Tipada de Ana."} {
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
	want, _ := generateDocxFromSource(t, docxVariablesInlinedFor(t), docxVariablesOpts(t))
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
	// Un valor con salto de línea sale como espacio, que es como se ve en el
	// HTML: con el salto adentro, el regex que saca el texto del encabezado
	// no lo leería y el Word mostraría el HTML crudo.
	g.variables["n"] = "Calle 1\nCDMX\n"
	nl := ast.NewRawHTMLTextElement(pos, `<h3 id="z">Dir {{n}} fin</h3>`)
	nl.Level = 3
	if got := g.textWithVariables(nl).Content; got != `<h3 id="z">Dir Calle 1 CDMX fin</h3>` {
		t.Errorf("filtered heading with a newline value = %q", got)
	}
	doc := astWithElements(nl)
	doc.FrontMatter.Variables = map[string]interface{}{"n": "Calle 1\nCDMX\n"}
	xml := buildDOCXXML(t, doc, GeneratorOptions{TOC: true})
	if text := docxVisibleText(xml); strings.Contains(text, "<h3") || strings.Count(text, "Dir Calle 1 CDMX fin") != 2 {
		t.Errorf("filtered heading in the DOCX (body and TOC): %q", text)
	}
}

// docxStyledTexts es el texto de cada párrafo de document.xml, con "\n" por
// cada w:br, y su estilo.
func docxStyledTexts(xml string) []string {
	var out []string
	for _, p := range regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`).FindAllString(xml, -1) {
		var b strings.Builder
		for _, m := range regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>|<w:br>`).FindAllStringSubmatch(p, -1) {
			if m[0] == "<w:br>" {
				b.WriteString("\n")
			} else {
				b.WriteString(html.UnescapeString(m[1]))
			}
		}
		style := ""
		if m := regexp.MustCompile(`<w:pStyle w:val="([^"]+)"`).FindStringSubmatch(p); m != nil {
			style = m[1] + ": "
		}
		if strings.TrimSpace(b.String()) != "" {
			out = append(out, style+b.String())
		}
	}
	return out
}

func hasParagraph(paras []string, want string) bool {
	for _, p := range paras {
		if p == want {
			return true
		}
	}
	return false
}

// Un valor de bloque de YAML (`|` o `>`) trae un salto de línea, también al
// final. En un encabezado, como en el HTML, el valor va en una línea, en el
// cuerpo y en el TOC estático (el salto del final se va y cada salto de
// adentro es un espacio): el mismo texto que con --filter y que el
// título de una sección. Antes el DOCX lo escribía como un salto de línea de
// Word en un encabezado de nivel 2 a 6 (el <br> que el HTML ponía) y como
// espacio con --filter. Antes del arreglo de la revisión de #567 el
// encabezado salía con su HTML crudo (`<h2 id=…>Sub Calle 1 fin</h2>`), en
// el cuerpo y en el TOC, también con typed-headings-v1.
func TestDOCXVariablesBlockScalarInHeadings(t *testing.T) {
	const fm = "---\ntitle: T\nvariables:\n  v: |\n    Calle 1\n  w: >\n    Plegado\n  a: ZZ\n"
	const body = "---\n\n# Uno\n\n## Sub {{v}} fin\n\n### Otro {{w}}\n\nVer [s](#sub-v-fin).\n"
	for name, src := range map[string]string{
		"legacy": fm + body,
		"typed":  fm + "ast_capabilities: [typed-headings-v1]\n" + body,
	} {
		t.Run(name, func(t *testing.T) {
			xml, _ := generateDocxFromSource(t, src, GeneratorOptions{TOC: true})
			paras := docxStyledTexts(xml)
			if strings.Contains(strings.Join(paras, "|"), "<h") {
				t.Fatalf("raw heading HTML in the DOCX: %q", paras)
			}
			for _, want := range []string{"Heading2: Sub Calle 1 fin", "Heading3: Otro Plegado"} {
				if !hasParagraph(paras, want) {
					t.Errorf("missing %q in %q", want, paras)
				}
			}
			// El índice lleva un párrafo por entrada, con el estilo de su nivel.
			if !hasParagraph(paras, "TOC2: Sub Calle 1 fin") || !hasParagraph(paras, "TOC3: Otro Plegado") {
				t.Errorf("TOC entries in %q", paras)
			}
			if links := docxLinks(xml); len(links) != 1 {
				t.Errorf("the link to the heading is gone: %v", links)
			}
		})
	}
}

// Un valor con saltos de línea no parte la prosa de una cita, un callout,
// un item ni una columna de grid: queda en su párrafo con un salto de línea
// de Word, como el <br> del HTML, y un "- dos" o un "# tres" del valor no
// abre una lista ni un encabezado. Un valor "- x" al principio de una línea
// de una cita sí abre una lista, como en el HTML, que parte la prosa sobre el
// texto ya sustituido.
func TestDOCXVariablesValueDoesNotSplitProse(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  v: \"uno\\n- dos\\n# tres\"\n  w: >\n    Plegado\n  b: \"- lista\"\n---\n\n# Uno\n\n" +
		"> Cita {{v}}\n> sigue\n\n::: info X\nCuerpo {{w}} sigue\n:::\n\n- item {{v}}\n- otro\n\n" +
		"::: grid\n::: column\nCol {{v}}\n:::\n::: column\nB\n:::\n:::\n\n> {{b}}\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	paras := docxStyledTexts(xml)
	for _, want := range []string{
		"Cita uno\n- dos\n# tres\nsigue",
		"Cuerpo Plegado\n sigue",
		"item uno\n- dos\n# tres",
		"Col uno\n- dos\n# tres",
		"lista",
	} {
		if !hasParagraph(paras, want) {
			t.Errorf("missing paragraph %q in %q", want, paras)
		}
	}
	for _, p := range paras {
		if strings.HasPrefix(p, "Heading") && !strings.HasPrefix(p, "Heading1: Uno") {
			t.Errorf("a value opened a heading: %q", p)
		}
	}
}

// Un valor "## x" en un párrafo no lo vuelve encabezado: qué es un
// encabezado lo dice la fuente, como en el HTML (que escribe `<p>## x</p>`).
func TestDOCXVariablesValueDoesNotMakeAHeading(t *testing.T) {
	xml, _ := generateDocxFromSource(t, "---\ntitle: T\nvariables:\n  a: \"## Hache\"\n---\n\n# Uno\n\n{{a}}\n", GeneratorOptions{TOC: true})
	paras := docxStyledTexts(xml)
	if !hasParagraph(paras, "## Hache") || strings.Count(xml, "Heading2") != 0 {
		t.Errorf("paragraphs = %q", paras)
	}
}

// El título elevado compara el título del front matter y el primer
// encabezado con sus {{variables}} sustituidas de los dos lados: `# {{title}}`
// con title: Informe y `# Informe {{author}}` con title: "Informe {{author}}"
// salen una sola vez, como Heading1 en el lugar del título.
func TestDOCXVariablesHoistedTitle(t *testing.T) {
	for name, c := range map[string]struct{ src, heading string }{
		"variable in the heading":    {"---\ntitle: Informe\n---\n\n# {{title}}\n\nTexto.\n", "Heading1: Informe"},
		"variable in both":           {"---\ntitle: \"Informe {{author}}\"\nauthor: Ana\n---\n\n# Informe {{author}}\n\nTexto.\n", "Heading1: Informe Ana"},
		"variable only in the title": {"---\ntitle: \"Informe {{author}}\"\nauthor: Ana\n---\n\n# Informe Ana\n\nTexto.\n", "Heading1: Informe Ana"},
	} {
		t.Run(name, func(t *testing.T) {
			xml, _ := generateDocxFromSource(t, c.src, GeneratorOptions{})
			paras := docxStyledTexts(xml)
			if len(paras) < 1 || paras[0] != c.heading || strings.Count(xml, "Heading1") != 1 {
				t.Errorf("paragraphs = %q, want %q first and only once", paras, c.heading)
			}
		})
	}
}

// Oráculo de docxHTMLVariables (un encabezado que llega sin fuente, por un
// --filter): el resultado es, byte a byte, el de core con código literal
// (HeadingContentHTML, que usa ProcessVariablesEscapeValues), en HTML armado
// al azar con semilla fija con runas que cambian de largo al pasar a
// minúsculas (Ⱥ, İ, K), etiquetas <code> en mayúsculas y con atributos, y un
// "<code>" dentro de un atributo. Antes de la revisión, las posiciones se
// calculaban sobre el texto en minúsculas y con Ⱥ el DOCX entraba en pánico.
func TestDocxHTMLVariablesMatchesCore(t *testing.T) {
	vars := map[string]interface{}{"v": "A & <b>", "w": 42}
	pieces := []string{"Ⱥ", "İ", "K", "ß", "x", " ", "{{v}}", "{{w}}", "{{nope}}", "<code>", "</code>", "<CODE class=\"k\">", "</CODE>",
		"<a href=\"#a\" title=\"<code>{{v}}\">", "</a>", "<strong>", "</strong>", "&amp;", "<codex>", "<span lang=\"es\">", "</span>"}
	ctx := renderer.NewDefaultRenderContext()
	ctx.LiteralCode = true
	rng := rand.New(rand.NewSource(395))
	check := func(inner string) {
		content := `<h2 id="sub">` + inner + `</h2>`
		el := ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), content)
		el.Level = 2
		want := renderer.RenderElementToHTML(el, vars, ctx)
		if got := docxHTMLVariables(content, vars); got != want {
			t.Fatalf("%q:\nDOCX %q\ncore %q", content, got, want)
		}
	}
	check(strings.Repeat("Ⱥ", 30) + " <code>c</code>{{v}}")
	check("Ⱥ <code>K{{v}}</code> {{v}}")
	for n := 0; n < 3000; n++ {
		var b strings.Builder
		for k := rng.Intn(12) + 1; k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		check(b.String())
	}
}

// Un valor con backticks en un encabezado no forma code spans: rebuildHeading
// los marca mientras corre el Markdown inline y después los devuelve, como
// core. El encabezado y su entrada del TOC dicen a`b`c, sin ninguna marca de
// uso privado en document.xml.
func TestDOCXVariablesHeadingBacktickValue(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  s: \"a`b`c\"\n  a: ZZ\n---\n\n# Uno\n\n## Sub {{s}} fin\n\n## Head ![a {{a}}](falta.png)\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{TOC: true})
	paras := docxStyledTexts(xml)
	if !hasParagraph(paras, "Heading2: Sub a`b`c fin") || !hasParagraph(paras, "TOC2: Sub a`b`c fin") {
		t.Errorf("backtick value in a heading: %q", paras)
	}
	for _, r := range xml {
		if r >= 0xE000 && r <= 0xF8FF {
			t.Fatalf("private-use mark %U left in document.xml", r)
		}
	}
	// El alt de la imagen del encabezado sale de la fuente ya sustituida.
	if !strings.Contains(strings.Join(paras, "|"), "a ZZ") {
		t.Errorf("heading image alt without its variable: %q", paras)
	}
}

// El salto de línea de un valor es un espacio también cuando al encabezado
// le sigue Markdown (el texto antes de una etiqueta), y no deja marcas.
func TestDOCXVariablesHeadingBreakBeforeMarkup(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  v: |\n    Calle 1\n  a: ZZ\n---\n\n# Uno\n\n## Sub {{v}} **fin**\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	if paras := docxStyledTexts(xml); !hasParagraph(paras, "Heading2: Sub Calle 1 fin") {
		t.Errorf("paragraphs = %q", paras)
	}
}

// Dentro de una etiqueta (el alt de una imagen que sí se inserta) el salto de
// línea de un valor es un espacio, como en el HTML: la descripción de la
// imagen dice "uno dos".
func TestDOCXVariablesHeadingNewlineInsideTag(t *testing.T) {
	dir := t.TempDir()
	writePNGs(t, dir, "p.png")
	src := "---\ntitle: T\nvariables:\n  n: \"uno\\ndos\"\n---\n\n# Uno\n\n## Ver ![{{n}}](p.png) fin\n"
	out := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(parseDocLang(t, src), out, GeneratorOptions{Format: "docx", AssetRoot: dir, SourceDir: dir}); err != nil {
		t.Fatal(err)
	}
	xml := docxDocumentXML(t, out)
	if !strings.Contains(xml, `descr="uno dos"`) {
		t.Errorf("image description: %q", regexp.MustCompile(`descr="[^"]*"`).FindAllString(xml, -1))
	}
	// Sin alt, el marcador de una imagen que no está nombra su fuente, que sale
	// del src del HTML del encabezado: el salto de línea del valor es un
	// espacio ahí, no un salto de línea de Word.
	missing, _ := generateDocxFromSource(t, "---\ntitle: T\nvariables:\n  n: \"uno\\ndos\"\n---\n\n# Uno\n\n## Ver ![](<falta {{n}}.png>) fin\n", GeneratorOptions{})
	var heading string
	for _, p := range docxStyledTexts(missing) {
		if strings.HasPrefix(p, "Heading2: ") {
			heading = p
		}
	}
	if !strings.Contains(heading, "falta uno dos.png") || strings.Contains(heading, "\n") {
		t.Errorf("missing image marker in the heading: %q", heading)
	}
}

// Un TextElement sin Level con "## x" (como lo deja un --filter) es un
// encabezado, con sus variables: lo decide la forma de la fuente
// (docxTextIsHeading). Una línea "## x" de una columna cruda de grid, en
// cambio, es un subtítulo de columna (un párrafo en negritas, sin los "#"),
// con sus variables (issue #562).
func TestDOCXVariablesLevellessHeadings(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  v: ZZ\n---\n\n# Uno\n\n::: grid\n::: column\nCol {{v}}\n## ColH {{v}}\n:::\n::: column\nB\n:::\n:::\n"
	doc := parseDocLang(t, src)
	doc.ContentBlocks[len(doc.ContentBlocks)-1].Elements = append(doc.ContentBlocks[len(doc.ContentBlocks)-1].Elements,
		ast.NewTextElement(diagnostics.NewPosition(30, 1), "### Hecho {{v}}"))
	output := filepath.Join(t.TempDir(), "out.docx")
	if err := New(newTestLogger()).Generate(doc, output, GeneratorOptions{Format: "docx"}); err != nil {
		t.Fatal(err)
	}
	paras := docxStyledTexts(docxDocumentXML(t, output))
	for _, want := range []string{"ColH ZZ", "Heading3: Hecho ZZ", "Col ZZ"} {
		if !hasParagraph(paras, want) {
			t.Errorf("missing %q in %q", want, paras)
		}
	}
}

// Una lista o un mapa cuyo texto tiene un salto de línea también va en una
// línea en un encabezado y en su entrada del TOC, sin w:br: antes `## H {{l}}`
// con l: ["uno\ndos"] salía "H [uno", salto de línea de Word, "dos]".
func TestDOCXVariablesListValueInHeadingIsOneLine(t *testing.T) {
	src := "---\ntitle: T\nvariables:\n  l: [\"uno\\ndos\"]\n  m:\n    k: |\n      a\n\n      b\n  z: x\n---\n\n# Uno\n\n## H {{l}} fin\n\n## M {{m}}\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{TOC: true})
	paras := docxStyledTexts(xml)
	for _, want := range []string{"Heading2: H [uno dos] fin", "Heading2: M map[k:a b]"} {
		if !hasParagraph(paras, want) {
			t.Errorf("missing %q in %q", want, paras)
		}
	}
}

// Los espacios del final de la última línea de un valor (y del principio de
// la primera) se van en un encabezado del DOCX, y dos claves de un mapa que
// quedan iguales en una línea dan siempre la misma, como en core y en
// slidelang.
func TestDOCXFlatten_TrimsEdgesAndCollidingKeysAreDeterministic(t *testing.T) {
	if got := docxFlatten("uno  \ndos \n"); got != "uno dos" {
		t.Errorf("docxFlatten = %q, want %q", got, "uno dos")
	}
	v := map[string]interface{}{"a\n": "uno", "a": "dos", "\na": "tres"}
	for i := 0; i < 50; i++ {
		if got := fmt.Sprintf("%v", flatVariables(map[string]interface{}{"m": v})["m"]); got != "map[a:uno]" {
			t.Fatalf("got %q, want map[a:uno]", got)
		}
	}
	src := "---\ntitle: T\nvariables:\n  t: |\n    uno  \n    dos \n  z: x\n---\n\n# Uno\n\n## H {{t}} más\n"
	xml, _ := generateDocxFromSource(t, src, GeneratorOptions{})
	if paras := docxStyledTexts(xml); !hasParagraph(paras, "Heading2: H uno dos más") {
		t.Errorf("paragraphs = %q", paras)
	}
}

// Una clave NaN conserva su valor, como en core (revisión de #598).
func TestDOCXFlatAny_NaNKeyKeepsItsValue(t *testing.T) {
	flat := flatVariables(map[string]interface{}{"m": map[interface{}]interface{}{math.NaN(): "uno\ndos"}})
	if got := fmt.Sprintf("%v", flat["m"]); got != "map[NaN:uno dos]" {
		t.Errorf("got %q", got)
	}
}
