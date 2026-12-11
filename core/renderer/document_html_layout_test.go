// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

const layoutSource = `---
title: "Informe"
author: "Ana"
---

# Informe

Texto.

## Detalle

### Nota

Más.

# Cierre

## Pendientes

Fin.
`

func parseLayout(t *testing.T, src string) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "doc.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse: %v", d)
		}
	}
	return doc
}

func layoutHTML(t *testing.T, doc *ast.AST, opts renderer.DocumentHTMLOptions) string {
	t.Helper()
	if opts.Title == "" {
		opts.Title = "Informe"
	}
	return renderer.GenerateDocumentHTML(doc, opts, renderer.NewDefaultRenderContext())
}

// bodyOf es la página a partir de <body: lo que no es CSS.
func bodyOf(page string) string {
	return page[strings.Index(page, "<body"):]
}

// El índice estático anida cada sublista dentro del <li> de su sección: una
// <ul> hija directa de otra <ul> no es HTML válido.
func TestDocumentTOC_NestedListsInsideItems(t *testing.T) {
	page := layoutHTML(t, parseLayout(t, layoutSource), renderer.DocumentHTMLOptions{TOC: true, TOCDepth: 3})
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var lists, nested int
	var walk func(n *html.Node, inTOC bool)
	walk = func(n *html.Node, inTOC bool) {
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "class" && strings.Contains(" "+a.Val+" ", " toc ") {
					inTOC = true
				}
			}
			if inTOC && n.Data == "ul" {
				lists++
				if n.Parent != nil && n.Parent.Data == "ul" {
					t.Errorf("<ul> hija directa de <ul> en el índice")
				}
				if n.Parent != nil && n.Parent.Data == "li" {
					nested++
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					if c.Type == html.ElementNode && c.Data != "li" {
						t.Errorf("<%s> hijo directo de <ul> en el índice", c.Data)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inTOC)
		}
	}
	walk(root, false)
	if lists < 3 || nested < 2 {
		t.Errorf("índice con %d listas, %d anidadas: want la de secciones y dos niveles anidados", lists, nested)
	}
	// Los estilos del índice anidado siguen al marcado: ya no hay
	// selectores `ul ul` en el índice.
	if strings.Contains(page, ".toc ul ul") {
		t.Error("quedó un selector .toc ul ul, que ya no corresponde al marcado")
	}
}

// Sin TitleBlock no hay bloque de título, y el cuerpo no cambia respecto a
// pedirlo vacío: la opción es aditiva.
func TestDocumentTitleBlock_NilIsAbsent(t *testing.T) {
	doc := parseLayout(t, layoutSource)
	page := layoutHTML(t, doc, renderer.DocumentHTMLOptions{TOC: true})
	if strings.Contains(page, `class="doc-title-block"`) {
		t.Error("sin TitleBlock salió el bloque de título")
	}
	if !strings.Contains(bodyOf(page), `<h1 id="informe">Informe</h1>`) {
		t.Error("sin TitleBlock el primer encabezado debe quedar en el cuerpo")
	}
}

// Título y datos: el título admite Markdown en línea y {{variables}}; los
// datos se escapan y los vacíos se omiten.
func TestDocumentTitleBlock_TitleAndMeta(t *testing.T) {
	doc := parseLayout(t, layoutSource)
	page := layoutHTML(t, doc, renderer.DocumentHTMLOptions{TitleBlock: &renderer.DocumentTitleBlock{
		Title: "Informe **{{author}}** <script>x</script>",
		Meta:  []string{"Ana & <b>Bea</b>", "  ", "2026-12-10"},
	}})
	body := bodyOf(page)
	start := strings.Index(body, `<header class="doc-title-block">`)
	if start != 0+strings.Index(body, `<header`) || start < 0 {
		t.Fatalf("el bloque no va al inicio del cuerpo:\n%s", body[:300])
	}
	block := body[start : start+strings.Index(body[start:], "</header>")]
	if !strings.Contains(block, `<p class="doc-title">Informe <strong>Ana</strong>`) {
		t.Errorf("título sin Markdown o sin variable:\n%s", block)
	}
	if strings.Contains(block, "<script>") || strings.Contains(block, "<b>Bea</b>") {
		t.Errorf("HTML sin escapar en el bloque:\n%s", block)
	}
	if !strings.Contains(block, `<p class="doc-meta">Ana &amp; &lt;b&gt;Bea&lt;/b&gt; <span aria-hidden="true">·</span> 2026-12-10</p>`) {
		t.Errorf("datos:\n%s", block)
	}
	// El encabezado de la primera sección sigue en el cuerpo.
	if !strings.Contains(body, `<h1 id="informe">Informe</h1>`) {
		t.Error("sin HoistFirstSection el encabezado se queda en el cuerpo")
	}
}

