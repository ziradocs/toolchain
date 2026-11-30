//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Issue #578: el PPTX escribía `{{variable}}` literal en el texto de la
// lámina. El oráculo es el mismo deck con los valores escritos a mano: el
// PPTX tiene que ser idéntico, byte por byte.

const pptxVarsFrontFlex = `---
title: "Informe <Q4> & 'cierre'"
author: "Ana López"
date: "29 de noviembre"
theme: corporate
mode: flex
variables:
  n: 42
  f: 2.5
  ok: true
  s: "texto <a> & \"comillas\" 'simples'"
  m: "*cursiva* y **negrita**"
---
`

const pptxVarsBodyFlex = `
# {{title}}

Por {{author}}, {{date}}

## Lámina {{n}}

Valor {{n}}, ` + "`{{n}}`" + ` y {{s}}. Tema {{theme}}, {{f}}, {{ok}}. {{m}}

### Sección {{m}} y {{s}}

- item {{s}}
  - sub ` + "`{{n}}`" + `
- otro **{{n}}**

- [x] tarea {{m}}
- [ ] pendiente {{n}}

| A {{n}} | B {{s}} |
|---|---|
| {{m}} | ` + "`{{n}}`" + ` |

> cita {{m}} y {{s}}
> -- {{author}}

` + "```go\nx := \"{{n}}\" // {{s}}\n```" + `

## Interactivos {{n}}

<<quiz>>
question: "¿Cuánto es {{n}}?"
options: ["{{n}}", "otro {{m}}"]
answer: 0
explanation: "Es {{n}}."
<<end>>

<<poll>>
question: "Elige {{n}}"
options: ["A {{n}}", "B"]
<<end>>

<<metric>>
label: "Ventas {{n}}"
value: "{{n}} mil"
delta: "+{{f}}%"
caption: "al {{date}}"
<<end>>
`

const pptxVarsFrontStrict = `---
title: "Informe <Q4> & 'cierre'"
author: "Ana López"
mode: strict
variables:
  n: 42
  s: "texto <a> & 'simples'"
  m: "*cursiva* y **negrita**"
---
`

const pptxVarsBodyStrict = `
SLIDE title
  heading: "{{title}}"
  subtitle: "Por {{author}} {{m}}"

SLIDE content
  title: "Lámina {{n}} {{m}}"
  TEXT
    Valor {{n}}, ` + "`{{n}}`" + ` y {{s}}.
  POINTS
    - item {{s}}
    - otro {{m}}
`

