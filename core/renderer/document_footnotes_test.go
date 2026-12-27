// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/footnotes"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

func footnoteDoc(t *testing.T, source string) *ast.AST {
	t.Helper()
	doc, _ := parser.New(util.NewNoop()).ParseDocument(source, "x.doclang")
	return doc
}

// footnoteBody es el HTML del cuerpo con las notas encendidas.
func footnoteBody(t *testing.T, source string, opts renderer.DocumentHTMLOptions) string {
	t.Helper()
	opts.Footnotes = true
	html := renderer.GenerateDocumentHTML(footnoteDoc(t, source), opts, &renderer.RenderContext{LiteralCode: true})
	_, html, _ = strings.Cut(html, "<body")
	html, _, _ = strings.Cut(html, "<script")
	return html
}

const noteLink = `<sup><a id="fnref:%s" href="#fn:%d" role="doc-noteref">%[2]d</a></sup>`

func link(id string, n int) string { return fmt.Sprintf(noteLink, id, n) }

func TestDocumentFootnotes(t *testing.T) {
	for _, c := range []struct {
		name, in  string
		want, not []string
	}{
		{"numeración y repetida", "B[^b], a[^a], b[^B].\n\n[^a]: A.\n\n    Otro **A**.\n\n[^b]: B.\n", []string{
			"<p>B" + link("1", 1) + ", a" + link("2", 2) + ", b" + link("1-2", 1) + ".</p>",
			`<li id="fn:1"><p>B. <a href="#fnref:1" role="doc-backlink" aria-label="Volver a la referencia 1">↩︎</a> <a href="#fnref:1-2" role="doc-backlink" aria-label="Volver a la referencia 1-2">↩︎<sup>2</sup></a></p></li>`,
			`<li id="fn:2"><p>A.</p><p>Otro <strong>A</strong>. <a href="#fnref:2"`,
			`<section class="footnotes" role="doc-endnotes" aria-labelledby="fn:title">`, `<span id="fn:title">Notas</span>`,
		}, []string{"[^"}},
		{"idioma", "---\nlang: en\n---\n\nA[^1].\n\n[^1]: N.\n", []string{`<span id="fn:title">Notes</span>`, `aria-label="Back to reference 1"`}, nil},
		{"dentro de una liga", "[ver [^1] aquí](https://x.mx) y [^1](https://y.mx).\n\n[^1]: N.\n", []string{
			`<a href="https://x.mx">ver <sup id="fnref:1">1</sup> aquí</a> y <a href="https://y.mx">^1</a>`, `href="#fnref:1"`}, nil},
		{"liga rechazada", "[ver [^1]](javascript:alert(1)).\n\n[^1]: N.\n", []string{"ver " + link("1", 1)}, []string{"javascript"}},
		{"formato", "**a[^1]** *[^1]b* [rojo[^1]]{.danger}\n\n[^1]: N.\n", []string{
			"<strong>a" + link("1", 1) + "</strong>", "<em>" + link("1-2", 1) + "b</em>", "rojo" + link("1-3", 1) + "</span>"}, nil},
		{"literales", "`[^1]` ``x ` [^1]`` ![a [^1] b](a.png) ![^1](b.png) [^1]{.danger} a[^1]\n\n[^1]: Ver [^1].\n", []string{
			"<code>[^1]</code> <code>x ` [^1]</code> ", `alt="a [^1] b"`, `alt="^1"`, "^1</span>", "a" + link("1", 1), "<p>Ver [^1]. <a"}, []string{"fnref:1-2"}},
		{"sin pareja", "A[^1] [^2] [^abc] [^0-9]+.\n\n[^1]: Uno.\n[^1]: Dos.\n\n[^3]: Tres.\n", []string{
			"A" + link("1", 1) + " [^2] [^abc] [^0-9]+.", "<p>[^1]: Dos.</p>", "<p>[^3]: Tres.</p>"}, nil},
		{"variables", "---\nvariables:\n  v: \"[^1] `\"\n  w: valor\n---\n\nA[^1] {{v}}.\n\n[^1]: N {{w}} \\ref{fig:a}.\n", []string{
			"A" + link("1", 1) + " [^1] `.", "N valor \\ref{fig:a}."}, []string{"fnref:1-2"}},
		{"una variable arma una etiqueta", "---\nvariables:\n  v: \"![\"\n  w: \"[x](http://a.mx/\"\n---\n\n{{v}}a [^Uno] onerror=alert(1)](a.png) {{w}}[^1]) b[^1]\n\n[^uno]: N.\n[^1]: M.\n", []string{
			`alt="a [^Uno] onerror=alert(1)"`, `<a href="http://a.mx/[^1]">x</a> b` + link("2", 2)}, []string{"fnref:1"}},
		{"la etiqueta vuelve escapada a un atributo", "---\nvariables:\n  v: \"![\"\n---\n\n{{v}}a [^x\"onerror=y<b>] b](a.png) c[^x\"onerror=y<b>].\n\n[^x\"onerror=y<b>]: N.\n", []string{
			`alt="a [^x&quot;onerror=y&lt;b&gt;] b"`, "c" + link("1", 1)}, nil},
		{"etiquetas hostiles", "A[^\"><script>x</script>] b[^');--] c[^&quot;].\n\n[^\"><script>x</script>]: <img src=x onerror=y>.\n[^');--]: Dos.\n[^&quot;]: Tres.\n", []string{
			"A" + link("1", 1) + " b" + link("2", 2) + " c" + link("3", 3), "<p>&lt;img src=x onerror=y&gt;. <a"}, []string{"<script>x", "<img"}},
		{"uso privado", "\ue000 \ue001 \ue0001\ue001 a[^1]\n\n[^1]: N.\n", []string{"\ue000 \ue001 \ue0001\ue001 a" + link("1", 1)}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			html := footnoteBody(t, c.in, renderer.DocumentHTMLOptions{})
			for _, want := range c.want {
				if !strings.Contains(html, want) {
					t.Errorf("falta %s en\n%s", want, html)
				}
			}
			for _, not := range c.not {
				if strings.Contains(html, not) {
					t.Errorf("sobra %s en\n%s", not, html)
				}
			}
		})
	}
}

