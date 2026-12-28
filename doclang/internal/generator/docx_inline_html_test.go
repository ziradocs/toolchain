// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"html"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	markdown "go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/renderer"
)

// El formato en línea del DOCX se compara con el del HTML de un documento: los
// dos se reducen a la misma secuencia de tramos y tiene que ser la misma. Las
// diferencias que quedan a propósito:
//
//   - Una clase de span que el HTML no conoce ([x]{.nada}) pierde su sintaxis
//     en el DOCX y se queda en el HTML; {.code} además va en la fuente de
//     código. La prueba solo usa clases que los dos conocen.
//   - Un <mark> con clase ([x]{.danger}) no se resalta en el DOCX.
//   - Una imagen con el destino bloqueado se lleva sus atributos.
//   - En una cita, un énfasis que sigue en la otra línea: el HTML lee cada
//     línea por separado (TestDOCXInlineQuotes).
//   - Una liga suelta con una entidad, en la etiqueta de otra liga, no lleva
//     los formatos que le tocan adentro.
//   - Un renglón que empieza con una cerca de código después de un salto: en el
//     HTML es una cerca. Y el espacio duro que sigue a un salto, que el HTML
//     recorta.

// docxInlineKnownDifference reconoce tres de esas en las líneas generadas.
var docxInlineKnownDifference = regexp.MustCompile(
	`\]\(javascript:[^)]*\)\{width=30%\}|https://x\.com/\S*&|\\\n(<!-- \*c\* -->|\s)*(\x{a0}|` + "```)")

// inlineSpan es un tramo de texto con su formato.
type inlineSpan struct {
	text                                  string
	bold, italic, strike, code, underline bool
	mark                                  bool
	lang, dest                            string
}

func (s inlineSpan) String() string {
	out := fmt.Sprintf("%q", s.text)
	for _, f := range []struct {
		on   bool
		name string
	}{{s.bold, "+b"}, {s.italic, "+i"}, {s.strike, "+s"}, {s.code, "+code"}, {s.underline, "+u"}, {s.mark, "+m"}, {s.lang != "", "+" + s.lang}, {s.dest != "", "→" + s.dest}} {
		if f.on {
			out += f.name
		}
	}
	return out
}

// trimInlineSpans quita el espacio de las orillas, que en un párrafo no se ve.
func trimInlineSpans(spans []inlineSpan) []inlineSpan {
	for len(spans) > 0 {
		s := &spans[0]
		if s.text = strings.TrimLeftFunc(s.text, unicode.IsSpace); s.text != "" {
			break
		}
		spans = spans[1:]
	}
	for len(spans) > 0 {
		s := &spans[len(spans)-1]
		if s.text = strings.TrimRightFunc(s.text, unicode.IsSpace); s.text != "" {
			break
		}
		spans = spans[:len(spans)-1]
	}
	return spans
}

// appendInlineSpan agrega s, junto con el tramo anterior si llevan el mismo
// formato: cuántas runs usa el DOCX no se compara.
func appendInlineSpan(spans []inlineSpan, s inlineSpan) []inlineSpan {
	if s.text == "" {
		return spans
	}
	if n := len(spans); n > 0 {
		last := spans[n-1]
		last.text = s.text
		if last == s {
			spans[n-1].text += s.text
			return spans
		}
	}
	return append(spans, s)
}

var (
	inlineTagRe  = regexp.MustCompile(`<(/?)([a-z0-9]+)([^>]*)>`)
	inlineAttrRe = regexp.MustCompile(`\b(href|alt|lang|class)="([^"]*)"`)
)

// documentInlineHTML es el HTML que core le da a source en un documento.
func documentInlineHTML(source string) string { return variablesInlineHTML(source, nil) }

// variablesInlineHTML es documentInlineHTML con las {{variables}} vars.
func variablesInlineHTML(source string, vars map[string]interface{}) string {
	cell := ast.NewTableElement(diagnostics.NewPosition(1, 1))
	cell.Headers = []string{source}
	doc := newTestAST()
	doc.ContentBlocks[0].Elements = []ast.Element{cell}
	renderer.PopulateInlineHTMLWithOptions(doc, vars, renderer.InlineHTMLOptions{LiteralCode: true})
	return cell.HeadersHTML[0]
}

