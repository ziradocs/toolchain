// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// headingVariableCases son textos de una sola línea (sin "- " al inicio, para
// que la variante de una línea y la general no puedan diferir) con
// {{variables}} cuyo valor trae sintaxis inline.
var headingVariableCases = []struct {
	name  string
	input string
	vars  map[string]interface{}
}{
	{"destino con esquema bloqueado", "[a]({{v}})", map[string]interface{}{"v": "javascript:alert(1)"}},
	{"destino permitido", "Ver [doc]({{u}})", map[string]interface{}{"u": "https://x.com/p?a=1&b=2"}},
	{"imagen con src de variable", "![logo]({{v}})", map[string]interface{}{"v": "javascript:alert(1)"}},
	{"variable como parte del esquema", "[x](java{{w}})", map[string]interface{}{"w": "script:alert(1)"}},
	// Un placeholder escrito con entidades no es una variable en la fuente,
	// pero el destino se decodifica y el href emitido trae "{{v}}" literal:
	// no se puede sustituir ahí, ni con la fuente ni sin ella.
	{"placeholder con entidades en el destino", "[c](&#123;&#123;v}})", map[string]interface{}{"v": "javascript:alert(1)"}},
	{"placeholder con entidades en el src", "![c](&#123;&#123;v}})", map[string]interface{}{"v": "javascript:alert(1)"}},
	{"cursiva en el valor", "Hola {{n}}", map[string]interface{}{"n": "*Ana*"}},
	{"negrita en el valor", "Hola {{n}}", map[string]interface{}{"n": "**Ana**"}},
	{"enlace en el valor", "Hola {{n}}", map[string]interface{}{"n": "[x](https://x.com)"}},
	{"código en el valor", "Hola {{n}}", map[string]interface{}{"n": "`c`"}},
	{"span de clase en el valor", "Hola {{n}}", map[string]interface{}{"n": "[x]{.danger}"}},
	{"span de idioma en el valor", "Hola {{n}}", map[string]interface{}{"n": "[bonjour]{lang=fr}"}},
	{"HTML en el valor", "Hola {{n}}", map[string]interface{}{"n": "<b>x</b>"}},
	{"entidad en el valor", "Hola {{n}}", map[string]interface{}{"n": "a &amp; b"}},
	{"variable dentro del valor", "Hola {{n}}", map[string]interface{}{"n": "{{w}}", "w": "no"}},
	{"valor que cierra la negrita de afuera", "**{{n}} fin", map[string]interface{}{"n": "a**"}},
	{"variable dentro de código", "`{{n}}`", map[string]interface{}{"n": "a*b*"}},
	{"variable sin definir", "Hola {{nada}}", map[string]interface{}{"n": "x"}},
	{"sin variables", "Hola **mundo**", nil},
}

// Un encabezado tiene que salir igual que un párrafo con la misma entrada y
// las mismas variables. Antes el encabezado aplicaba el Markdown inline al
// texto con los {{placeholders}} sin resolver y sustituía después, sobre el
// HTML ya emitido: el valor de una variable usada como destino entraba al
// href sin pasar por el filtro de esquemas, y el Markdown de un valor salía
// literal en el encabezado pero formateado en el párrafo. Se comprueban todos
// los caminos que producen el HTML de un encabezado: el nodo tipado
// (TextHTML y RenderElementToHTML), la forma legada (ContentHTML y
// renderTextElement) y el título del TOC.
func TestHeadingVariables_MatchParagraphText(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	for _, tc := range headingVariableCases {
		t.Run(tc.name, func(t *testing.T) {
			body := ProcessTextWithVariablesAndMarkdownSecure(tc.input, tc.vars)
			wantHeading := fmt.Sprintf(`<h2 id="h">%s</h2>`, body)

			typed := ast.NewHeadingElement(pos, 2, tc.input, "h")
			populateElementHTML(typed, tc.vars)
			if typed.TextHTML != body {
				t.Errorf("HeadingElement.TextHTML\n got %q\nwant %q", typed.TextHTML, body)
			}
			if got := RenderElementToHTML(ast.NewHeadingElement(pos, 2, tc.input, "h"), tc.vars, NewDefaultRenderContext()); got != wantHeading {
				t.Errorf("RenderElementToHTML(HeadingElement)\n got %q\nwant %q", got, wantHeading)
			}

			legacy := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, tc.input, "h"))
			if got := renderTextElement(legacy, tc.vars); got != wantHeading {
				t.Errorf("renderTextElement(legado)\n got %q\nwant %q", got, wantHeading)
			}
			populateElementHTML(legacy, tc.vars)
			if legacy.ContentHTML != wantHeading {
				t.Errorf("TextElement.ContentHTML (legado)\n got %q\nwant %q", legacy.ContentHTML, wantHeading)
			}

			block := ast.ContentBlock{Elements: []ast.Element{LegacyHeadingElement(ast.NewHeadingElement(pos, 2, tc.input, "h"))}}
			subsections := extractSubsections(block, 3, tc.vars)
			if len(subsections) != 1 {
				t.Fatalf("extractSubsections devolvió %d subsecciones, quería 1", len(subsections))
			}
			// En el índice el encabezado ya va dentro de una liga.
			if want := linkTagPattern.ReplaceAllString(body, ""); subsections[0].Title != want {
				t.Errorf("título en el TOC\n got %q\nwant %q", subsections[0].Title, want)
			}
		})
	}
}