// Un carácter de uso privado que el autor escribe, o que sale de una entidad o
// de una variable, no se confunde con la marca de una referencia.
func TestDocumentFootnotesPrivateUse(t *testing.T) {
	const mark = "\ue0000\ue001"
	for _, c := range [][2]string{
		{"&#xE000;"}, {"&#xE000;0&#xE001;"}, {"&#xE000;1&#xE001;"}, {"&#57344;0&#57345;"}, {"&amp;#xE000;0&amp;#xE001;"},
		{"{{v}}", "&#xE000;0&#xE001;"}, {"{{v}}", "&amp;#xE000;"}, {"{{v}}", mark},
		{"&#x{{v}}", "E000;"}, {"&#x{{v}}#xE001;", "E000;0&"}, {"&{{v}}000;", "#xE"},
		{mark}, {"\ue000"}, {"\ue000999\ue001"},
	} {
		destination := c[0]
		source := "---\nvariables:\n  v: \"" + c[1] + "\"\n---\n\n# T[^1]\n\n[x](http://a.mx/" + destination + ") A[^1].\n\n[^1]: Nota.\n"
		for _, opts := range footnoteLayouts {
			checkFootnotes(t, source, opts)
			html := footnoteBody(t, source, opts)
			if !regexp.MustCompile(`<a href="http://a\.mx/[^"<>]*">x</a> A<sup><a id="fnref:`).MatchString(html) {
				t.Errorf("%s: la liga no salió igual\n%s", c, html)
			}
			if strings.Count(html, "Nota.") != 1 {
				t.Errorf("%s: la nota sale %d veces", c, strings.Count(html, "Nota."))
			}
		}
	}

	// En los textos que no son del cuerpo.
	source := "---\nauthor: \"A" + mark + "\"\nvariables:\n  v: \"" + mark + "\"\n---\n\n# T\n\n{{v}} A[^1].\n\n[^1]: Nota.\n"
	header := &ast.HeaderFooterConfig{Header: &ast.HeaderConfig{Enabled: true, Text: &ast.HeaderFooterText{Left: "H" + mark}}}
	opts := renderer.DocumentHTMLOptions{
		Title: "T" + mark, HeaderFooter: header, ShowHeaders: true, ShowFooters: true, PageBreaks: true, TOC: true,
		TitleBlock: &renderer.DocumentTitleBlock{Title: "B" + mark},
	}
	checkFootnotes(t, source, opts)
	if html := footnoteBody(t, source, opts); !strings.Contains(html, mark+" A"+link("1", 1)) || !strings.Contains(html, "B"+mark) || !strings.Contains(html, "H"+mark) {
		t.Errorf("cambió un texto con caracteres de uso privado\n%s", html)
	}
}