// pptxBuildParts genera el PPTX de src y devuelve cada parte del paquete.
func pptxBuildParts(t *testing.T, src string, assets map[string][]byte) map[string][]byte {
	t.Helper()
	doc := parseSlideLang(t, src)
	dir := t.TempDir()
	for name, data := range assets {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	opts := GeneratorOptions{AssetRoot: dir}
	if err := New(util.NewNoop()).GenerateWithOptions(doc, "pptx", dir, opts, renderer.NewDefaultRenderContext()); err != nil {
		t.Fatalf("pptx: %v", err)
	}
	return pptxZipParts(t, filepath.Join(dir, "deck.pptx"))
}

func pptxZipParts(t *testing.T, path string) map[string][]byte {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	parts := map[string][]byte{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		parts[f.Name] = data
	}
	return parts
}

// pptxHandWritten es body con cada `{{nombre}}` de una variable de front
// cambiado por su valor, como lo escribiría el autor a mano.
func pptxHandWritten(t *testing.T, front, body string) string {
	t.Helper()
	doc := parseSlideLang(t, front+body)
	return renderer.ProcessVariables(body, doc.FrontMatter.BuildVariables())
}

func pptxAssertSameParts(t *testing.T, got, want map[string][]byte) {
	t.Helper()
	var names []string
	for n := range want {
		names = append(names, n)
	}
	sort.Strings(names)
	for n := range got {
		if _, ok := want[n]; !ok {
			t.Errorf("part %s only in the deck with variables", n)
		}
	}
	for _, n := range names {
		g, ok := got[n]
		if !ok {
			t.Errorf("part %s missing from the deck with variables", n)
			continue
		}
		if !bytes.Equal(g, want[n]) {
			i := 0
			for i < len(g) && i < len(want[n]) && g[i] == want[n][i] {
				i++
			}
			lo := max(0, i-120)
			t.Errorf("%s differs at byte %d\n  variables: %q\nhand-written: %q", n, i, g[lo:min(i+120, len(g))], want[n][lo:min(i+120, len(want[n]))])
		}
	}
}

func TestPPTXVariables_SameAsHandWritten(t *testing.T) {
	for _, tc := range []struct{ name, front, body string }{
		{"flex", pptxVarsFrontFlex, pptxVarsBodyFlex},
		{"strict", pptxVarsFrontStrict, pptxVarsBodyStrict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hand := pptxHandWritten(t, tc.front, tc.body)
			if strings.Contains(hand, "{{") {
				t.Fatalf("the hand-written twin still has a placeholder:\n%s", hand)
			}
			got := pptxBuildParts(t, tc.front+tc.body, nil)
			want := pptxBuildParts(t, tc.front+hand, nil)
			pptxAssertSameParts(t, got, want)
			for n, data := range got {
				if strings.HasPrefix(n, "ppt/slides/slide") && bytes.Contains(data, []byte("{{")) {
					t.Errorf("%s still writes a placeholder", n)
				}
			}
		})
	}
}

// Los campos que el parser no escribe desde una línea de prosa (el pie de
// una imagen, el título y las series de una gráfica, la fuente de una
// cita, las celdas con combinaciones) se arman a mano: con las variables y
// con los valores escritos tienen que dar el mismo paquete, también la
// imagen de la gráfica.
func TestPPTXVariables_ElementFieldsSameAsHandWritten(t *testing.T) {
	build := func(v func(string) string) map[string][]byte {
		dir := t.TempDir()
		var buf bytes.Buffer
		img := image.NewRGBA(image.Rect(0, 0, 4, 2))
		img.Set(0, 0, color.RGBA{R: 255, A: 255})
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "img-42.png"), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}

		doc := ast.NewAST(pos())
		doc.FrontMatter = ast.NewFrontMatterNode(pos())
		doc.FrontMatter.Variables = map[string]interface{}{"n": 42, "s": "a <b> & \"c\""}
		doc.FilePath = "fields.slidelang"

		block := ast.NewContentBlock(pos(), "content")
		block.Title = v("Campos {{n}}")
		block.Subtitle = v("Sub {{s}}")
		block.Kicker = v("K {{n}}")

		image := ast.NewImageElement(pos(), v("img-{{n}}.png"), v("alt {{n}}"))
		image.Caption = v("Pie {{n}} {{s}}")

		chart := ast.NewChartElement(pos(), "bar")
		chart.Title = v("Gráfica {{n}}")
		// labels: no se prueba: el PNG nativo toma las categorías de la
		// primera columna de data, no de Labels. El título y las series sí
		// llegan al PNG.
		chart.Series = []string{v("Serie {{s}}")}
		chart.Data = [][]interface{}{{"A", 10.0}, {"B", 20.0}}

		quote := ast.NewQuoteElement(pos(), v("cita {{n}}"))
		quote.Author = v("Autora {{s}}")
		quote.Source = v("Fuente {{n}}")

		table := ast.NewTableElement(pos())
		table.Cells = [][]ast.TableCell{
			{{Content: v("Grupo {{n}}"), IsHeader: true, Scope: "col", ColSpan: 2}},
			{{Content: v("{{s}}")}, {Content: v("`{{n}}`")}},
		}

		// El nombre de archivo de un bloque de código no se sustituye, ni
		// en el HTML (CodeFilename) ni acá: queda igual en los dos decks.
		code := ast.NewCodeElement(pos(), "go", v("n := {{n}}"))
		code.Filename = "{{n}}.go"

		block.Elements = append(block.Elements, image, chart, quote, table, code)
		doc.ContentBlocks = append(doc.ContentBlocks, *block)

		if err := New(util.NewNoop()).generatePPTX(doc, dir, GeneratorOptions{AssetRoot: dir}); err != nil {
			t.Fatalf("generatePPTX: %v", err)
		}
		return pptxZipParts(t, filepath.Join(dir, "fields.pptx"))
	}
	vars := map[string]interface{}{"n": 42, "s": "a <b> & \"c\""}
	got := build(func(s string) string { return s })
	want := build(func(s string) string { return renderer.ProcessVariables(s, vars) })
	pptxAssertSameParts(t, got, want)
	if !bytes.Contains(got["ppt/slides/slide1.xml"], []byte("{{n}}.go")) {
		t.Error("the code filename was substituted; the HTML writes it as authored")
	}
}

