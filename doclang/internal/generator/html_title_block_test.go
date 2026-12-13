// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// staticHTML genera el HTML sin viewer (el que se imprime a PDF) de src con
// el bloque de título pedido.
func staticHTML(t *testing.T, src string, opts GeneratorOptions) string {
	t.Helper()
	opts.Format = "html"
	opts.TitleBlock = true
	out := filepath.Join(t.TempDir(), "doc.html")
	if err := New(newTestLogger()).Generate(parseDocLang(t, src), out, opts); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// titleBlockOf es el <header class="doc-title-block"> de la página, o "".
func titleBlockOf(page string) string {
	start := strings.Index(page, `<header class="doc-title-block">`)
	if start < 0 {
		return ""
	}
	end := strings.Index(page[start:], "</header>")
	return page[start : start+end+len("</header>")]
}

var docTitleH1 = regexp.MustCompile(`<h1 id="([^"]+)" class="doc-title">([^<]*)</h1>`)

// El título igual al primer encabezado, sin nada antes: el encabezado sube
// al lugar del título con su ancla y su número, una sola vez, antes del
// índice; el índice sigue apuntando a su ancla y la numeración sigue.
func TestTitleBlock_HoistsFirstHeading(t *testing.T) {
	src := "---\ntitle: Informe\nauthor: Ana\ndate: 2026-12-10\n---\n\n# Informe\n\nTexto.\n\n# Cierre\n\nMás.\n"
	opts := GeneratorOptions{TOC: true, TOCDepth: 3, Numbering: true}
	page := staticHTML(t, src, opts)
	block := titleBlockOf(page)
	m := docTitleH1.FindStringSubmatch(block)
	if m == nil {
		t.Fatalf("bloque sin el encabezado elevado:\n%s", block)
	}
	// El encabezado elevado es el del cuerpo sin bloque, byte a byte, más
	// su clase: misma ancla, mismo número.
	plainOpts := opts
	plainOpts.Format = "html"
	out := filepath.Join(t.TempDir(), "plain.html")
	if err := New(newTestLogger()).Generate(parseDocLang(t, src), out, plainOpts); err != nil {
		t.Fatal(err)
	}
	plain, _ := os.ReadFile(out)
	want := `<h1 id="` + m[1] + `">` + m[2] + `</h1>`
	if !strings.Contains(string(plain), want) {
		t.Errorf("el encabezado elevado %q no es el del cuerpo sin bloque", want)
	}
	if n := strings.Count(page, ">"+m[2]+"</h1>"); n != 1 {
		t.Errorf("el encabezado elevado sale %d veces, want 1", n)
	}
	if !strings.Contains(page, ">1. Cierre</h1>") || !strings.Contains(string(plain), ">1. Cierre</h1>") {
		t.Error("la numeración de lo que sigue cambió con el bloque")
	}
	toc := strings.Index(page, `<nav class="toc"`)
	if toc < 0 {
		toc = strings.Index(page, `class="toc"`)
	}
	if toc < 0 || strings.Index(page, block) > toc {
		t.Errorf("el bloque va antes del índice (bloque %d, índice %d)", strings.Index(page, block), toc)
	}
	if !strings.Contains(page[toc:], `href="#`+m[1]+`"`) {
		t.Errorf("el índice no apunta al ancla %q del encabezado elevado", m[1])
	}
	if !strings.Contains(block, `<p class="doc-meta">Ana <span aria-hidden="true">·</span> 2026-12-10</p>`) {
		t.Errorf("autor y fecha:\n%s", block)
	}
}

// Un encabezado numerado conserva su número al subir (como
// TestDOCXGenerator_TitleMatchingFirstHeading_KeepsNumbering).
func TestTitleBlock_HoistKeepsNumber(t *testing.T) {
	out := filepath.Join(t.TempDir(), "doc.html")
	opts := GeneratorOptions{Format: "html", Numbering: true, TitleBlock: true}
	if err := New(newTestLogger()).Generate(astSingleSection("Proyecto", "Proyecto"), out, opts); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(out)
	m := docTitleH1.FindStringSubmatch(titleBlockOf(string(page)))
	if m == nil || m[2] != "1. Proyecto" {
		t.Errorf("bloque:\n%s", titleBlockOf(string(page)))
	}
	if strings.Count(string(page), "Proyecto</h1>") != 1 {
		t.Error("el encabezado elevado sale dos veces")
	}
}

// Con contenido antes del encabezado igual al título, el encabezado se queda
// en su lugar y el título no se pinta: el bloque lleva solo autor y fecha.
func TestTitleBlock_ContentBeforeHeadingOmitsTitle(t *testing.T) {
	src := "---\ntitle: Informe\nauthor: Ana\n---\n\nPreámbulo.\n\n# Informe\n\nTexto.\n"
	page := staticHTML(t, src, GeneratorOptions{})
	block := titleBlockOf(page)
	if block == "" || strings.Contains(block, "doc-title\"") || strings.Contains(block, "Informe") {
		t.Errorf("el bloque debe llevar solo autor y fecha:\n%s", block)
	}
	if strings.Count(page, ">Informe</h1>") != 1 || strings.Index(page, "Preámbulo") > strings.Index(page, ">Informe</h1>") {
		t.Error("el encabezado no se quedó en su lugar, después del preámbulo")
	}
}

// Un título distinto del primer encabezado se pinta como párrafo de título
// y el encabezado se queda en el cuerpo.
func TestTitleBlock_DifferentTitle(t *testing.T) {
	src := "---\ntitle: Informe anual\n---\n\n# Introducción\n\nTexto.\n"
	page := staticHTML(t, src, GeneratorOptions{})
	block := titleBlockOf(page)
	if !strings.Contains(block, `<p class="doc-title">Informe anual</p>`) {
		t.Errorf("bloque:\n%s", block)
	}
	if strings.Contains(block, "doc-meta") {
		t.Error("sin autor ni fecha no va la línea de datos")
	}
	if !strings.Contains(page, ">Introducción</h1>") {
		t.Error("el encabezado distinto debe quedarse en el cuerpo")
	}
}

// El título se lee como en el cuerpo: {{variables}} y Markdown en línea, y el
// HTML que trae se escapa. Lo mismo el autor.
func TestTitleBlock_VariablesMarkdownAndEscaping(t *testing.T) {
	src := "---\ntitle: \"Informe **{{author}}** <b>x</b>\"\nauthor: \"Ana & <i>Bea</i>\"\n---\n\n# Introducción\n\nTexto.\n"
	block := titleBlockOf(staticHTML(t, src, GeneratorOptions{}))
	if !strings.Contains(block, "<strong>Ana &amp; &lt;i&gt;Bea&lt;/i&gt;</strong>") {
		t.Errorf("título sin la variable o sin el Markdown:\n%s", block)
	}
	if strings.Contains(block, "<b>x</b>") || strings.Contains(block, "<i>Bea</i>") {
		t.Errorf("HTML sin escapar en el bloque:\n%s", block)
	}
	if !strings.Contains(block, `<p class="doc-meta">Ana &amp; &lt;i&gt;Bea&lt;/i&gt;</p>`) {
		t.Errorf("autor sin escapar:\n%s", block)
	}
}

// Con {{variables}} de los dos lados, el título igual al encabezado se eleva
// igual que en el DOCX (TestDOCXVariablesHoistedTitle).
func TestTitleBlock_HoistComparesWithVariables(t *testing.T) {
	src := "---\ntitle: \"Informe {{author}}\"\nauthor: Ana\n---\n\n# Informe Ana\n\nTexto.\n"
	page := staticHTML(t, src, GeneratorOptions{})
	if m := docTitleH1.FindStringSubmatch(titleBlockOf(page)); m == nil || m[2] != "Informe Ana" {
		t.Errorf("no se elevó el encabezado:\n%s", titleBlockOf(page))
	}
	if strings.Count(page, "Informe Ana</h1>") != 1 {
		t.Error("el encabezado elevado sale dos veces")
	}
}

// Sin front matter no hay bloque, aunque se pida; sin pedirlo, tampoco; y el
// viewer interactivo no cambia.
func TestTitleBlock_Absent(t *testing.T) {
	if b := titleBlockOf(staticHTML(t, "# Uno\n\nTexto.\n", GeneratorOptions{})); b != "" {
		t.Errorf("sin front matter salió un bloque:\n%s", b)
	}
	src := "---\ntitle: Informe anual\nauthor: Ana\n---\n\n# Introducción\n\nTexto.\n"
	out := filepath.Join(t.TempDir(), "doc.html")
	if err := New(newTestLogger()).Generate(parseDocLang(t, src), out, GeneratorOptions{Format: "html"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(out); strings.Contains(string(data), "doc-title-block\"") {
		t.Error("sin TitleBlock salió el bloque")
	}
	viewer := staticHTML(t, src, GeneratorOptions{InteractiveViewer: true, TOC: true})
	if titleBlockOf(viewer) != "" {
		t.Error("el viewer interactivo no lleva bloque de título")
	}
}

// El PDF arma sus opciones con la misma regla.
func TestTitleBlock_PDFOptions(t *testing.T) {
	doc := parseDocLang(t, "---\ntitle: Informe anual\ndate: 2026-12-10\n---\n\n# Introducción\n\nTexto.\n")
	opts := pdfDocumentOptions(doc, GeneratorOptions{TitleBlock: true}, "Informe anual")
	if opts.TitleBlock == nil || opts.TitleBlock.Title != "Informe anual" || opts.TitleBlock.HoistFirstSection {
		t.Errorf("TitleBlock = %+v", opts.TitleBlock)
	}
	if pdfDocumentOptions(doc, GeneratorOptions{}, "Informe anual").TitleBlock != nil {
		t.Error("sin TitleBlock el PDF no lleva bloque")
	}
}
