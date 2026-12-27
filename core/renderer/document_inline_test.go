// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer_test

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// documentMain es el cuerpo que dibuja un documento, en una línea.
func documentMain(doc *ast.AST) string {
	html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{Footnotes: true}, &renderer.RenderContext{LiteralCode: true})
	_, html, _ = strings.Cut(html, `<body`)
	_, html, _ = strings.Cut(html, ">")
	html, _, _ = strings.Cut(html, "</body")
	html, _, _ = strings.Cut(html, "<script")
	return strings.TrimSpace(regexp.MustCompile(`\s*\n\s*`).ReplaceAllString(html, ""))
}

func TestDocumentInline(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		// Comentarios.
		{"comentario en su bloque", "Antes.\n\n<!-- X -->\n\nDespués.", "<p>Antes.</p><p>Después.</p>"},
		{"comentario a media línea", "Hola <!-- X --> mundo<!-- Y -->.", "<p>Hola mundo.</p>"},
		{"comentario en una lista", "- uno <!-- X -->\n- <!-- Y -->\n- dos", "<ul><li>uno</li><li>dos</li></ul>"},
		{"lista sólo con comentarios", "a\n\n- <!-- X -->\n\nb", "<p>a</p><p>b</p>"},
		{"comentario en una celda", "| a | b |\n|---|---|\n| <!-- X --> | c <!-- Y --> |",
			`<table><thead><tr><th scope="col">a</th><th scope="col">b</th></tr></thead><tbody><tr><td></td><td>c</td></tr></tbody></table>`},
		{"comentario en código", "`<!-- a -->` y\n\n```html\n<!-- b -->\n```",
			`<p><code>&lt;!-- a --&gt;</code> y</p><pre><code class="language-html">&lt;!-- b --&gt;</code></pre>`},
		{"comentario en un destino", "[a](http://a.mx/<!--b-->)", `<p><a href="http://a.mx/&lt;!--b--&gt;">a</a></p>`},
		{"comentario sin cerrar", "a <!-- b", "<p>a &lt;!-- b</p>"},
		{"comentario con formato", "**a <!-- ** --> b**", "<p><strong>a b</strong></p>"},

		// Saltos.
		{"br", "a<br>b<br/>c<BR />d", "<p>a<br>b<br>c<br>d</p>"},
		{"br en una celda y en una lista", "| a |\n|---|\n| x<br>y |\n\n- m<br>n",
			`<table><thead><tr><th scope="col">a</th></tr></thead><tbody><tr><td>x<br>y</td></tr></tbody></table><ul><li>m<br>n</li></ul>`},
		{"br con atributos o en código", "a<br onclick=x>b `<br>`", "<p>a&lt;br onclick=x&gt;b <code>&lt;br&gt;</code></p>"},

		// Ligas sueltas.
		{"url suelta", "Ver https://example.com/a_b_c?x=1&y=*2*, y www.example.com.",
			`<p>Ver <a href="https://example.com/a_b_c?x=1&amp;y=*2">https://example.com/a_b_c?x=1&amp;y=*2</a>*, y <a href="http://www.example.com">www.example.com</a>.</p>`},
		{"paréntesis finales", "(https://a.mx/x_(y)) (www.a.mx/b)", `<p>(<a href="https://a.mx/x_(y)">https://a.mx/x_(y)</a>) (<a href="http://www.a.mx/b">www.a.mx/b</a>)</p>`},
		{"entre ángulos", "<https://a.mx/x_y_z> <ana@a.mx>", `<p><a href="https://a.mx/x_y_z">https://a.mx/x_y_z</a> <a href="mailto:ana@a.mx">ana@a.mx</a></p>`},
		{"url en código, liga e imagen", "`https://a.mx` [https://b.mx](https://c.mx) ![https://d.mx](d.png)",
			`<p><code>https://a.mx</code> <a href="https://c.mx">https://b.mx</a> <img src="d.png" alt="https://d.mx"></p>`},
		{"url con formato", "**https://a.mx** ==www.b.mx==", `<p><strong><a href="https://a.mx">https://a.mx</a></strong> <mark><a href="http://www.b.mx">www.b.mx</a></mark></p>`},
		{"url en un span", "[ver www.a.mx]{.danger}", `<p><span class="slidelang-text-danger">ver <a href="http://www.a.mx">www.a.mx</a></span></p>`},
		{"esquema prohibido", "<javascript:alert(1)> javascript:alert(1)", "<p>&lt;javascript:alert(1)&gt; javascript:alert(1)</p>"},

		// Ligas por referencia.
		{"referencias", "Ver [guía][1], [La  Casa][] y [la casa].\n\n[1]: https://a.mx/1 \"T\"\n[La casa]: <b.html>",
			`<p>Ver <a href="https://a.mx/1" title="T">guía</a>, <a href="b.html">La  Casa</a> y <a href="b.html">la casa</a>.</p>`},
		{"imagen por referencia", "![**a**][im] [![b][im]][im]\n\n[im]: a.png", `<p><img src="a.png" alt="a"> <a href="a.png"><img src="a.png" alt="b"></a></p>`},
		{"corchetes en la prosa", "[x] a[0] [y][z] [1]{.kbd}\n\n[1]: https://u.mx\n[y]: https://v.mx", `<p>[x] a[0] [y][z] <kbd class="slidelang-kbd">1</kbd></p>`},
		{"la primera definición gana", "[a]\n\n[a]: 1\n[a]: 2", `<p><a href="1">a</a></p>`},
		{"comentario con definición", "a\n\n[//]: # (nota)\n\nb", "<p>a</p><p>b</p>"},
		{"referencia prohibida", "[a] ![b][a]\n\n[a]: javascript:alert(1)", "<p>a b</p>"},
		{"referencias en listas y tablas", "- [a]\n\n| [a] |\n|---|\n| [b][a] |\n\n[a]: u",
			`<ul><li><a href="u">a</a></li></ul><table><thead><tr><th scope="col"><a href="u">a</a></th></tr></thead><tbody><tr><td><a href="u">b</a></td></tr></tbody></table>`},
		{"definición que no usa nadie ni es dirección", "[Nota]: importante\n\n[Fecha]: 2026-01-01\n[Cliente]: **ACME** (México)\n\nb",
			"<p>[Nota]: importante</p><p>[Fecha]: 2026-01-01<br>[Cliente]: <strong>ACME</strong> (México)</p><p>b</p>"},
		{"definición usada que no es dirección", "[Nota]: importante\n\nVer [nota].", `<p>Ver <a href="importante">nota</a>.</p>`},
		{"definición usada en un título", "[Nota]: importante\n\n## Ver [nota]\n", `<h2 id="ver-nota">Ver <a href="importante">nota</a></h2>`},
		{"no es una definición", "[a]: dos palabras\n\n[a]", "<p>[a]: dos palabras</p><p>[a]</p>"},

		// Formatos y ligas.
		{"énfasis que cruza dos ligas", "[Básico*](https://a.mx/b) y [Pro*](https://a.mx/p)",
			`<p><a href="https://a.mx/b">Básico*</a> y <a href="https://a.mx/p">Pro*</a></p>`},
		{"énfasis que cruza dos imágenes", "![a*](a.png) y ![b*](b.png)", `<p><img src="a.png" alt="a*"> y <img src="b.png" alt="b*"></p>`},
		{"énfasis que contiene o queda dentro", "**a [b](u) c** [*d* **e**](v)",
			`<p><strong>a <a href="u">b</a> c</strong> <a href="v"><em>d</em> <strong>e</strong></a></p>`},
		{"todos los formatos cruzados", "**[a**](u) ~~[b~~](u) ==[c==](u) _[d_](u)",
			`<p>**<a href="u">a**</a> ~~<a href="u">b~~</a> ==<a href="u">c==</a> _<a href="u">d_</a></p>`},

		// Entidades.
		{"entidades", "a&nbsp;b &copy; &mdash; &#8212; &#x2014;", "<p>a\u00a0b © — — —</p>"},
		{"signos", "&lt;b&gt; &amp; &amp;lt; &quot;", "<p>&lt;b&gt; &amp; &amp;lt; &quot;</p>"},
		{"entidades en código", "`&copy;`", "<p><code>&amp;copy;</code></p>"},
		{"no son entidades", "&region= &nada; AT&T &#0;", "<p>&amp;region= &amp;nada; AT&amp;T \ufffd</p>"},
		{"una entidad no es un delimitador", "&#42;a&#42; &#91;b](u) &#96;c&#96;", "<p>*a* [b](u) `c`</p>"},
		{"una entidad no es HTML", "&lt;br&gt; &lt;!-- a --&gt; &#60;script&#62;", "<p>&lt;br&gt; &lt;!-- a --&gt; &lt;script&gt;</p>"},

		// Escapes.
		{"diagonales", `\# \*a\* \[b](u) \<br> \&copy; \\ \a`, `<p># *a* [b](u) &lt;br&gt; &amp;copy; \ \a</p>`},
		{"nota escapada", "a\\[^1] b[^1]\n\n[^1]: N.", `a[^1] b<sup>`},
		{"nota en un comentario", "a <!-- [^1] --> b\n\n[^1]: N.", `<p>a b</p>`},
		{"diagonal en una fórmula", `Es $$50\%\,x$$ \% \(a\;b\)`, `<p>Es $$50\%\,x$$ % \(a\;b\)</p>`},
		{"fórmula con corchetes", `Sea \[ x = \frac{a}{b} \\[2pt] \, y \] \%`, `<p>Sea \[ x = \frac{a}{b} \\[2pt] \, y \] %</p>`},
		{"fórmula en varias líneas", "a\n\\[\nx = \\frac{a}{b}\n\\]\nb", `<p>a \[ x = \frac{a}{b} \] b</p>`},
		{"fórmula en una celda", "| a |\n|---|\n| \\[ x = \\alpha \\] |",
			`<table><thead><tr><th scope="col">a</th></tr></thead><tbody><tr><td>\[ x = \alpha \]</td></tr></tbody></table>`},
		{"fórmula en una cita", "> \\[ x = 1 \\]\n\n> a\n> \\[\n>   x^* = \\alpha \\\\\n>   y^* = \\beta\n> \\]\n> b",
			`<blockquote><p>\[ x = 1 \]</p></blockquote><blockquote><p>a<br>\[<br>x^* = \alpha \\<br>y^* = \beta<br>\]<br>b</p></blockquote>`},
		{"corchetes escapados que no son fórmula", `\[Nota\] \[x\] \[clave=1\] \[a](u) \[b\](u)`, `<p>[Nota] [x] [clave=1] [a](u) [b](u)</p>`},
		{"liga por referencia en una fórmula", "\\[ a[1] = \\frac{1}{2} \\] [1]\n\n[1]: u", `<p>\[ a[1] = \frac{1}{2} \] <a href="u">1</a></p>`},
		{"diagonal en código", "`\\#`", `<p><code>\#</code></p>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := documentMain(footnoteDoc(t, c.in))
			if strings.Contains(c.name, "nota") && strings.Contains(got, c.want) {
				return
			}
			if got != c.want {
				t.Errorf("%q\n da %s\nquería %s", c.in, got, c.want)
			}
		})
	}
}

// El salto forzado lo escribe el parser en el Content.
func TestDocumentHardBreak(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	for _, c := range []struct{ content, want string }{
		{"a\\\nb", "<p>a<br>b</p>"},
		{"**a\\\nb** c", "<p><strong>a<br>b</strong> c</p>"},
		{"`a\\\nb`", `<p><code>a\ b</code></p>`},
		{"a \\\\\nb", `<p>a \<br>b</p>`},
	} {
		doc := ast.NewAST(pos)
		block := ast.NewContentBlock(pos, "content")
		block.Elements = []ast.Element{ast.NewTextElement(pos, c.content)}
		quote := ast.NewQuoteElement(pos, c.content)
		block.Elements = append(block.Elements, quote)
		special := ast.NewSpecialBlockElement(pos, "note", "- a\\\n  b")
		block.Elements = append(block.Elements, special)
		doc.ContentBlocks = []ast.ContentBlock{*block}
		got := documentMain(doc)
		if !strings.HasPrefix(got, c.want) || !strings.Contains(got, "<blockquote>"+c.want) || !strings.Contains(got, "<ul><li>a<br>b</li></ul>") {
			t.Errorf("%q da %s", c.content, got)
		}
	}
}

// El título de una sección se dibuja con su Markdown; donde se repite como
// texto sale sin marcas, y su id no cambia.
func TestDocumentTitles(t *testing.T) {
	source := "# Uno **dos** `tres` [cuatro](u)<br>cinco &amp; <!-- X -->seis\n\n## Sub *a* https://a.mx<br>b <!-- X -->\n\nT.\n"
	doc := footnoteDoc(t, source)
	html := renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{Title: doc.ContentBlocks[0].Heading + doc.ContentBlocks[0].Title, TOC: true, TOCDepth: 3, ShowHeaders: true},
		&renderer.RenderContext{LiteralCode: true})
	anchor := renderer.DeriveAnchor("Uno **dos** `tres` [cuatro](u)<br>cinco &amp; seis")
	for _, want := range []string{
		`<h1 id="` + anchor + `">Uno <strong>dos</strong> <code>tres</code> <a href="u">cuatro</a><br>cinco &amp; seis</h1>`,
		`<span>Uno dos tres cuatro cinco &amp; seis</span>`,
		`<title>Uno dos tres cuatro cinco &amp; seis</title>`,
		`<a href="#` + anchor + `">Uno dos tres cuatro cinco &amp; seis</a>`,
		`">Sub <em>a</em> https://a.mx b</a>`,
		`">Sub <em>a</em> <a href="https://a.mx">https://a.mx</a><br>b</h2>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("falta %s", want)
		}
	}
	if strings.Contains(html, "X --") {
		t.Error("el comentario llegó al HTML")
	}

	doc = footnoteDoc(t, "# <!-- X -->\n\nT.\n")
	if got := documentMain(doc); got != "<p>T.</p>" {
		t.Errorf("un título que es un comentario da %s", got)
	}
}

// contentHTML y los demás campos *HTML son lo que se dibuja.
func TestDocumentInlineFieldsMatchTheHTML(t *testing.T) {
	source := "# T **a** [r]\n\n## S [r] <!-- x -->\n\nP [r] www.a.mx &copy; <!-- x --> a<br>b\n\n- L [r] <!-- x -->\n\n> C [r] <!-- x -->\n\n| [r] |\n|---|\n| <!-- x --> d |\n\n::: note\nB [r] <!-- x -->\n:::\n\n[r]: u\n"
	doc := footnoteDoc(t, source)
	html := documentMain(doc)
	renderer.PopulateInlineHTMLWithOptions(doc, nil, renderer.InlineHTMLOptions{LiteralCode: true, PlainBlockTitles: true, BlockProse: true})
	block := doc.ContentBlocks[0]
	fields := []string{block.TitleHTML + block.HeadingHTML}
	for _, el := range block.Elements {
		switch e := el.(type) {
		case *ast.TextElement:
			if strings.HasPrefix(e.Content, "[r]:") {
				if e.ContentHTML != "" {
					t.Errorf("la definición tiene contentHTML %q", e.ContentHTML)
				}
				continue
			}
			fields = append(fields, e.ContentHTML)
		case *ast.HeadingElement:
			fields = append(fields, e.TextHTML)
		case *ast.PointsElement:
			fields = append(fields, e.Items[0].ContentHTML)
		case *ast.QuoteElement:
			fields = append(fields, e.ContentHTML)
		case *ast.TableElement:
			fields = append(fields, e.HeadersHTML[0], e.RowsHTML[0][0])
		case *ast.SpecialBlockElement:
			fields = append(fields, e.ContentHTML)
		}
	}
	if len(fields) != 8 {
		t.Fatalf("campos: %q", fields)
	}
	for _, field := range fields {
		if field == "" || strings.Contains(field, "!--") || !strings.Contains(html, ">"+field+"<") {
			t.Errorf("%q no está en %s", field, html)
		}
	}
}

// De un párrafo de definiciones, contentHTML trae sólo las que se dibujan.
func TestDocumentDefinitionContentHTML(t *testing.T) {
	doc := footnoteDoc(t, "[r]: https://a.mx\n[Nota]: *importante*\n\n[s]: https://b.mx\n")
	html := documentMain(doc)
	renderer.PopulateInlineHTMLWithOptions(doc, nil, renderer.InlineHTMLOptions{LiteralCode: true, PlainBlockTitles: true, BlockProse: true})
	elements := doc.ContentBlocks[0].Elements
	drawn, hidden := elements[0].(*ast.TextElement), elements[1].(*ast.TextElement)
	if drawn.ContentHTML != "[Nota]: <em>importante</em>" || hidden.ContentHTML != "" || html != "<p>"+drawn.ContentHTML+"</p>" {
		t.Errorf("%q y %q; el HTML es %s", drawn.ContentHTML, hidden.ContentHTML, html)
	}
	if drawn.Content != "[r]: https://a.mx\n[Nota]: *importante*" {
		t.Errorf("content cambió: %q", drawn.Content)
	}
}

// Los LangRuns de un documento son los spans que dibuja, con su mismo texto.
func TestDocumentLangRunsMatchTheHTML(t *testing.T) {
	doc := footnoteDoc(t, `[a &amp; \# <!-- x -->b]{lang=en} \[c]{lang=en} [d\]{lang=en} <!-- [e]{lang=en} -->`)
	renderer.PopulateLangRunsWithOptions(doc, nil, renderer.InlineHTMLOptions{LiteralCode: true})
	runs := doc.ContentBlocks[0].Elements[0].(*ast.TextElement).LangRuns
	if len(runs) != 1 || runs[0].Text != "a & # b" {
		t.Errorf("%+v", runs)
	}
}

// Una marca interna no se puede escribir con una entidad: el acento grave del
// valor de una variable no aparece en el href.
func TestDocumentInlineMarksCannotBeWritten(t *testing.T) {
	got := documentMain(footnoteDoc(t, "---\nvariables:\n  v: \"a`b\"\n---\n\n[x](http://a.mx/&#xE000;b) {{v}}\n"))
	if strings.Contains(got, "a.mx/`") || strings.Contains(got, "a.mx/%60") || !strings.HasSuffix(got, "a`b</p>") {
		t.Error(got)
	}
}

// Los datos de un marcador y los títulos de un diagrama no son Markdown.
func TestDocumentDataFieldsAreNotMarkdown(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	raw := `a \# &copy; <!-- b -->`
	chart := ast.NewMermaidElement(pos, "graph", "graph TD\nA-->B")
	chart.Title = raw
	m := &ast.MapElement{MapType: "city", Markers: []ast.MapMarker{{Label: raw, Details: raw}}}
	for _, el := range []ast.Element{chart, m} {
		html := renderer.RenderElementToHTML(el, nil, &renderer.RenderContext{LiteralCode: true})
		if !strings.Contains(html, renderer.EscapeHTML(raw)) {
			t.Error(html)
		}
	}
	image := ast.NewImageElement(pos, "a.png", raw)
	if html := renderer.RenderElementToHTML(image, nil, &renderer.RenderContext{LiteralCode: true}); !strings.Contains(html, `alt="a # ©"`) {
		t.Error(html)
	}
}

// Las presentaciones se dibujan como siempre.
func TestPresentationInlineIsUnchanged(t *testing.T) {
	text := "a <!-- b --> c<br>d https://a.mx <https://b.mx> [x][1] [1] &copy; \\# [p*](u) y [q*](v)"
	want := "a &lt;!-- b --&gt; c&lt;br&gt;d https://a.mx &lt;https://b.mx&gt; [x][1] [1] &amp;copy; \\# [p<em>](u) y [q</em>](v)"
	if got := renderer.ProcessTextWithVariablesAndMarkdownSecure(text, nil); got != want {
		t.Errorf("da %s", got)
	}
	doc, _ := parser.New(util.NewNoop()).Parse("---\ntitle: T\n---\n\n# S\n\n"+text+"\n\n[1]: u\n", "x.slidelang")
	renderer.PopulateInlineHTML(doc, nil)
	var out []string
	for _, block := range doc.ContentBlocks {
		for _, el := range block.Elements {
			if e, ok := el.(*ast.TextElement); ok {
				out = append(out, e.ContentHTML)
			}
		}
	}
	if got := strings.Join(out, "|"); !strings.Contains(got, want) || !strings.Contains(got, "[1]: u") {
		t.Errorf("la presentación da %s", got)
	}
}

// Con cualquier mezcla de sintaxis las etiquetas del HTML quedan anidadas, son
// las de siempre y no traen un destino prohibido.
func TestDocumentInlineIsWellFormed(t *testing.T) {
	pieces := []string{"*", "**", "_", "~~", "==", "`", "``", "[", "]", "(", ")", "![", "](u)", "](javascript:x)", "](<a b> \"t\")", "][r]", "[r]", "[]", "{.x}", "{lang=es}",
		"<br>", "<!--", "-->", "<a href=x>", "<script>", "https://a.mx/x", "www.a.mx", "<https://a.mx>", "<a@a.mx>", "<javascript:x>", "&lt;", "&#60;", "&#xE000;", "&copy;", "\\", "\\\n",
		"\\[ ", " = \\alpha", " \\]", "\n", " ", " ", "a", "b", "\"", "'", "<zda0]/>", "<zdc0/>", "<zdl0]/>", "&#42;", "{{v}}", "[^1]"}
	allowed := regexp.MustCompile(`^(?:/?(?:p|em|strong|del|code|mark|a|kbd|span|li|ul|section|ol|sup)|br|img)$`)
	tag := regexp.MustCompile(`<(/?[a-z0-9]*)((?:\s+[a-z-]+="[^"<>]*")*)>`)
	pos := diagnostics.NewPosition(1, 1)
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 20000; n++ {
		var b strings.Builder
		for i := r.Intn(14); i >= 0; i-- {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		doc := ast.NewAST(pos)
		doc.FrontMatter = ast.NewFrontMatterNode(pos)
		doc.FrontMatter.Variables = map[string]interface{}{"v": pieces[r.Intn(len(pieces))]}
		block := ast.NewContentBlock(pos, "content")
		block.Elements = []ast.Element{ast.NewTextElement(pos, "[r]: https://r.mx"), ast.NewTextElement(pos, b.String())}
		doc.ContentBlocks = []ast.ContentBlock{*block}
		renderer.PopulateInlineHTMLWithOptions(doc, doc.FrontMatter.BuildVariables(), renderer.InlineHTMLOptions{LiteralCode: true})
		html := block.Elements[1].(*ast.TextElement).ContentHTML
		var open []string
		for _, m := range tag.FindAllStringSubmatch(html, -1) {
			if !allowed.MatchString(m[1]) || strings.Contains(m[2], `="javascript:`) {
				t.Fatalf("%q da %s", b.String(), html)
			}
			switch {
			case m[1] == "br" || m[1] == "img":
			case m[1][0] != '/':
				open = append(open, m[1])
			case len(open) == 0 || open[len(open)-1] != m[1][1:]:
				t.Fatalf("%q da etiquetas cruzadas: %s", b.String(), html)
			default:
				open = open[:len(open)-1]
			}
		}
		if rest := tag.ReplaceAllString(html, ""); len(open) > 0 || strings.ContainsAny(rest, "<>") || strings.Count(html, "<a ") > 0 && nestedLink.MatchString(html) {
			t.Fatalf("%q da %s", b.String(), html)
		}
	}
}

var nestedLink = regexp.MustCompile(`<a [^>]*>(?:[^<]|<[^/a]|<a[^ ]|</[^a])*<a `)