// Los LangRuns de un encabezado se derivan del mismo HTML que se emite, así
// que también tienen que coincidir con los del párrafo equivalente.
func TestHeadingVariables_LangRunsMatchParagraphText(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	for _, tc := range headingVariableCases {
		t.Run(tc.name, func(t *testing.T) {
			paragraph := ast.NewTextElement(pos, tc.input)
			populateElementLangRuns(paragraph, tc.vars)

			typed := ast.NewHeadingElement(pos, 2, tc.input, "h")
			populateElementLangRuns(typed, tc.vars)
			if !reflect.DeepEqual(typed.LangRuns, paragraph.LangRuns) {
				t.Errorf("HeadingElement.LangRuns = %#v, el párrafo da %#v", typed.LangRuns, paragraph.LangRuns)
			}

			legacy := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, tc.input, "h"))
			populateElementLangRuns(legacy, tc.vars)
			if !reflect.DeepEqual(legacy.LangRuns, paragraph.LangRuns) {
				t.Errorf("LangRuns del legado = %#v, el párrafo da %#v", legacy.LangRuns, paragraph.LangRuns)
			}
		})
	}
}

// Con un destino que el filtro de esquemas descarta, el encabezado no puede
// llevar enlace: queda solo la etiqueta, como en el párrafo.
func TestHeadingVariables_BlockedDestinationLeavesNoLink(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	vars := map[string]interface{}{"v": "javascript:alert(1)"}
	legacy := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, "[a]({{v}})", "h"))

	if got := renderTextElement(legacy, vars); got != `<h2 id="h">a</h2>` {
		t.Errorf("renderTextElement = %q", got)
	}
	block := ast.ContentBlock{Elements: []ast.Element{legacy}}
	if subs := extractSubsections(block, 3, vars); len(subs) != 1 || subs[0].Title != "a" {
		t.Errorf("extractSubsections = %#v", subs)
	}
}

// Un TextElement crudo sin fuente autoral (llegó por un --filter externo, o
// alguien cambió su Content después de parsear) no se puede volver a armar
// desde el Markdown. Ahí la sustitución solo toca el texto entre etiquetas:
// un {{placeholder}} dentro de un atributo ya emitido se queda literal.
func TestHeadingVariables_RawHTMLWithoutSourceKeepsAttributes(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	vars := map[string]interface{}{"v": "javascript:alert(1)"}
	content := `<h2 id="h"><a href="{{v}}">a</a> {{v}}</h2>`
	want := `<h2 id="h"><a href="{{v}}">a</a> javascript:alert(1)</h2>`

	raw := ast.NewRawHTMLTextElement(pos, content)
	raw.Level = 2
	if got := renderTextElement(raw, vars); got != want {
		t.Errorf("renderTextElement sin fuente\n got %q\nwant %q", got, want)
	}

	// Content ya no es lo que el parser armó desde HeadingSource: gana
	// Content, que es lo que se habría emitido sin variables.
	edited := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, "[a]({{v}})", "h"))
	edited.Content = content
	if got := renderTextElement(edited, vars); got != want {
		t.Errorf("renderTextElement con Content editado\n got %q\nwant %q", got, want)
	}

	block := ast.ContentBlock{Elements: []ast.Element{raw}}
	subs := extractSubsections(block, 3, vars)
	if len(subs) != 1 || subs[0].Title != `a javascript:alert(1)` {
		t.Errorf("extractSubsections = %#v", subs)
	}
}