// La marca no llega al índice, al <title> ni a los ids, que son los mismos
// que sin notas; en el título elevado sí se dibuja.
func TestDocumentFootnotesInHeadings(t *testing.T) {
	const source = "# Informe [^1]\n\n## Sub[^nota2], fin\n\nTexto.\n\n# Otro[^1]\n\n[^1]: Uno.\n[^nota2]: Dos.\n"
	for name, opts := range map[string]renderer.DocumentHTMLOptions{
		"índice":  {TOC: true, TOCDepth: 3, Title: "Informe [^1]", TitleBlock: &renderer.DocumentTitleBlock{HoistFirstSection: true}},
		"visor":   {TOC: true, TOCDepth: 3, InteractiveViewer: true, Title: "Informe [^1]"},
		"páginas": {TOC: true, TOCDepth: 3, ShowHeaders: true, PageBreaks: true, Title: "Informe [^1]"},
	} {
		t.Run(name, func(t *testing.T) {
			opts.Footnotes = true
			html := renderer.GenerateDocumentHTML(footnoteDoc(t, source), opts, nil)
			for _, want := range []string{
				"<title>Informe</title>",
				`href="#informe-1"`, `href="#subnota2-fin"`, ">Sub, fin<", ">Otro<",
				`<h2 id="subnota2-fin">Sub` + link("2", 2) + ", fin</h2>",
				">Informe " + link("1", 1) + "</h1>", ">Otro" + link("1-2", 1) + "</h1>",
			} {
				if !strings.Contains(html, want) {
					t.Errorf("falta %s", want)
				}
			}
			if strings.Contains(html, "[^") {
				t.Error("quedó una marca en el HTML")
			}
			if name == "páginas" && strings.Index(html, "doc-endnotes") > strings.LastIndex(html, `<div class="page-footer"`) && strings.Contains(html, `<div class="page-footer"`) {
				t.Error("las notas quedaron fuera de la última página")
			}
		})
	}
}

// Un documento sin parejas sale igual con la opción encendida que apagada.
func TestDocumentFootnotesWithoutPairs(t *testing.T) {
	for _, source := range []string{"# A\n\nTexto [^abc].\n", "A[^1].\n", "A.\n\n[^1]: N.\n"} {
		var out [2]string
		for i := range out {
			html := renderer.GenerateDocumentHTML(footnoteDoc(t, source), renderer.DocumentHTMLOptions{TOC: true, Footnotes: i == 1}, nil)
			out[i] = regexp.MustCompile(`nonce[-="]*[A-Za-z0-9+/_=-]+`).ReplaceAllString(html, "")
		}
		if out[0] != out[1] {
			t.Errorf("%q cambia", source)
		}
	}
}

var (
	idPattern   = regexp.MustCompile(` id="([^"]*)"`)
	hrefPattern = regexp.MustCompile(`href="#([^"]*)"`)
	noteInTag   = regexp.MustCompile(`<[a-zA-Z/][^<>]*<`)
	noteInCode  = regexp.MustCompile(`<code>(?:[^<]|<[^/])*id="fnref:`)
	numbers     = regexp.MustCompile(`<sup(?: id="fnref:\d+(?:-\d+)?")?>(?:<a id="fnref:[^"]*"[^>]*>)?(\d+)(?:</a>)?</sup>`)
)