// htmlSpans son los tramos de out. ok es false si sus etiquetas no están bien
// anidadas.
func htmlSpans(out string) (spans []inlineSpan, ok bool) {
	type open struct {
		name string
		span inlineSpan
	}
	stack := []open{{}}
	emit := func(text string) {
		s := stack[len(stack)-1].span
		s.text = html.UnescapeString(text)
		spans = appendInlineSpan(spans, s)
	}
	pos := 0
	for _, m := range inlineTagRe.FindAllStringSubmatchIndex(out, -1) {
		emit(out[pos:m[0]])
		pos = m[1]
		attrs := map[string]string{}
		for _, a := range inlineAttrRe.FindAllStringSubmatch(out[m[6]:m[7]], -1) {
			attrs[a[1]] = html.UnescapeString(a[2])
		}
		name := out[m[4]:m[5]]
		switch {
		case name == "img":
			emit(html.EscapeString(attrs["alt"]))
			continue
		case name == "br":
			emit("\n")
			continue
		case m[2] != m[3]:
			if len(stack) == 1 || stack[len(stack)-1].name != name {
				return nil, false
			}
			stack = stack[:len(stack)-1]
			continue
		}
		next := open{name: name, span: stack[len(stack)-1].span}
		switch name {
		case "strong":
			next.span.bold = true
		case "em":
			next.span.italic = true
		case "del":
			next.span.strike = true
		case "code", "kbd":
			next.span.code = true
		case "u":
			next.span.underline = true
		case "a":
			next.span.underline, next.span.dest = true, attrs["href"]
		case "mark":
			next.span.mark = next.span.mark || attrs["class"] == ""
		}
		if attrs["lang"] != "" {
			next.span.lang = attrs["lang"]
		}
		stack = append(stack, next)
	}
	emit(out[pos:])
	return spans, len(stack) == 1
}

// wantInlineSpans son los tramos que debe llevar el DOCX: los del HTML de line.
func wantInlineSpans(line string) (spans []inlineSpan, ok bool) {
	spans, ok = htmlSpans(documentInlineHTML(line))
	for i := range spans {
		// Un destino relativo no sale como hipervínculo (docxURLScheme).
		if dest := &spans[i].dest; docxURLScheme.MatchString(*dest) {
			*dest = strings.ReplaceAll(*dest, `"`, "%22")
		} else {
			*dest = ""
		}
	}
	return spans, ok
}

// docxInlineSpans son los tramos de las runs de p.
func docxInlineSpans(g *DOCXGenerator, runs []domain.Run) []inlineSpan {
	var spans []inlineSpan
	for _, r := range runs {
		s := inlineSpan{
			text: r.Text(), bold: r.Bold(), italic: r.Italic(), strike: r.Strike(),
			code: r.Font().Name == g.style.CodeFontFamily, underline: r.Underline() != domain.UnderlineNone,
			mark: r.Highlight() != domain.HighlightNone,
		}
		if l := r.Language(); l != nil {
			s.lang = l.Val
		}
		for _, f := range r.Fields() {
			if p, ok := f.(interface {
				GetProperty(string) (string, bool)
			}); ok && f.Type() == domain.FieldTypeHyperlink {
				s.dest, _ = p.GetProperty("url")
			}
		}
		if len(r.Breaks()) > 0 {
			s.text += "\n"
		}
		spans = appendInlineSpan(spans, s)
	}
	return spans
}

// inlineTestGenerator escribe líneas sueltas en un documento.
type inlineTestGenerator struct {
	*DOCXGenerator
	doc domain.Document
}

func newInlineTestGenerator(t testing.TB) inlineTestGenerator {
	g := NewDOCXGenerator(newTestLogger(), t.TempDir())
	g.style = GetStyleForTheme("professional", newTestLogger())
	return inlineTestGenerator{g, docx.NewDocument()}
}

func renderInlineSpans(t testing.TB, g inlineTestGenerator, line string) []inlineSpan {
	t.Helper()
	p, err := g.doc.AddParagraph()
	if err != nil {
		t.Fatal(err)
	}
	// Los comentarios los quita antes inline.Document.Body.
	var links *markdown.Document
	if err := g.renderInlineMarkdown(p, links.Source(line, markdown.Lines)); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	return docxInlineSpans(g.DOCXGenerator, p.Runs())
}