// ProcessVariablesEscapeValues recibe HTML de confianza y solo sustituye en el
// texto entre etiquetas. El fin de una etiqueta es el ">" que queda fuera de
// un valor entre comillas, así que un ">" dentro de un atributo no adelanta
// el cierre ni deja el resto del atributo expuesto a la sustitución.
func TestProcessVariablesEscapeValues_SkipsTags(t *testing.T) {
	vars := map[string]interface{}{"v": `<b>"x"</b>`}
	for _, tc := range []struct {
		name, input, want string
	}{
		{"href", `<a href="{{v}}">{{v}}</a>`, `<a href="{{v}}">&lt;b&gt;&quot;x&quot;&lt;/b&gt;</a>`},
		{"comillas dobles con >", `<img alt="x>{{v}}" src="y"> {{v}}`, `<img alt="x>{{v}}" src="y"> &lt;b&gt;&quot;x&quot;&lt;/b&gt;`},
		{"comillas simples con > y comilla doble", `<a title='">{{v}}'>t</a>`, `<a title='">{{v}}'>t</a>`},
		{"etiqueta sin cerrar", `{{v}} <a href="{{v}}`, `&lt;b&gt;&quot;x&quot;&lt;/b&gt; <a href="{{v}}`},
		// Una comilla solo abre un valor justo después del "=": en x' es parte
		// del nombre, así que '>' es el valor y el ">" que cierra la etiqueta
		// es el que sigue a href={{v}}.
		{"comilla en el nombre de un atributo", `<a x'='>' href={{v}}>a</a>`, `<a x'='>' href={{v}}>a</a>`},
		{"espacios alrededor del igual", `<a href = "x>{{v}}">{{v}}</a>`, `<a href = "x>{{v}}">&lt;b&gt;&quot;x&quot;&lt;/b&gt;</a>`},
		{"comilla dentro de un valor sin comillas", `<a href=x'y>{{v}}</a>`, `<a href=x'y>&lt;b&gt;&quot;x&quot;&lt;/b&gt;</a>`},
		{"igual dentro de un valor sin comillas", `<a href=a="b>{{v}}</a>`, `<a href=a="b>&lt;b&gt;&quot;x&quot;&lt;/b&gt;</a>`},
		{"sin etiquetas", `a {{v}} b`, `a &lt;b&gt;&quot;x&quot;&lt;/b&gt; b`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProcessVariablesEscapeValues(tc.input, vars); got != tc.want {
				t.Errorf("ProcessVariablesEscapeValues(%q)\n got %q\nwant %q", tc.input, got, tc.want)
			}
		})
	}
	if got := ProcessVariablesEscapeValues(`<a href="{{v}}">{{v}}</a>`, nil); got != `<a href="{{v}}">{{v}}</a>` {
		t.Errorf("con variables nil = %q", got)
	}
	if strings.Contains(ProcessVariablesEscapeValues(`{{v}}`, vars), "<b>") {
		t.Error("el valor sustituido no se escapó")
	}
}