// HoistFirstSection: el primer encabezado sale una vez, en el bloque, con su
// ancla y su número; el resto conserva su numeración. En vista de página
// también.
func TestDocumentTitleBlock_HoistFirstSection(t *testing.T) {
	doc := parseLayout(t, "---\ntitle: Informe\n---\n\nIntro sin título no hay.\n\n# Uno\n\nA.\n\n# Dos\n\nB.\n")
	// El parser deja el párrafo inicial como su propio bloque sin título: el
	// primer bloque con título es "Uno".
	for _, pageView := range []bool{false, true} {
		opts := renderer.DocumentHTMLOptions{Numbering: true, ShowHeaders: pageView, ShowFooters: pageView}
		plain := bodyOf(layoutHTML(t, doc, opts))
		opts.TitleBlock = &renderer.DocumentTitleBlock{Title: "ignorado", HoistFirstSection: true}
		hoisted := bodyOf(layoutHTML(t, doc, opts))
		h := regexp.MustCompile(`<h1 id="([^"]+)">([^<]+)</h1>`).FindStringSubmatch(plain)
		if h == nil {
			t.Fatalf("pageView=%v: sin encabezados en el cuerpo", pageView)
		}
		want := `<h1 id="` + h[1] + `" class="doc-title">` + h[2] + `</h1>`
		if !strings.Contains(hoisted, want) {
			t.Errorf("pageView=%v: el bloque no lleva %q", pageView, want)
		}
		if strings.Count(hoisted, ">"+h[2]+"</h1>") != 1 {
			t.Errorf("pageView=%v: el encabezado elevado sale más de una vez", pageView)
		}
		if strings.Contains(hoisted, "ignorado") {
			t.Errorf("pageView=%v: con HoistFirstSection el Title no se pinta", pageView)
		}
		if strings.Index(hoisted, want) > strings.Index(hoisted, "A.</p>") {
			t.Errorf("pageView=%v: el encabezado elevado quedó después de su contenido", pageView)
		}
		for _, m := range regexp.MustCompile(`<h1 id="[^"]+">([^<]+)</h1>`).FindAllStringSubmatch(plain, -1)[1:] {
			if !strings.Contains(hoisted, ">"+m[1]+"</h1>") {
				t.Errorf("pageView=%v: %q cambió de número", pageView, m[1])
			}
		}
	}
}

// El CSS común: los márgenes de página van por PDFOptions (no hay `@page
// { margin }`, que con preferCSSPageSize pisaría page.margins); el
// encabezado repetido de una tabla partida lleva su regla; las marcas de los
// avisos se dibujan en CSS y el emoji del AST no se pinta; hay reglas para
// pantallas angostas.
func TestDocumentStyles_LayoutRules(t *testing.T) {
	page := layoutHTML(t, parseLayout(t, layoutSource), renderer.DocumentHTMLOptions{})
	head := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(page[:strings.Index(page, "<body")], "")
	css := strings.Join(strings.Fields(head), " ")
	if m := regexp.MustCompile(`@page\s*\{[^}]*[{;\s]margin(-[a-z]+)?\s*:`).FindString(css); m != "" {
		t.Errorf("el CSS trae un @page con margin: %q", m)
	}
	for _, want := range []string{
		"thead th { vertical-align: bottom; box-shadow: inset 0 -1.5px 0 var(--doclang-table-header-rule, var(--doclang-table-border, #e2e8f0)); }",
		"thead { display: table-header-group; }",
		"@media screen and (max-width: 768px)",
		"padding: var(--doclang-toc-padding, 0 0 1.2em 0);",
		"break-after: var(--doclang-toc-break-after, auto);",
		"text-align: var(--doclang-text-align, left);",
		"@media screen { body.page-view-mode .doc-title-block { max-width: var(--doclang-page-max-width, 210mm);",
		// Saltos de hoja: solo un renglón de lista sin sublista y un aviso
		// no se parten; una cita se parte como un párrafo; las reglas de
		// primer y último renglón solo en listas de cuatro o más.
		"p, blockquote { orphans: 3; widows: 3; }",
		"li:not(:has(> ul, > ol)), .alert { break-inside: avoid; }",
		"li:first-child:nth-last-child(n+4) { break-after: avoid; }",
		"li:last-child:nth-child(n+4) { break-before: avoid; }",
		// Un px menos que el área de impresión: el borde derecho a todo lo
		// ancho no cae fuera del recorte de la hoja.
		"max-width: calc(100% - 1px); margin-left: 0;",
		"border-bottom: 1px solid var(--doclang-toc-rule, var(--doclang-toc-border, var(--doclang-table-border, #e2e8f0)));",
		"color: var(--doclang-title-meta-color, var(--doclang-text-light, #718096));",
		"@media print { .alert-icon { visibility: hidden; } }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("el CSS no tiene %q", want)
		}
	}
	if regexp.MustCompile(`blockquote[^{}]*\{\s*break-inside: avoid`).MatchString(css) {
		t.Error("una cita no debe evitar partirse: deja la hoja anterior casi vacía")
	}
	// En pantalla el emoji queda fuera de su caja pero en el árbol de
	// accesibilidad (visibility: hidden lo sacaría); al imprimir, oculto.
	icon := css[strings.Index(css, ".alert-icon {"):]
	icon = icon[:strings.Index(icon, "}")]
	for _, want := range []string{"overflow: hidden", "text-indent: 2em", "white-space: nowrap"} {
		if !strings.Contains(icon, want) {
			t.Errorf(".alert-icon sin %q: %s", want, icon)
		}
	}
	if strings.Contains(icon, "visibility: hidden") || strings.Contains(icon, "display: none") {
		t.Errorf("el emoji del aviso sale del árbol de accesibilidad en pantalla: %s", icon)
	}
	before := css[strings.Index(css, ".alert-icon::before {"):]
	before = before[:strings.Index(before, "}")]
	for _, want := range []string{`content: "";`, "visibility: visible", "print-color-adjust: exact"} {
		if !strings.Contains(before, want) {
			t.Errorf(".alert-icon::before sin %q: %s", want, before)
		}
	}
	for _, kind := range []string{"info", "warning", "danger", "success", "tip"} {
		if !strings.Contains(css, "--_doclang-alert-mark: var(--doclang-callout-"+kind+"-mark, var(--doclang-callout-"+kind+"-border,") {
			t.Errorf("el aviso %s no toma el color de su marca del borde del tema", kind)
		}
	}
}