var docxInlineHTMLCases = []string{
	// Lo que un documento lee además de una presentación.
	"uno<br>**dos<br/>tres** `<br>`",
	"uno\\\n**dos\\\ntres** `a\\\nb`",
	"a <!-- *x* --> **b <!-- ** --> c** `<!-- d -->`",
	"&copy; &amp;copy; &lt;b&gt; &#42;x&#42; `&copy;`",
	`\_a\_ \` + "`" + `x\` + "`" + ` \!x \<b> \&amp; \\*x*`,
	"https://example.com/a_b*c, (www.example.com/x) **https://example.com/z**",
	"<https://example.com/*a*> y <hola@example.com>",
	"[ver https://example.com/a aquí](https://example.com/b)",
	"[ver <https://example.com/a> aquí](https://example.com/b)",
	"==a **b** [c](https://example.com) `d`== y ==[e](https://example.com)==",
	"[a [b] c](https://example.com/1) y [sin [cerrar](https://example.com/2)",
	"[a](https://example.com/`b`) y [c](https://example.com/`d` \"`e`\")",
	// Negrita y cursiva combinadas.
	"*Nota: el **viejo** plan ya no aplica*. Ver **anexo**.",
	"**Nota: el *viejo* plan** y **otra cosa**",
	"***ambos***",
	"a ***ambos*** b",
	"**a *b* c**",
	"**a *b***",
	"***a* b**",
	"***a** b*",
	"*a **b***",
	"**a *b* c *d***",
	"****cuatro****",
	"***a*** y ***b***",
	"***a***b***c***",
	"**a*b**",
	"*a**b*",
	"**x ***a*** y**",
	"*a* b* **c** *d",
	"**a** b** c",
	// El guion bajo no es delimitador en este dialecto.
	"**_x_** y _**x**_ y *_x_* y __x__ y ___x___",
	"snake_case_name, 2*3*4, 2**3**4, a*b*c, **a**b, a**b**",
	// Sin pareja y escapados.
	"**sin cerrar y *una* bien",
	"*sin **cerrar*",
	`\*a\* \**b*\* **a \* b** *a \*\* b* \\**c**`,
	"* a * ** b ** *** c ***",
	"*\u00a0a* **\u3000b** *\u200bc*",
	// Código.
	"**usa `**kwargs`** y *`*.log`*",
	"`**a**` **`b`** *a `*` b*",
	"**a ` b** ` c",
	"***`c`***",
	"~~Usa `**kwargs`~~ y **lee esto**",
	// Etiqueta de una liga.
	"[**Neg**](https://x.com)",
	"[`x`](https://x.com)",
	"[*cur*](https://x.com)",
	"[a `](x)` b](https://x.com)",
	"[***n** c*](https://x.com)",
	"[a **b `c` *d*** e](https://x.com) f",
	"[**a `b`**](https://x.com)",
	"[[k]{.kbd}](https://x.com) [a [b]{.underline} c](https://x.com)",
	"[See [important]{.danger}](https://x.com)",
	"[[bonjour]{lang=fr} **b**](https://x.com)",
	"[**[k]{.kbd}** [*o*]{lang=en}](https://x.com)",
	"[![**a** `b`](https://x.com/i.png) c](https://x.com)",
	"[**![a](https://x.com/i.png)**](https://x.com)",
	"[a ![b](https://x.com/i.png){width=30%} **c**](https://x.com)",
	"[**a**](javascript:alert(1)) [`b` ~~c~~](javascript:x) [*c*]( )",
	"[a **b](https://x.com) c**",
	"**a [b** c](https://x.com)",
	"[a [b](https://x.com) **c**](https://y.com)",
	"[a](https://x.com/*b*c) **[d](https://x.com/**e**)**",
	`[**a**](https://x.com "un *gran* gato")`,
	// Liga adentro de un énfasis.
	"**[x](https://x.com)** *[x](https://x.com)* ***[x](https://x.com)***",
	"*ver [la **guía** `x`](https://x.com) hoy*",
	"**[`código`](https://x.com) y [*b*](https://y.com)**",
	// Tachado y resaltado.
	"~~a **b *c* d** e~~ y **a ~~b *c*~~**",
	"***~~x~~*** ~~***x***~~ *~~**x**~~*",
	"~~[**a** b](https://x.com)~~ [~~**a** b~~](https://x.com) **[~~a~~](https://x.com)**",
	"~~a ==b~~ c== d",
	"==a ~~b== c~~ d",
	"==a **b== c** ==**d**== **==e==** *a ==b* c==",
	"==[a ==b](https://x.com) c",
	// Spans con atributos.
	"**[Ctrl]{.kbd}** [**Ctrl**]{.kbd} ***[Ctrl]{.kbd}*** [***Ctrl***]{.kbd}",
	"**[a**]{.kbd} [a **b]{.underline} c**",
	"[*a `b`* **c**]{.underline} [[x]{.kbd} y]{lang=fr}",
	"[**a**]{lang=x} **[a]{lang=x}** [a]{lang=x}",
	"[bon **jour**]{lang=fr} **[bon *jour*]{lang=fr}**",
	"[ver [a](https://x.com)]{.info}",
	// Imágenes.
	"**![a](https://x.com/i.png)** ![*a* `b` **c**](https://x.com/i.png)",
	"![a **b](https://x.com/i.png) c**",
	"![x](&#106;avascript:a) *y* [z](javascript&colon;a) ![w *v*](javascript&colon;a)",
	"![[x](https://x.com)](https://y.com) ![x ~~y](https://x.com/i~~.png) z",
	"Ver ![~~](http://a.com/~~`) y `x",
	"![a `](http://a.com/i.png) y **c` ~~d~~ `e**",
	"[~~](~~`)`",
	"*a ` b* **x [l`](http://c.com/~~d~~e) y**",
}