// pptxSlideTexts son los textos de los párrafos de cada shape de la lámina,
// con un <a:br/> como "\n". También comprueba que el XML esté bien formado.
func pptxSlideTexts(t *testing.T, data []byte) [][]string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	var shapes [][]string
	var para *strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("slide XML is not well formed: %v", err)
		}
		switch tk := tok.(type) {
		case xml.StartElement:
			switch tk.Name.Local {
			case "txBody":
				shapes = append(shapes, nil)
			case "p":
				if tk.Name.Space == "http://schemas.openxmlformats.org/drawingml/2006/main" {
					para = &strings.Builder{}
				}
			case "br":
				if para != nil {
					para.WriteString("\n")
				}
			case "t":
				inText = true
			}
		case xml.EndElement:
			switch tk.Name.Local {
			case "p":
				if para != nil && tk.Name.Space == "http://schemas.openxmlformats.org/drawingml/2006/main" {
					if len(shapes) == 0 {
						shapes = append(shapes, nil)
					}
					shapes[len(shapes)-1] = append(shapes[len(shapes)-1], para.String())
					para = nil
				}
			case "t":
				inText = false
			}
		case xml.CharData:
			if inText && para != nil {
				para.Write(tk)
			}
		}
	}
	return shapes
}

// Un valor no mete estructura: un salto de línea queda dentro de su párrafo,
// su item o su celda (un <a:br/>, el <br> del HTML), y en el título y en un
// encabezado, que el HTML escribe en una línea, es un espacio. Un "- " o un
// "## " del valor es texto. Los caracteres de XML y uno de control no rompen
// la lámina.
func TestPPTXVariables_ValuesDoNotAddStructure(t *testing.T) {
	const body = `
## Lámina {{v}}

### Sub {{v}}

Texto {{v}} fin {{esc}} {{ctl}}

- item {{v}}
- dos

| a {{v}} | b |
|---|---|
| c | d |
`
	front := func(v string) string {
		return "---\ntitle: \"T\"\nmode: flex\nvariables:\n  v: \"" + v + "\"\n  esc: \"<b>&\\\"'</b> &amp;\"\n  ctl: \"a\\vb\\x01c\"\n---\n"
	}
	multi := pptxSlideTexts(t, pptxBuildParts(t, front(`uno\n- dos\n## tres`)+body, nil)["ppt/slides/slide1.xml"])
	flat := pptxSlideTexts(t, pptxBuildParts(t, front("uno - dos ## tres")+body, nil)["ppt/slides/slide1.xml"])

	if len(multi) != len(flat) {
		t.Fatalf("a value with line breaks changed the number of shapes: %d, without breaks %d\n%q\n%q", len(multi), len(flat), multi, flat)
	}
	for i := range multi {
		if len(multi[i]) != len(flat[i]) {
			t.Errorf("shape %d: a value with line breaks changed the number of paragraphs: %q, without breaks %q", i, multi[i], flat[i])
		}
	}
	joined := func(shapes [][]string) string {
		var all []string
		for _, s := range shapes {
			all = append(all, s...)
		}
		return strings.Join(all, "\n|")
	}
	got := joined(multi)
	for _, want := range []string{
		"Lámina uno - dos ## tres",
		"Sub uno - dos ## tres",
		"Texto uno\n- dos\n## tres fin <b>&\"'</b> &amp; a",
		"item uno\n- dos\n## tres",
		"a uno\n- dos\n## tres",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("slide text is missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "{{") {
		t.Errorf("slide still has a placeholder:\n%s", got)
	}
}

// Una sola pasada, como el HTML: un valor que trae `{{otra}}` queda literal y
// una variable que no existe también.
func TestPPTXVariables_SinglePassLikeHTML(t *testing.T) {
	src := "---\ntitle: \"T\"\nmode: flex\nvariables:\n  n: 42\n  loop: \"{{n}}\"\n---\n\n## Lámina {{loop}}\n\nValor {{loop}} y {{nope}}.\n"
	doc := parseSlideLang(t, src)
	dir := t.TempDir()
	for _, format := range []string{"html", "pptx"} {
		if err := New(util.NewNoop()).GenerateWithOptions(doc, format, dir, GeneratorOptions{AssetRoot: dir, EmbedAssets: true}, renderer.NewDefaultRenderContext()); err != nil {
			t.Fatalf("%s: %v", format, err)
		}
	}
	html, err := os.ReadFile(filepath.Join(dir, "deck.html"))
	if err != nil {
		t.Fatal(err)
	}
	slide := pptxZipParts(t, filepath.Join(dir, "deck.pptx"))["ppt/slides/slide1.xml"]
	got := strings.Join(pptxSlideTexts(t, slide)[1], "|")
	if got != "Valor {{n}} y {{nope}}." {
		t.Errorf("PPTX body = %q, want %q", got, "Valor {{n}} y {{nope}}.")
	}
	if !strings.Contains(string(html), "Valor {{n}} y {{nope}}.") {
		t.Error("the HTML no longer writes the same text; the oracle moved")
	}
	if title := strings.Join(pptxSlideTexts(t, slide)[0], "|"); title != "Lámina {{n}}" {
		t.Errorf("PPTX title = %q, want %q", title, "Lámina {{n}}")
	}
	// El AST del caller no cambia: otro formato del mismo build lo lee.
	if doc.ContentBlocks[0].Title != "Lámina {{loop}}" {
		t.Errorf("generatePPTX changed the caller's AST: title %q", doc.ContentBlocks[0].Title)
	}
	if text, ok := doc.ContentBlocks[0].Elements[0].(*ast.TextElement); !ok || text.Content != "Valor {{loop}} y {{nope}}." {
		t.Errorf("generatePPTX changed the caller's AST: %#v", doc.ContentBlocks[0].Elements[0])
	}
}

// En slidelang el HTML no usa el código literal de doclang: sustituye dentro
// de un code span y de un bloque de código. El PPTX dice lo mismo.
func TestPPTXVariables_CodeLikeHTML(t *testing.T) {
	src := "---\ntitle: \"T\"\nmode: flex\nvariables:\n  n: 42\n---\n\n## Lámina\n\nUn `{{n}}` en línea.\n\n```text\nn = {{n}}\n```\n"
	doc := parseSlideLang(t, src)
	dir := t.TempDir()
	for _, format := range []string{"html", "pptx"} {
		if err := New(util.NewNoop()).GenerateWithOptions(doc, format, dir, GeneratorOptions{AssetRoot: dir, EmbedAssets: true}, renderer.NewDefaultRenderContext()); err != nil {
			t.Fatalf("%s: %v", format, err)
		}
	}
	html, err := os.ReadFile(filepath.Join(dir, "deck.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<code>42</code>", "n = 42"} {
		if !strings.Contains(string(html), want) {
			t.Errorf("the HTML no longer writes %q; the oracle moved", want)
		}
	}
	slide := string(pptxZipParts(t, filepath.Join(dir, "deck.pptx"))["ppt/slides/slide1.xml"])
	if !regexp.MustCompile(`<a:latin typeface="Courier New">\s*</a:latin>\s*</a:rPr>\s*<a:t xml:space="preserve">42</a:t>`).MatchString(slide) {
		t.Errorf("the code span does not carry the value:\n%s", slide)
	}
	if !strings.Contains(slide, ">n = 42<") {
		t.Errorf("the code block does not carry the value:\n%s", slide)
	}
}

// El diagrama que va a Kroki lleva el valor, como el que dibuja el HTML
// (PrepareMermaidContent sobre ProcessVariables), y su título también.
func TestPPTXVariables_DiagramSourceAndTitle(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.URL.Path+" "+string(data))
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(validPNGBytes(t, color.RGBA{0, 255, 0, 255}))
	}))
	defer server.Close()

	dir := t.TempDir()
	doc := ast.NewAST(pos())
	doc.FrontMatter = ast.NewFrontMatterNode(pos())
	doc.FrontMatter.Variables = map[string]interface{}{"n": 42}
	doc.FilePath = "diagram.slidelang"
	block := ast.NewContentBlock(pos(), "content")
	block.Title = "Diagramas"
	mermaid := ast.NewMermaidElement(pos(), "flowchart", "graph TD; A[Paso {{n}}]-->B")
	mermaid.Title = "Flujo {{n}}"
	plantuml := ast.NewPlantUMLElement(pos(), "sequence", "A->B: hola {{n}}")
	block.Elements = append(block.Elements, mermaid, plantuml)
	doc.ContentBlocks = append(doc.ContentBlocks, *block)

	opts := GeneratorOptions{AssetRoot: dir, DiagramBackend: "kroki", KrokiServer: server.URL}
	if err := New(util.NewNoop()).generatePPTX(doc, dir, opts); err != nil {
		t.Fatalf("generatePPTX: %v", err)
	}
	if len(bodies) != 2 {
		t.Fatalf("want 2 kroki requests, got %d: %q", len(bodies), bodies)
	}
	for _, b := range bodies {
		if strings.Contains(b, "{{n}}") || !strings.Contains(b, "42") {
			t.Errorf("kroki got the source without the value: %q", b)
		}
	}
	slide := zipEntryContent(t, filepath.Join(dir, "diagram.pptx"), "ppt/slides/slide1.xml")
	if !strings.Contains(slide, ">Flujo 42<") {
		t.Errorf("the diagram title does not carry the value:\n%s", slide)
	}
}

// Un valor de varias líneas en un campo de una línea del PPTX (un encabezado)
// va con la regla de los encabezados de core: sin los saltos del principio y
// del final, cada salto o secuencia de saltos de adentro como un espacio, y
// los textos de una lista o un mapa igual. Antes un `|` dejaba un espacio al
// final y una línea vacía dos espacios.
func TestPPTXFlatVariables_OneLineValues(t *testing.T) {
	flat := pptxFlatVariables(map[string]interface{}{
		"v": "uno\ndos\n",
		"e": "uno\n\ndos",
		"l": []interface{}{"uno\ndos\n"},
		"m": map[string]interface{}{"k": "a\r\n\r\nb"},
		"s": "sin saltos",
		"c": map[string]interface{}{"a\nb": map[string]interface{}{"c\n": "x"}},
	})
	for k, want := range map[string]string{"v": "uno dos", "e": "uno dos", "l": "[uno dos]", "m": "map[k:a b]", "s": "sin saltos", "c": "map[a b:map[c:x]]"} {
		if got := fmt.Sprintf("%v", flat[k]); got != want {
			t.Errorf("%s: got %q, want %q", k, got, want)
		}
	}
}