// checkFootnoteHTML comprueba lo que cumple cualquier salida: ids únicos, ligas
// con destino y ninguna referencia dentro de una etiqueta o de código.
func checkFootnoteHTML(t *testing.T, source, html string) {
	t.Helper()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf(format+"\n%s\n----\n%s", append(args, source, html)...)
	}
	ids := map[string]bool{}
	for _, m := range idPattern.FindAllStringSubmatch(html, -1) {
		if ids[m[1]] {
			fail("id repetido: %s", m[1])
		}
		ids[m[1]] = true
	}
	for _, m := range hrefPattern.FindAllStringSubmatch(html, -1) {
		if strings.HasPrefix(m[1], "fn") && !ids[m[1]] {
			fail("liga sin destino: %s", m[1])
		}
	}
	body, _, _ := strings.Cut(html, `<section class="footnotes"`)
	if noteInTag.MatchString(html) {
		fail("una referencia quedó dentro de una etiqueta")
	}
	if n, m := strings.Count(html, `role="doc-backlink"`), strings.Count(body, `id="fnref:`); n != m {
		fail("hay %d regresos para %d referencias", n, m)
	}
	if noteInCode.MatchString(body) {
		fail("una referencia quedó dentro de código")
	}
	if n := strings.Count(html, `role="doc-endnotes"`); n != 1 && strings.Contains(html, `id="fnref:`) {
		fail("hay %d secciones de notas", n)
	}
	for _, r := range html {
		if r >= 0xf0000 {
			fail("quedó una marca interna")
		}
	}
}

// checkFootnotes comprueba además que salen las mismas referencias que contó
// Resolve, y en el orden de sus números.
func checkFootnotes(t *testing.T, source string, opts renderer.DocumentHTMLOptions) {
	t.Helper()
	doc := footnoteDoc(t, source)
	set := footnotes.Resolve(doc)
	html := footnoteBody(t, source, opts)
	checkFootnoteHTML(t, source, html)
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf(format+"\n%s\n----\n%s", append(args, source, html)...)
	}
	body, _, _ := strings.Cut(html, `<section class="footnotes"`)
	next := 1
	for _, m := range numbers.FindAllStringSubmatch(body, -1) {
		if m[1] == fmt.Sprint(next) {
			next++
		} else if m[1] > fmt.Sprint(next) && len(m[1]) >= len(fmt.Sprint(next)) {
			fail("sale %s antes que %d", m[1], next)
		}
	}
	if next != len(set.Notes())+1 {
		fail("se dibujaron %d notas de %d", next-1, len(set.Notes()))
	}
	total := 0
	for _, n := range set.Notes() {
		total += n.References
	}
	if n := strings.Count(body, `id="fnref:`); n != total {
		fail("hay %d referencias y se contaron %d", n, total)
	}
}

var footnoteLayouts = []renderer.DocumentHTMLOptions{
	{},
	{TOC: true, TOCDepth: 3, Numbering: true, TitleBlock: &renderer.DocumentTitleBlock{HoistFirstSection: true}},
	{TOC: true, TOCDepth: 3, InteractiveViewer: true},
	{ShowHeaders: true, ShowFooters: true, PageBreaks: true, TOC: true},
}

// Una referencia en cada tipo de campo: los números salen en el orden del
// cuerpo y cada nota tiene su regreso.
func TestFootnotesInEveryField(t *testing.T) {
	const source = "# T[^1]\n\n## S[^2]\n\nP[^3] `[^x]` [l [^4]](u)\n\n- i[^5]\n  - j[^6]\n\n1. n[^7]\n\n- [ ] c[^8]\n\n| h[^9] | b |\n|---|---|\n| c[^10] | d |\n\n" +
		"> q[^11]\n> - l[^12]\n\n::: info A[^13]\nt[^14]\n\n- k[^15]\n\n| x[^16] |\n|---|\n| y |\n:::\n\n" +
		"::: grid\n::: column\nA[^17] `[^x]`\n## Sub[^18]\n[a [^19] b](u)\n:::\n::: column typed\nB[^20].\n\n- m[^21]\n:::\n:::\n\n" +
		"![alt [^x]](a.png)\n\n```\n[^x]\n```\n\n# U[^22]\n\nFin[^3].\n\n"
	var b strings.Builder
	b.WriteString(source)
	for i := 22; i > 0; i-- {
		fmt.Fprintf(&b, "[^%d]: Nota %d.\n", i, i)
	}
	if n := len(footnotes.Resolve(footnoteDoc(t, b.String())).Notes()); n != 22 {
		t.Fatalf("%d notas", n)
	}
	for _, opts := range footnoteLayouts {
		checkFootnotes(t, b.String(), opts)
	}
	strict := "---\nmode: strict\n---\n\nSECTION \"T[^1]\"\n  TEXT\n    A[^2]\n    [^1]: Uno.\n    [^2]: Dos.\n"
	checkFootnotes(t, strict, footnoteLayouts[0])
}