// Un valor con saltos de línea (un bloque `|` de YAML) en un encabezado se
// escribía de tres formas: un `##` con <br> en el HTML y su TOC, el mismo
// `##` con el salto crudo cuando llegaba sin su fuente (--filter), y un
// título de sección con el salto crudo. Ahora cada salto es un espacio en
// todos los caminos, con y sin la opción de código literal, y los ids no
// cambian.
func TestHeadingVariables_LineBreaksInAValueAreSpaces(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	for _, value := range []string{"uno\ndos\n", "uno\r\ndos\r\n", "uno\rdos\r", "uno\n\ndos\n\n", "\nuno \n  \n dos"} {
		for _, literal := range []bool{false, true} {
			vars := map[string]interface{}{"v": value}
			if literal {
				vars = withLiteralCode(vars)
			}
			const want = `<h2 id="h-v">H uno dos más</h2>`

			legacy := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, "H {{v}} más", "h-v"))
			if got := HeadingContentHTML(legacy, vars); got != want {
				t.Errorf("%q literal=%v: con fuente\n got %q\nwant %q", value, literal, got, want)
			}
			filtered := ast.NewRawHTMLTextElement(pos, `<h2 id="h-v">H {{v}} más</h2>`)
			filtered.Level = 2
			if got := HeadingContentHTML(filtered, vars); got != want {
				t.Errorf("%q literal=%v: sin fuente (--filter)\n got %q\nwant %q", value, literal, got, want)
			}
			typed := ast.NewHeadingElement(pos, 2, "[H {{v}}]{lang=fr}", "h-v")
			populateElementHTML(typed, vars)
			populateElementLangRuns(typed, vars)
			if !strings.Contains(typed.TextHTML, "H uno dos<") || strings.Contains(typed.TextHTML, "<br>") {
				t.Errorf("%q literal=%v: TextHTML %q", value, literal, typed.TextHTML)
			}
			if len(typed.LangRuns) != 1 || typed.LangRuns[0].Text != "H uno dos" {
				t.Errorf("%q literal=%v: LangRuns %#v", value, literal, typed.LangRuns)
			}

			block := ast.ContentBlock{Elements: []ast.Element{filtered}}
			if subs := extractSubsections(block, 3, vars); len(subs) != 1 || subs[0].Title != "H uno dos más" {
				t.Errorf("%q literal=%v: TOC %#v", value, literal, subs)
			}
		}
	}

	// Un título de sección, en el cuerpo y en el TOC, con el id de siempre.
	doc := &ast.AST{
		FrontMatter: &ast.FrontMatterNode{Variables: map[string]interface{}{"v": "uno\ndos\n"}},
		ContentBlocks: []ast.ContentBlock{{
			BlockType: "section",
			Title:     "Cap {{v}}",
			Elements:  []ast.Element{ast.NewTextElement(pos, "texto")},
		}},
	}
	html := GenerateDocumentHTML(doc, DocumentHTMLOptions{TOC: true}, nil)
	if !strings.Contains(html, `<h1 id="cap-unodos">Cap uno dos</h1>`) {
		t.Errorf("section title: %s", heading1(html))
	}
	if strings.Contains(html, "Cap uno\ndos") || strings.Contains(html, "uno<br>dos") {
		t.Errorf("a line break of the value is left in the HTML")
	}
}

func heading1(html string) string {
	if i := strings.Index(html, "<h1 "); i >= 0 {
		return html[i:min(len(html), i+80)]
	}
	return "(no <h1>)"
}

// Un valor que no es texto (una lista o un mapa) se escribe como "%v"; si ese
// texto tiene saltos de línea, en un encabezado también sale en una línea:
// antes `## H {{l}}` con l: ["uno\ndos"] salía "H [uno<br>dos]".
func TestHeadingVariables_ListAndMapValuesAreOneLine(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	for name, tc := range map[string]struct {
		value interface{}
		want  string
	}{
		"lista": {[]interface{}{"uno\ndos\n"}, `<h2 id="h-l">H [uno dos] fin</h2>`},
		"mapa":  {map[string]interface{}{"k": "uno\n\ndos"}, `<h2 id="h-l">H map[k:uno dos] fin</h2>`},
		"clave": {map[string]interface{}{"a\nb": "x"}, `<h2 id="h-l">H map[a b:x] fin</h2>`},
	} {
		for _, literal := range []bool{false, true} {
			vars := map[string]interface{}{"l": tc.value}
			if literal {
				vars = withLiteralCode(vars)
			}
			legacy := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, "H {{l}} fin", "h-l"))
			if got := HeadingContentHTML(legacy, vars); got != tc.want {
				t.Errorf("%s literal=%v:\n got %q\nwant %q", name, literal, got, tc.want)
			}
		}
	}
}

