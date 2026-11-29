// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

// Issue #194: PPTX recibe una línea de texto, no HTML. Un encabezado de
// subsección llega con el <hN> en Content, así que hay que des-renderizarlo
// — si no, la diapositiva mostraría el markup literal. Se reconstruye el
// Markdown inline del texto, sin los `#` del nivel, que el HTML no escribe.
func TestPPTXTextContent(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)

	for _, tc := range []struct {
		name    string
		el      *ast.TextElement
		want    string
		heading bool
	}{
		{
			name: "texto normal pasa tal cual",
			el:   ast.NewTextElement(pos, "Un párrafo."),
			want: "Un párrafo.",
		},
		{
			name:    "heading nivel 3",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="foo">Foo</h3>`),
			want:    "Foo",
			heading: true,
		},
		{
			name:    "heading nivel 6",
			el:      ast.NewRawHTMLTextElement(pos, `<h6 id="x">Seis</h6>`),
			want:    "Seis",
			heading: true,
		},
		{
			name:    "negrita vuelve a su Markdown",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x"><strong>Important</strong> result`+"</h3>"),
			want:    "**Important** result",
			heading: true,
		},
		{
			name:    "cursiva",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x">un <em>detalle</em></h3>`),
			want:    "un *detalle*",
			heading: true,
		},
		{
			name:    "código inline",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x">usa <code>go build</code></h3>`),
			want:    "usa `go build`",
			heading: true,
		},
		{
			name:    "tachado y resaltado",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x"><del>viejo</del> y <mark>nuevo</mark></h3>`),
			want:    "~~viejo~~ y ==nuevo==",
			heading: true,
		},
		{
			name:    "enlace",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x">ver <a href="https://x.com">esto</a></h3>`),
			want:    "ver [esto](https://x.com)",
			heading: true,
		},
		{
			name:    "span de idioma vuelve a su sintaxis",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x">dice <span lang="fr">bonjour</span></h3>`),
			want:    "dice [bonjour]{lang=fr}",
			heading: true,
		},
		{
			name:    "una tag tecleada por el autor sigue escapada y no se reinterpreta",
			el:      ast.NewRawHTMLTextElement(pos, `<h3 id="x">usar &lt;strong&gt; a mano</h3>`),
			want:    "usar <strong> a mano",
			heading: true,
		},
		{
			name:    "entidades HTML se decodifican",
			el:      ast.NewRawHTMLTextElement(pos, `<h4 id="x">A &amp; B</h4>`),
			want:    "A & B",
			heading: true,
		},
		{
			name: "RawHTML que no es heading sale sin markup",
			el:   ast.NewRawHTMLTextElement(pos, `<div>Suelto</div>`),
			want: "Suelto",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, heading := pptxTextContent(tc.el)
			if got != tc.want || heading != tc.heading {
				t.Errorf("pptxTextContent() = %q, %v; se esperaba %q, %v", got, heading, tc.want, tc.heading)
			}
		})
	}
}

// Un encabezado `###` cuyo texto trae una entidad escrita a mano
// (`&lt;br&gt;`, que el HTML guarda como `&amp;lt;br&amp;gt;`) llega al PPTX
// como ese texto, no como `<br>`: las entidades se deshacen una sola vez.
func TestPPTXTextContent_DecodesEntitiesOnce(t *testing.T) {
	el := ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), `<h3 id="x">usa &amp;lt;br&amp;gt; y &amp;quot;</h3>`)
	const want = "usa &lt;br&gt; y &quot;"
	if got, _ := pptxTextContent(el); got != want {
		t.Errorf("pptxTextContent = %q, want %q", got, want)
	}
}

// Un `*` literal de un encabezado (escrito `\*` en la fuente) vuelve a la
// fuente escapado: si no, pptxApplyInline lo leería como cursiva y el PPTX
// diría algo distinto del HTML.
func TestPPTXTextContent_KeepsLiteralDelimitersLiteral(t *testing.T) {
	el := ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), `<h3 id="x">Sub *h* <strong>b</strong> a==b <code>c*d</code></h3>`)
	got, _ := pptxTextContent(el)
	if want := "Sub \\*h\\* **b** a\\=\\=b `c*d`"; got != want {
		t.Errorf("pptxTextContent = %q, want %q", got, want)
	}
	for _, seg := range pptxSplitInline(got) {
		if seg.italic {
			t.Errorf("literal asterisks became italic: %+v", pptxSplitInline(got))
		}
	}
}

// Un subíndice o superíndice de un encabezado vuelve a su token y sale con su
// marca, como en la prosa, y un code span con backticks adentro vuelve a la
// fuente con una racha más larga, así que dice lo mismo que el <code>.
func TestPPTXTextContent_SubSupAndCodeWithBackticks(t *testing.T) {
	for _, tc := range []struct{ html, want string }{
		{`<h3 id="x">H<sub>2</sub>O y 10<sup>6</sup></h3>`, "H_2O y 10^6"},
		{"<h3 id=\"x\">usa <code>`c`</code> y <code>a``b</code></h3>", "usa `c` y a``b"},
		// Un backtick literal del encabezado no se empareja con el del code
		// span vuelto a la fuente.
		{"<h3 id=\"x\">Literal ` y <code>c</code></h3>", "Literal ` y c"},
	} {
		text, _ := pptxTextContent(ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), tc.html))
		var got string
		for _, seg := range pptxSplitInline(text) {
			got += seg.text
		}
		if got != tc.want {
			t.Errorf("%s: %q (source %q), want %q", tc.html, got, text, tc.want)
		}
	}
}

// Dos negritas pegadas dentro de una cursiva (`c****a****b***`) se leen como
// en el HTML: "ab" en negritas y cursiva.
func TestPPTXTextContent_AdjacentBold(t *testing.T) {
	el := ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), `<h3 id="x">c*<em><strong>a</strong><strong>b</strong></em></h3>`)
	text, _ := pptxTextContent(el)
	got := pptxSplitInline(text)
	if len(got) != 2 || got[0].text != "c*" || got[0].bold || got[1].text != "ab" || !got[1].bold || !got[1].italic {
		t.Errorf("%q: %+v", text, got)
	}
}