func TestDOCXInlineMatchesHTML(t *testing.T) {
	g := newInlineTestGenerator(t)
	for _, line := range docxInlineHTMLCases {
		want, ok := wantInlineSpans(line)
		if got := renderInlineSpans(t, g, line); !ok || !slices.Equal(got, want) {
			t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
		}
	}
}

// Un formato no se lleva un solo borde de un link o de una imagen.
func TestDOCXInlineKeepsLinks(t *testing.T) {
	link := func(text, dest string) inlineSpan { return inlineSpan{text: text, underline: true, dest: dest} }
	for line, want := range map[string][]inlineSpan{
		"[Plan Básico*](https://x.com/b) y [Plan Pro*](https://x.com/p)": {link("Plan Básico*", "https://x.com/b"), {text: " y "}, link("Plan Pro*", "https://x.com/p")},
		"![Ventas*](https://x.com/a.png) *Cifras preliminares":           {{text: "Ventas* *Cifras preliminares"}},
		"[a*b](https://x.com) c*":                                        {link("a*b", "https://x.com"), {text: " c*"}},
		"if a==b [ver c==d](https://x.com)":                              {{text: "if a==b "}, link("ver c==d", "https://x.com")},
		"[n ~~o](https://x.com) p~~":                                     {link("n ~~o", "https://x.com"), {text: " p~~"}},
		"*ver [a*b](https://x.com) hoy*":                                 {{text: "ver ", italic: true}, {text: "a*b", italic: true, underline: true, dest: "https://x.com"}, {text: " hoy", italic: true}},
		"[*a [k*]{.kbd}](https://x.com)":                                 {{text: "a [k", italic: true, underline: true, dest: "https://x.com"}, link("]{.kbd}", "https://x.com")},
		// El destino no es texto, aunque el link dependa de un span.
		"[[k]{.kbd}](https://x.com/*a) y *b fin": {{text: "k", code: true, underline: true, dest: "https://x.com/*a"}, {text: " y *b fin"}},
		// Un destino bloqueado sigue bloqueado, y su texto se lee igual.
		"[a*](javascript:x) b*":                              {{text: "a* b*"}},
		"![a* **b**](javascript:x) c*":                       {{text: "a* "}, {text: "b", bold: true}, {text: " c*"}},
		"[![](javascript:x)](https://x.com) *a*":             {{text: "[](https://x.com) "}, {text: "a", italic: true}},
		"[![](javascript:x) b](https://x.com)":               {link(" b", "https://x.com")},
		"Consulta [tarifas*](https://x.com)\nvig. *Sin IVA.": {{text: "Consulta "}, link("tarifas*", "https://x.com"), {text: "\nvig. *Sin IVA."}},
		// El código gana sobre el link, como en CommonMark y en el HTML: el
		// "](" está adentro de un code span.
		"El [punto `a](https://x.com) y el `b`": {{text: "El [punto "}, {text: "a](https://x.com) y el ", code: true}, {text: "b`"}},
	} {
		g := newInlineTestGenerator(t)
		if got := renderInlineSpans(t, g, line); !slices.Equal(got, want) {
			t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
		}
	}
}

// Una imagen bloqueada queda registrada como no disponible, con o sin alt.
func TestDOCXInlineBlockedImageIsRecorded(t *testing.T) {
	for _, line := range []string{"![a](javascript:x)", "![](javascript:x)", "![a **b**](javascript:x)", "![a](&#106;avascript:x)", "![a](javascript&colon;x)"} {
		g := newInlineTestGenerator(t)
		renderInlineSpans(t, g, line)
		if got := g.unavailable.items; len(got) != 1 {
			t.Errorf("%q: %v", line, got)
		}
	}
}