func TestOneLineValue(t *testing.T) {
	for in, want := range map[string]string{
		"uno":                "uno",
		"uno\ndos\n":         "uno dos",
		"uno\n\n\ndos":       "uno dos",
		"uno \n \t\n  dos  ": "uno dos",
		"uno  \ndos ":        "uno dos",
		"\r\nuno\r\ndos\r":   "uno dos",
		"\n\n":               "",
		"  a\nb":             "a b",
		"sin saltos  ":       "sin saltos  ",
	} {
		if got := oneLineValue(in); got != want {
			t.Errorf("oneLineValue(%q) = %q, want %q", in, got, want)
		}
	}
}

// Con espacios al final de la última línea (o al principio de la primera), un
// encabezado salía con un espacio final o con uno doble: con t: | de líneas
// "uno  " y "dos ", "## H {{t}} más" era "H uno dos  más".
func TestHeadingVariables_SpacesAroundTheValueLinesGo(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	vars := map[string]interface{}{"t": "uno  \ndos \n"}
	for src, want := range map[string]string{
		"H {{t}}":     `<h2 id="h-t">H uno dos</h2>`,
		"H {{t}} más": `<h2 id="h-t">H uno dos más</h2>`,
	} {
		legacy := LegacyHeadingElement(ast.NewHeadingElement(pos, 2, src, "h-t"))
		if got := HeadingContentHTML(legacy, vars); got != want {
			t.Errorf("%q: got %q, want %q", src, got, want)
		}
	}
}

// Dos claves de un mapa que quedan iguales en una línea ("a\n" y "a") dan
// siempre la misma: la última en el orden de las claves originales. Antes
// ganaba la que tocara según el orden del mapa, distinto en cada corrida.
func TestOneLineAny_CollidingKeysAreDeterministic(t *testing.T) {
	v := map[string]interface{}{"a\n": "uno", "a": "dos", "\na": "tres"}
	for i := 0; i < 50; i++ {
		got := fmt.Sprintf("%v", oneLineAny(v))
		if got != "map[a:uno]" {
			t.Fatalf("got %q, want map[a:uno] (the last of \"\\na\", \"a\", \"a\\n\")", got)
		}
	}
}

// El titleHTML de una lámina (y su heading, subtítulo y kicker) va en una
// línea, como el PPTX: un mapa con una clave "a\n" daba "map[a :x]".
func TestPopulateInlineHTML_BlockTitleIsOneLine(t *testing.T) {
	doc := &ast.AST{ContentBlocks: []ast.ContentBlock{{Title: "M {{m}}", Subtitle: "S {{v}} fin"}}}
	vars := map[string]interface{}{"m": map[string]interface{}{"a\n": "x"}, "v": "uno\ndos\n"}
	for _, opts := range []InlineHTMLOptions{{}, {LiteralCode: true}, {PlainBlockTitles: true}} {
		d := *doc
		d.ContentBlocks = []ast.ContentBlock{doc.ContentBlocks[0]}
		PopulateInlineHTMLWithOptions(&d, vars, opts)
		if b := d.ContentBlocks[0]; b.TitleHTML != "M map[a:x]" || b.SubtitleHTML != "S uno dos fin" {
			t.Errorf("%+v: titleHTML %q, subtitleHTML %q", opts, b.TitleHTML, b.SubtitleHTML)
		}
	}
}

// Una clave NaN (".nan" en YAML) no es igual a sí misma: su valor se
// conserva al aplanar el mapa (revisión de #598).
func TestOneLineAny_NaNKeyKeepsItsValue(t *testing.T) {
	got := fmt.Sprintf("%v", oneLineAny(map[interface{}]interface{}{math.NaN(): "uno\ndos", "a": "x"}))
	if got != "map[a:x NaN:uno dos]" {
		t.Errorf("got %q, want map[a:x NaN:uno dos]", got)
	}
}
