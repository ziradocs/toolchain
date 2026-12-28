// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

var kindNames = map[TokenKind]string{Code: "code", Comment: "comment", Break: "break", Autolink: "link", Escape: "escape", Entity: "entity", Destination: "dest"}

func tokens(text string, kind Kind) string {
	var out []string
	for _, tok := range Scan(text, kind) {
		s := kindNames[tok.Kind] + " " + text[tok.Start:tok.End]
		if tok.Kind == Autolink {
			s = "link " + tok.URL
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

func TestScan(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a `b <!-- c -->` <!-- d --> e<BR />", "code `b <!-- c -->` | comment <!-- d --> | break <BR />"},
		{"a <!-- b\nc --> d <!--> e <!---> <!--", "comment <!-- b\nc --> | comment <!--> | comment <!--->"},
		{"a\\\nb\\\\\nc\\", "break \\\n | escape \\\\"},
		{"```\n<!-- a --> &amp;\n```\n&amp;", "entity &amp;"},
		{"`a\nb` &lt;", "entity &lt;"},
		{"\\` &copy; ` \\&copy; &region= &nada;", "escape \\` | entity &copy; | escape \\&"},
		{"\\% $$a\\%\\*\\\\$$ \\% \\(x\\,y\\) \\, $$ \\% \\( \\)", "escape \\% | escape \\* | escape \\% | escape \\, | escape \\%"},
		{"[a \\] b](u \"t\") (c)", "escape \\] | dest (u \"t\")"},
		{"a](u)", ""},

		{"https://a.mx/b, http://b.mx.", "link https://a.mx/b | link http://b.mx"},
		{"(https://a.mx/(b)) https://a.mx/b_(c)", "link https://a.mx/(b) | link https://a.mx/b_(c)"},
		{"https://a.mx/?a=b&copy; https://a.mx/?a&b;", "link https://a.mx/?a=b | entity &copy; | link https://a.mx/?a"},
		{"https://a.mx/<b https://a.mx/b\"c' «www.a.mx»", "link https://a.mx/ | link https://a.mx/b\"c | link http://www.a.mx"},
		{"xhttps://a.mx xwww.a.mx ftp://a.mx https:// http://. www. www.a", "link http://www.a"},
		{"https://a_b.mx https://a-b.mx https://localhost:80/x", "link https://a-b.mx | link https://localhost:80/x"},
		{"https://a.mx[^1] [https://a.mx] ==https://a.mx==", "link https://a.mx | link https://a.mx | link https://a.mx"},
		{"https://ñandú.mx/año", "link https://ñandú.mx/año"},
		{"<https://a.mx/x y> <https://a.mx/`> <a.b@c-d.mx> <mailto:a@b.mx> <a@b>", "link https://a.mx/x | link https://a.mx/` | link mailto:a.b@c-d.mx | link mailto:a@b.mx | link mailto:a@b"},
		{"<javascript:a> <data:x,y> <a href=\"https://a.mx\"> <x>", ""},
	} {
		if got := tokens(c.in, Lines); got != c.want {
			t.Errorf("%q\n da %s\nquería %s", c.in, got, c.want)
		}
	}
	if got := tokens("- a `b\n  c` d", Prose); got != "code `b\n  c`" {
		t.Errorf("un code span sigue en la continuación de un elemento: %s", got)
	}
}

func TestStripComments(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a <!-- c --> b", "a b"},
		{"a<!-- c -->b", "ab"},
		{"a <!-- c --><!-- d --> <!-- e --> b", "a b"},
		{"<!-- c --> a <!-- d -->", "a"},
		{"<!-- c -->", ""},
		{"a\n<!-- c\n\nd -->\nb", "a\nb"},
		{"a\n<!-- c -->", "a"},
		{"a\\\n<!-- c -->\nb", "a\\\nb"},
		{"a\\\n<!-- c -->", "a"},
		{"`<!-- c -->` <!-- d", "`<!-- c -->` <!-- d"},
	} {
		if got := StripComments(c.in, Lines); got != c.want {
			t.Errorf("%q da %q, quería %q", c.in, got, c.want)
		}
	}
}

func TestPlain(t *testing.T) {
	if got := Plain("a <!-- b --> `c`<br>&copy; \\# **d** [e](f) www.g.mx"); got != "a `c` © # **d** [e](f) www.g.mx" {
		t.Errorf("da %q", got)
	}
}

func TestDefinesLink(t *testing.T) {
	for line, want := range map[string]bool{
		"[a]: b":               true,
		" [a b]:  <c d> \"e\"": true,
		"[a]:b":                true,
		"[//]: # (comentario)": true,
		"[a]: b <!-- c -->":    true,
		`[a\]b]: c`:            true,
		"[a]:":                 false,
		"[ ]: b":               false,
		"[a]: b c":             false,
		"[a]: (b":              false,
		"[a]: b) c":            false,
		"[^a]: b":              false,
		"[a[b]]: c":            false,
		"a [b]: c":             false,
		"[a] : b":              false,
	} {
		if got := DefinesLink(line); got != want {
			t.Errorf("%q da %v", line, got)
		}
	}
}

func testDocument(elements ...ast.Element) *ast.AST {
	pos := diagnostics.NewPosition(1, 1)
	doc := ast.NewAST(pos)
	block := ast.NewContentBlock(pos, "content")
	block.Elements = elements
	doc.ContentBlocks = []ast.ContentBlock{*block}
	return doc
}

func text(content string) *ast.TextElement {
	return ast.NewTextElement(diagnostics.NewPosition(1, 1), content)
}

func TestDocumentSource(t *testing.T) {
	d := Read(testDocument(text("[1]: //a.mx \"T\"\n[La  Guía]: </b c>\n[1]: otra"), text("[no]: es\nuna definición")))
	for _, c := range []struct{ in, want string }{
		{"[x][1], [la guía][] y [LA GUÍA]", `[x](//a.mx "T"), [la guía](</b c>) y [LA GUÍA](</b c>)`},
		{"![x][1] [![x][1]][1]", `![x](//a.mx "T") [![x](//a.mx "T")](//a.mx "T")`},
		{"[x] [x][y] [1][y] [no] [^1] [1]{.kbd} [1](u)", "[x] [x][y] [1][y] [no] [^1] [1]{.kbd} [1](u)"},
		{"`[1]` \\[1] <!-- [1] --> [a `]`][1]", "`[1]` \\[1] [a `]`](//a.mx \"T\")"},
		{"[a [1] b][1]", `[a [1](//a.mx "T") b][1](//a.mx "T")`},
		{"[a\n1]", "[a\n1]"},
	} {
		if got := d.Source(c.in, Lines); got != c.want {
			t.Errorf("%q\n da %s\nquería %s", c.in, got, c.want)
		}
	}
	if got := (*Document)(nil).Source("[1] <!-- a -->b", Line); got != "[1] b" {
		t.Errorf("sin documento da %q", got)
	}
}

func TestDefinitionText(t *testing.T) {
	doc := testDocument(
		text("[Nota]: importante"),
		text("[TODO]: revisar.\n[1]: https://a.mx\n[Cliente]: ACME (México) <!-- x -->"),
		text("[usada]: palabra"), text("[1]: otra"), text("[Nota]: dos"),
		text("[//]: # (comentario)\n[a]: <https://b.mx/c d>\n[c]: d.png\n[e]: /f/g\n[h]: ../i\n[j]: mailto:k\n[l]: .\n[v]: <>"),
		text("[m]: javascript:x\n[Fecha]: 01/02/2026\n[Total]: $1,200.50\n[Correo]: ana@ejemplo.com\n[Sitio]: www.ejemplo.com\n[Cliente b]: N/A\n[Ticket]: #1234\n[Nombre]: <nombre del cliente>"),
		text("[TODO]: pedir la cotización al proveedor"),
		text("Ver [la palabra][usada], [1] y [nota al pie]."),
		text("no: es"),
	)
	want := []string{"[Nota]: importante", "[TODO]: revisar.\n[Cliente]: ACME (México)", "", "", "[Nota]: dos", "[c]: d.png\n[l]: .",
		"[m]: javascript:x\n[Fecha]: 01/02/2026\n[Total]: $1,200.50\n[Correo]: ana@ejemplo.com\n[Cliente b]: N/A\n[Ticket]: #1234\n[Nombre]: <nombre del cliente>"}
	d := Read(doc)
	for i, el := range doc.ContentBlocks[0].Elements {
		got, ok := d.DefinitionText(el)
		if ok != (i < len(want)) || ok && got != want[i] {
			t.Errorf("%d: %q %v", i, got, ok)
		}
	}
	if got := d.Source("[Nota] [usada] [l]", Line); got != "[Nota] [usada](palabra) [l]" {
		t.Errorf("da %s", got)
	}
	var drawn []string
	for _, el := range d.Body(doc, nil).ContentBlocks[0].Elements {
		drawn = append(drawn, el.(*ast.TextElement).Content)
	}
	if got := strings.Join(drawn, "|"); got != strings.Join([]string{want[0], want[1], want[4], want[5], want[6], "[TODO]: pedir la cotización al proveedor", "Ver [la palabra](palabra), [1](https://a.mx) y [nota al pie].", "no: es"}, "|") {
		t.Errorf("Body da %s", got)
	}
	if got, ok := (*Document)(nil).DefinitionText(doc.ContentBlocks[0].Elements[1]); !ok || got != want[1] {
		t.Errorf("sin documento da %q", got)
	}
}

func TestDocumentBody(t *testing.T) {
	pos := diagnostics.NewPosition(1, 1)
	list := ast.NewPointsElement(pos)
	list.Items = []ast.PointItem{{Content: "<!-- a -->"}, {Content: "[r]"}, {Content: "<!-- a -->", SubPoints: []ast.PointItem{{Content: "b"}}}}
	block := ast.NewSpecialBlockElement(pos, "note", "")
	block.Elements = []ast.Element{text("<!-- a -->"), text("[r]: v")}
	empty := text("")
	doc := testDocument(text("[r]: /u"), text("<!-- a -->"), list, block, empty, ast.NewHeadingElement(pos, 2, "[r] <!-- a -->", "r"))
	out := Read(doc).Body(doc, func(int, string, string) string { return "" })

	elements := out.ContentBlocks[0].Elements
	if len(elements) != 4 {
		t.Fatalf("quedan %d elementos", len(elements))
	}
	items := elements[0].(*ast.PointsElement).Items
	if len(items) != 2 || items[0].Content != "[r](/u)" || items[1].Content != "" || len(items[1].SubPoints) != 1 {
		t.Errorf("elementos de la lista: %+v", items)
	}
	// Dentro de un bloque `[r]: v` es texto, con su propia liga.
	if nested := elements[1].(*ast.SpecialBlockElement).Elements; len(nested) != 1 || nested[0].(*ast.TextElement).Content != "[r](/u): v" {
		t.Errorf("elementos del bloque: %+v", nested)
	}
	if h := elements[3].(*ast.HeadingElement); h.Text != "[r](/u)" || h.Anchor != "r" {
		t.Errorf("encabezado: %+v", h)
	}
	if len(doc.ContentBlocks[0].Elements) != 6 || len(list.Items) != 3 || list.Items[1].Content != "[r]" || len(block.Elements) != 2 {
		t.Error("Body cambió el documento")
	}
}

// heading se llama una vez por cada encabezado ya en HTML cuya fuente cambió.
func TestBodyHeading(t *testing.T) {
	h := func(source string) *ast.TextElement {
		el := ast.NewRawHTMLTextElement(diagnostics.NewPosition(1, 1), "<h3>"+source+"</h3>")
		el.Level, el.HeadingSource, el.HeadingAnchor, el.HeadingContent = 3, source, "id", el.Content
		return el
	}
	doc := testDocument(h("a"), h("b <!-- c -->"))
	var calls []string
	out := Read(doc).Body(doc, func(level int, text, anchor string) string {
		calls = append(calls, fmt.Sprintf("%d %s %s", level, text, anchor))
		return "nuevo"
	})
	if len(calls) != 1 || calls[0] != "3 b id" {
		t.Errorf("llamadas: %q", calls)
	}
	if els := out.ContentBlocks[0].Elements; els[0].(*ast.TextElement).Content != "<h3>a</h3>" || els[1].(*ast.TextElement).Content != "nuevo" {
		t.Error("contenido de los encabezados")
	}
	el := Read(doc).Body(doc, nil).ContentBlocks[0].Elements[1].(*ast.TextElement)
	if el.HeadingSource != "b" || el.Content != "<h3>b <!-- c --></h3>" {
		t.Errorf("sin heading: %q %q", el.HeadingSource, el.Content)
	}
}

// Los tokens van en orden, sin encimarse, y quitar los comentarios no deja
// ninguno.
func TestScanRandom(t *testing.T) {
	pieces := []string{"`", "``", "```", "\n", "\n", "<!--", "-->", "\\", "\\\n", "[", "](", ")", "](a)", "<br>", "<", ">", "&amp;", "&", ";", "https://a.mx", "www.a.mx", "<a@b.mx>", "- ", "  ", "a", " ", "\"", "~~~"}
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 50000; n++ {
		var b strings.Builder
		for i := r.Intn(16); i >= 0; i-- {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		for _, kind := range []Kind{Lines, Line, Prose} {
			last := 0
			for _, tok := range Scan(b.String(), kind) {
				if tok.Start < last || tok.End <= tok.Start || tok.End > b.Len() {
					t.Fatalf("%q (%v): %+v", b.String(), kind, tok)
				}
				last = tok.End
			}
			_ = fmt.Sprint(StripComments(b.String(), kind), Plain(b.String()))
		}
	}
}