// Documentos al azar con las piezas que se cruzan: lo que cuenta Resolve es lo
// que dibuja el renderer.
func TestFootnotesRandom(t *testing.T) {
	pieces := []string{"[^1]", "[^2]", "[^3]", "[^9]", "`", "``", "*", "**", "==", "[", "]", "](u)", "(", ")", "![", "](a.png)", "{.danger}", "{lang=en}", "\\", "\"t\"", "<", ">", ":", " ", " ", "a", "b", "&", "{{v}}", "~~", "\\(", "](<", ">)", "](&#xE000;0&#xE001;)", "](&#xE000;{{v}})", "\ue0010\ue002"}
	starts := []string{"", "", "- ", "> ", "> - ", "## ", "# ", "| ", "  ", "::: info\n"}
	// Un valor puede armar una imagen, una liga o código alrededor de una marca
	// que en la fuente era una referencia.
	values := []string{"x", "![", "[x](http://a/", "](u \\\"", "`", "](a.png)", "a\\n- b", "&#xE000;0&#xE001;"}
	r := rand.New(rand.NewSource(7))
	n := 1500
	if testing.Short() {
		n = 500
	}
	for i := range n {
		var b strings.Builder
		value := values[i%len(values)]
		b.WriteString("---\nvariables:\n  v: \"" + value + "\"\n---\n\n# T\n\n")
		for range 1 + r.Intn(4) {
			start := starts[r.Intn(len(starts))]
			b.WriteString(start)
			for range r.Intn(12) {
				b.WriteString(pieces[r.Intn(len(pieces))])
			}
			switch start {
			case "| ":
				b.WriteString(" |\n|---|\n| c |")
			case "::: info\n":
				b.WriteString("\n:::")
			case "> - ":
				b.WriteString("\n>   " + pieces[r.Intn(len(pieces))] + pieces[r.Intn(len(pieces))])
			}
			b.WriteString("\n\n")
		}
		b.WriteString("[^1]: Uno.\n[^2]: Dos.\n[^3]: Tres.\n")
		opts := footnoteLayouts[r.Intn(len(footnoteLayouts))]
		if value == "x" {
			checkFootnotes(t, b.String(), opts)
			continue
		}
		opts.Footnotes = true
		for _, literal := range []bool{true, false} {
			html := renderer.GenerateDocumentHTML(footnoteDoc(t, b.String()), opts, &renderer.RenderContext{LiteralCode: literal})
			_, html, _ = strings.Cut(html, "<body")
			html, _, _ = strings.Cut(html, "<script")
			checkFootnoteHTML(t, b.String(), html)
		}
	}
}

// Miles de referencias y de notas cuestan en proporción.
func TestDocumentFootnotesLinear(t *testing.T) {
	cost := func(n int) time.Duration {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "a[^%d] [b [^1]](u) c[^%d]\n\n", i, i)
		}
		for i := range n {
			fmt.Fprintf(&b, "[^%d]: Nota.\n", i)
		}
		doc := footnoteDoc(t, b.String())
		best := time.Hour
		for range 3 {
			start := time.Now()
			renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{Footnotes: true}, nil)
			best = min(best, time.Since(start))
		}
		return best
	}
	small, large := cost(500), cost(4000)
	if large > 200*time.Millisecond && large > 24*small {
		t.Errorf("500 → %v, 4000 → %v", small, large)
	}
}