// Los pedazos con los que se arman las líneas de la prueba generada.
var docxInlineHTMLTokens = []string{
	"*", "*", "*", "**", "**", "**", "***", "***", "~~", "~~", "`", "`", "``", "==",
	"[", "[", "](https://x.com)", "](https://x.com)", "](https://y.com/a*b_~~c)", `](https://y.com "t *t*")`, "](javascript:x)",
	"]{.kbd}", "]{.underline}", "]{.danger}", "]{lang=fr}", "]{lang=x}",
	"![", "](https://x.com/i.png)", "{width=30%}", "[k]{.kbd}", "[l](https://z.com)", "![alt](https://x.com/i.png)", "`c`", "`*`", "`](https://w.com)`",
	"a", "b", "c", "uno", "dos", "_", " ", " ", " ", " ", " ", ".", "ñ", "😀", "\u00a0", "<b>", "&", `"`, "(", ")",
	`\*`, `\~`, `\=`, `\\`, "2*3", "a_b",
	"<br>", "\\\n", "<!-- *c* -->", "&nbsp;", "&amp;", "&copy;", "&nada;", `\_`, `\[`, `\]`, "\\`", `\!`, `\.`,
	"https://x.com/a_b*c", "www.x.com", "<https://x.com/*a>", "<a@x.com>", "$$", `\(`, `\)`, "](https://x.com/`a`)", "[x [y] z", "[ ",
}

// randomInlineTokens junta pedazos al azar: casi todo son delimitadores sin
// pareja o que se cruzan.
func randomInlineTokens(r *rand.Rand) string {
	var b strings.Builder
	for n := 3 + r.Intn(16); n > 0; n-- {
		b.WriteString(docxInlineHTMLTokens[r.Intn(len(docxInlineHTMLTokens))])
	}
	return b.String()
}

// randomInlineTree arma formatos bien anidados, como los escribe una persona,
// y a veces con un delimitador suelto.
func randomInlineTree(r *rand.Rand, depth int) string {
	wraps := [][2]string{
		{"**", "**"}, {"*", "*"}, {"***", "***"}, {"~~", "~~"}, {"==", "=="}, {"[", "](https://x.com)"}, {"[", "](https://x.com)"},
		{"[", "]{.kbd}"}, {"[", "]{.underline}"}, {"[", "]{lang=fr}"}, {"![", "](https://x.com/i.png)"}, {"`", "`"},
	}
	words := []string{"uno", "dos tres", "viejo_plan", "`c*d`", "`**kwargs`", "2*3", "ñandú", "a & b", `\*`, "*", "`](https://w.com)`",
		"uno<br>dos", "uno\\\ndos", "a<!-- c -->b", "&nbsp;", "&lt;b&gt;", `\_x\_`, `\[no\]`, "https://x.com/a_b", "<a@x.com>", "$$a\\_b$$"}
	var b strings.Builder
	for n := 1 + r.Intn(3); n > 0; n-- {
		if depth == 0 || r.Intn(3) == 0 {
			b.WriteString(words[r.Intn(len(words))])
		} else {
			w := wraps[r.Intn(len(wraps))]
			b.WriteString(w[0] + randomInlineTree(r, depth-1) + w[1])
		}
		if n > 1 && r.Intn(4) > 0 {
			b.WriteString(" ")
		}
	}
	return b.String()
}

// Combinaciones generadas con semilla fija.
func TestDOCXInlineMatchesHTMLGenerated(t *testing.T) {
	for name, gen := range map[string]func(r *rand.Rand) string{
		"pedazos":  randomInlineTokens,
		"anidadas": func(r *rand.Rand) string { return randomInlineTree(r, 3) },
	} {
		t.Run(name, func(t *testing.T) {
			g := newInlineTestGenerator(t)
			r := rand.New(rand.NewSource(390))
			total, compared, nested, failed := 10000, 0, 0, 0
			for i := 0; i < total; i++ {
				// El HTML recorta la línea; el DOCX la recibe ya recortada.
				line := strings.TrimSpace(gen(r))
				if docxInlineKnownDifference.MatchString(line) {
					continue
				}
				want, ok := wantInlineSpans(line)
				if !ok {
					continue
				}
				compared++
				if slices.ContainsFunc(want, func(s inlineSpan) bool {
					return s.bold && s.italic || s.dest != "" && (s.bold || s.italic || s.code || s.strike)
				}) {
					nested++
				}
				if got := trimInlineSpans(renderInlineSpans(t, g, line)); !slices.Equal(got, trimInlineSpans(want)) {
					if failed++; failed <= 10 {
						t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
					}
				}
			}
			t.Logf("%d líneas comparadas, %d con formatos anidados, %d distintas", compared, nested, failed)
			if compared < total*6/10 || nested < total*8/100 {
				t.Errorf("de %d líneas comparó %d, %d con formatos anidados", total, compared, nested)
			}
		})
	}
}

// Bytes que no son UTF-8, controles y U+FFFF, entre marcas: ninguno se confunde
// con lo que el lector anota, y no se pierde texto.
func TestDOCXInlineInvalidBytes(t *testing.T) {
	odd := []string{
		"\xff", "\xff", "\xfe\xff", "\xff\xff\xff", "\xc3", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\x00", "\x01", "\x1b", "\x7f", "\uffff", "\ufffe", "\ufffd", "\ue000",
		"](https://x.com/\xff)", "](https://x.com/\xff\x00a)", "![x](javascript:a)", "![\xff](javascript:\xff)", "[\xff](javascript:a)", "https://x.com/\xff",
	}
	g := newInlineTestGenerator(t)
	check := func(line string) {
		defer func() {
			if e := recover(); e != nil {
				t.Errorf("%q: panic: %v", line, e)
			}
		}()
		want, ok := wantInlineSpans(line)
		if !ok || docxInlineKnownDifference.MatchString(line) {
			renderInlineSpans(t, g, line)
			return
		}
		if got := trimInlineSpans(renderInlineSpans(t, g, line)); !slices.Equal(got, trimInlineSpans(want)) {
			t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
		}
	}
	check("![x](javascript:a) [y](http://e.com/\xff)")
	check("![x](javascript:a) ab [y](http://e.com/\xff\xff\xff) **n\xff** *z*")
	r := rand.New(rand.NewSource(255))
	for i := 0; i < 10000 && !t.Failed(); i++ {
		var b strings.Builder
		for n := 2 + r.Intn(12); n > 0; n-- {
			from := docxInlineHTMLTokens
			if r.Intn(2) == 0 {
				from = odd
			}
			b.WriteString(from[r.Intn(len(from))])
		}
		check(strings.TrimSpace(b.String()))
	}
}

// El valor de una {{variable}} no forma código ni un salto con lo que lo rodea.
func TestDOCXInlineVariableValues(t *testing.T) {
	vars := map[string]interface{}{"a": "5` de pared", "b": "`npm install`", "c": "``x", "d": `C:\`, "e": "a\\`", "f": "uno\\\ndos", "g": "*g*"}
	g := newInlineTestGenerator(t)
	r := rand.New(rand.NewSource(281))
	pieces := []string{"{{a}}", "{{b}}", "{{c}}", "{{d}}", "{{e}}", "{{f}}", "{{g}}", "`", "`", "``", `\`, "`{{a}}`", "`x &amp; y`", "**", "*", " ", " ", "uno", "&copy;", "[", "](https://x.com)", "<br>"}
	for i := 0; i < 5000 && !t.Failed(); i++ {
		var b strings.Builder
		for n := 2 + r.Intn(9); n > 0; n-- {
			b.WriteString(pieces[r.Intn(len(pieces))])
		}
		line := strings.TrimSpace(b.String())
		want, ok := htmlSpans(variablesInlineHTML(line, vars))
		if !ok {
			continue
		}
		got := renderInlineSpans(t, g, docxProseVariables(line, vars, docxLayoutLines))
		if got, want := trimInlineSpans(got), trimInlineSpans(want); !slices.Equal(got, want) {
			t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
		}
	}
}

// Las marcas de un valor no salen en ninguna parte del DOCX: ni en el texto, ni
// en la dirección de una liga o de una imagen, ni en el título del documento.
func TestDOCXVariableMarksNotWritten(t *testing.T) {
	src := "---\nvariables:\n  ruta: |\n    guia\n  t: \"a`b\"\n---\n\n# Doc {{t}} {{ruta}}\n\n## Ver <https://e.com/{{ruta}}>\n\n" +
		"Uno <https://e.com/{{ruta}}> y <https://e.com/{{t}}> y [liga](https://f.com/{{t}}) y [otra](<https://g.com/{{ruta}}>).\n\n" +
		"Texto ![](foto-{{t}}.png \"{{t}}\") fin.\n\n- <https://e.com/{{t}}>\n\n" +
		"| <https://e.com/{{t}}> |\n|---|\n| [a <https://e.com/{{t}}>](https://e.com) |\n"
	dir := t.TempDir()
	writePNGs(t, dir, "foto-a`b.png")
	doc := parseDocLang(t, src)
	if got := titleText(outputTitle(doc, "")); got != "Doc a`b guia" {
		t.Errorf("título %q", got)
	}
	parts := docxXMLParts(t, doc, GeneratorOptions{AssetRoot: dir, SourceDir: dir})
	for name, content := range parts {
		for _, r := range content {
			if r >= 0xF0000 {
				t.Errorf("%s lleva la marca %U", name, r)
				break
			}
		}
	}
	if got := parts["word/document.xml"]; !strings.Contains(got, "<w:drawing>") || !strings.Contains(got, `descr="a`+"`"+`b"`) {
		t.Errorf("falta la imagen o su descripción: %s", got)
	}
	rels := parts["word/_rels/document.xml.rels"]
	for _, want := range []string{"https://e.com/guia", "https://e.com/a`b", "https://f.com/a`b", "https://g.com/guia"} {
		if !strings.Contains(rels, want) {
			t.Errorf("falta la dirección %s en %s", want, rels)
		}
	}
}

// En una cita, el énfasis puede seguir en la otra línea. El HTML lee cada línea
// por separado y lo deja literal; el DOCX siempre lo ha escrito.
func TestDOCXInlineQuotes(t *testing.T) {
	g := newInlineTestGenerator(t)
	for line, want := range map[string][]inlineSpan{
		"cita **a\nb** c":                  {{text: "cita "}, {text: "a\nb", bold: true}, {text: " c"}},
		"*d\ne* f":                         {{text: "d\ne", italic: true}, {text: " f"}},
		"***d\ne***":                       {{text: "d\ne", bold: true, italic: true}},
		"**a\nb**, **c**":                  {{text: "a\nb", bold: true}, {text: ", "}, {text: "c", bold: true}},
		"*a\nb*, *c*, *d\ne*":              {{text: "a\nb", italic: true}, {text: ", "}, {text: "c", italic: true}, {text: ", "}, {text: "d\ne", italic: true}},
		"**a *b\nc* d**":                   {{text: "a ", bold: true}, {text: "b\nc", bold: true, italic: true}, {text: " d", bold: true}},
		"**a [b*\nc](https://x.com)** *d*": {{text: "a ", bold: true}, {text: "b*\nc", bold: true, underline: true, dest: "https://x.com"}, {text: " "}, {text: "d", italic: true}},
		// Un asterisco suelto no se lleva el énfasis de la línea que sigue.
		"**a\n**b** *c*":            {{text: "**a\n"}, {text: "b", bold: true}, {text: " "}, {text: "c", italic: true}},
		"5*3 m\n*b* c":              {{text: "5*3 m\n"}, {text: "b", italic: true}, {text: " c"}},
		"Costo*\n(*b*) y **\n**c**": {{text: "Costo*\n("}, {text: "b", italic: true}, {text: ") y **\n"}, {text: "c", bold: true}},
		"*Nota\n(*b*) c":            {{text: "*Nota\n("}, {text: "b", italic: true}, {text: ") c"}},
		// Dos llamadas a nota: ninguna abre.
		"Plan A*,\nPlan B*.":   {{text: "Plan A*,\nPlan B*."}},
		"**a\n~~b** c~~ **d**": {{text: "**a\n"}, {text: "b** c", strike: true}, {text: " "}, {text: "d", bold: true}},
		// El tachado no pasa de una línea a otra.
		"~~a\nb~~ ~~c~~": {{text: "~~a\nb~~ "}, {text: "c", strike: true}},
		"~~a `b\nc` d~~": {{text: "~~a "}, {text: "b\nc", code: true}, {text: " d~~"}},
	} {
		if got := renderInlineSpans(t, g, line); !slices.Equal(got, want) {
			t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
		}
	}
}

// randomQuote arma una cita de varias líneas junto con los tramos que le
// tocan: énfasis que siguen en la otra línea, y delimitadores sueltos en las
// etiquetas y entre espacios.
func randomQuote(r *rand.Rand, depth int, in inlineSpan) (string, []inlineSpan) {
	var src strings.Builder
	var want []inlineSpan
	text := func(s, shown string, f inlineSpan) {
		src.WriteString(s)
		f.text = shown
		want = appendInlineSpan(want, f)
	}
	pick := func(of ...string) string { return of[r.Intn(len(of))] }
	word := func() string {
		w := pick("uno", "dos tres", "a_b", "ñandú", "(ver)", "a & b", "2 * 3", "x\ny", "el proveedor\ndebe")
		if in.italic && w == "2 * 3" {
			return "2" // una cursiva no lleva un asterisco suelto, tampoco en el HTML
		}
		return w
	}
	plain := func() { w := word(); text(w, w, in) }
	plain()
	for n := 1 + r.Intn(4); n > 0; n-- {
		sep := pick(" ", " ", "\n", ", ", ".\n", " (")
		text(sep, sep, in)
		kind := r.Intn(8)
		if depth == 0 && kind < 3 {
			kind += 3
		}
		f := in
		switch kind {
		case 0, 1, 2:
			mark := ""
			switch {
			case kind == 0 && !in.bold && !in.italic:
				mark, f.bold, f.italic = "***", true, true
			case kind < 2 && !in.bold:
				mark, f.bold = "**", true
			case !in.italic:
				mark, f.italic = "*", true
			}
			inner, spans := randomQuote(r, depth-1, f)
			src.WriteString(mark + inner + mark)
			for _, s := range spans {
				want = appendInlineSpan(want, s)
			}
		case 3:
			f.code = true
			c := pick("**kwargs", "*.log", "a](b)", "x*y")
			text("`"+c+"`", c, f)
		case 4, 5:
			if f.dest != "" {
				plain()
				break
			}
			f.dest, f.underline = "https://x.com/a*b", true
			l := pick("tarifas*", "**a", "c==d", "a~~", "*x", "Plan\nPro*", "uno")
			text("["+l+"](https://x.com/a*b)", l, f)
		case 6:
			a := pick("Ventas*", "**a", "alt")
			text("!["+a+"](https://x.com/*i.png)", a, f)
		default:
			plain()
		}
		sep = pick(" ", "\n", ", ")
		text(sep, sep, in)
		plain()
	}
	return src.String(), want
}

func TestDOCXInlineQuotesGenerated(t *testing.T) {
	g := newInlineTestGenerator(t)
	r := rand.New(rand.NewSource(390))
	failed := 0
	for i := 0; i < 10000 && failed < 10; i++ {
		line, want := randomQuote(r, 2, inlineSpan{})
		if got := renderInlineSpans(t, g, line); !slices.Equal(got, want) {
			failed++
			t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
		}
	}
}

// Los formatos anidados salen igual en cada lugar donde el DOCX escribe
// Markdown en línea.
func TestDOCXInlineNestedSurfaces(t *testing.T) {
	const line = "*Nota: el **viejo** plan*. ***ambos*** y **a *b* c** en [**la** `guía`](https://x.com) ~~***no***~~"
	spans, ok := wantInlineSpans(line)
	if !ok {
		t.Fatal(line)
	}
	for name, s := range map[string]struct {
		source       string
		bold, italic bool // el estilo del lugar
		links        int
	}{
		"párrafo":          {source: line, links: 3},
		"viñeta":           {source: "- " + line, links: 3},
		"numerada":         {source: "1. " + line, links: 3},
		"tarea":            {source: "- [ ] " + line, links: 3},
		"celda":            {source: "| A |\n|---|\n| " + line + " |", links: 3},
		"encabezado tabla": {source: "| " + line + " |\n|---|\n| a |", bold: true, links: 3},
		"cita":             {source: "> " + line, italic: true, links: 3},
		"lista en cita":    {source: "> - " + line, italic: true, links: 3},
		"bloque":           {source: ":::info Aviso\n" + line + "\n:::", links: 3},
		"encabezado":       {source: "## " + line, bold: true, links: 3},
	} {
		t.Run(name, func(t *testing.T) {
			var want []docxDelimiterRun
			var plain string
			if name == "tarea" {
				want, plain = []docxDelimiterRun{{text: "☐ "}}, "☐ "
			}
			for _, sp := range spans {
				want = append(want, docxDelimiterRun{text: sp.text, bold: sp.bold || s.bold, italic: sp.italic || s.italic})
				plain += sp.text
			}
			want = mergeDocxRuns(want)
			xml := strikeDOCX(t, "# S\n\n"+s.source+"\n")
			if got := docxParagraphRuns(t, xml, plain); !slices.Equal(got, want) {
				t.Errorf("runs %+v, want %+v", got, want)
			}
			if struck, _ := docxStrikeText(xml); struck != "no" {
				t.Errorf("tachado = %q", struck)
			}
			if got := strings.Count(xml, "<w:hyperlink "); got != s.links {
				t.Errorf("%d hipervínculos, want %d", got, s.links)
			}
		})
	}
}

// Un link agrega color y subrayado, y no le quita al código de su etiqueta la
// fuente ni el tamaño.
func TestDOCXLinkLabelKeepsCodeFont(t *testing.T) {
	g := newInlineTestGenerator(t)
	p, err := g.doc.AddParagraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.renderInlineMarkdown(p, "[a `x`](https://x.com)"); err != nil {
		t.Fatal(err)
	}
	runs := p.Runs()
	if len(runs) != 2 {
		t.Fatalf("%d runs", len(runs))
	}
	code := runs[1]
	if code.Font().Name != g.style.CodeFontFamily || code.Size() != g.parseSize(g.style.FontSizeCode) {
		t.Errorf("fuente %q a %d", code.Font().Name, code.Size())
	}
	if code.Color() != g.parseColor(g.style.LinkColor) || code.Underline() == domain.UnderlineNone {
		t.Errorf("color %v, subrayado %v", code.Color(), code.Underline())
	}
}
