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

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/renderer"
)

// El formato en línea del DOCX se compara con el del HTML
// (renderer.ProcessInlineMarkdownSecure): los dos se reducen a la misma
// secuencia de tramos y tiene que ser la misma. La excepción son los links y
// las imágenes, que el HTML pierde si un formato se cruza con ellos: ahí el
// HTML se toma por partes (wantInlineSpans). Las diferencias que quedan a
// propósito, todas anteriores a esta prueba:
//
//   - ==resaltado== sale con sus "==" a la vista (#283), así que un <mark> sin
//     clase cuenta como ese texto. Sí manda, como en el HTML, sobre qué
//     formatos se cruzan.
//   - Una clase de span que el HTML no conoce ([x]{.nada}) pierde su sintaxis
//     en el DOCX y se queda en el HTML; {.code} además va en la fuente de
//     código. La prueba solo usa clases que los dos conocen.
//   - Una imagen con el destino bloqueado se lleva sus atributos.
//   - Las de docxInlineKnownDifferences.
//   - En una cita, un énfasis que sigue en la otra línea: el HTML lee cada
//     línea por separado (TestDOCXInlineQuotes).

// docxInlineKnownDifferences son entradas en las que el DOCX no sigue al HTML.
var docxInlineKnownDifferences = []*regexp.Regexp{
	// Un alt y un [x]{lang=…} con un tag inválido, sin formato adentro,
	// conservan la barra de un delimitador escapado.
	regexp.MustCompile(`!\[[^\]]*\\[*~=]`),
	regexp.MustCompile(`\\[*~=][^\[\]]*\]\{lang=x\}`),
	// Dos combinaciones de negrita y cursiva separadas solo por un carácter
	// que el HTML escapa: ahí son varios (&amp;), y el primero no le quita a la
	// segunda el que necesita antes.
	regexp.MustCompile(`\*\*\*[&<>"']\*\*|\*\*[&<>"']\*\*\*`),
}

func docxInlineKnownDifference(line string) bool {
	return slices.ContainsFunc(docxInlineKnownDifferences, func(re *regexp.Regexp) bool { return re.MatchString(line) })
}

// inlineSpan es un tramo de texto con su formato.
type inlineSpan struct {
	text                                  string
	bold, italic, strike, code, underline bool
	lang, dest                            string
}

func (s inlineSpan) String() string {
	out := fmt.Sprintf("%q", s.text)
	for _, f := range []struct {
		on   bool
		name string
	}{{s.bold, "+b"}, {s.italic, "+i"}, {s.strike, "+s"}, {s.code, "+code"}, {s.underline, "+u"}, {s.lang != "", "+" + s.lang}, {s.dest != "", "→" + s.dest}} {
		if f.on {
			out += f.name
		}
	}
	return out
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

// htmlInlineSpans son los tramos del HTML de line. ok es false si sus
// etiquetas no están bien anidadas.
func htmlInlineSpans(line string) (spans []inlineSpan, ok bool) {
	out := renderer.ProcessInlineMarkdownSecure(line)
	type open struct {
		name string
		span inlineSpan
		mark bool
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
		if name == "img" {
			emit(html.EscapeString(attrs["alt"]))
			continue
		}
		if m[2] != m[3] {
			if len(stack) == 1 || stack[len(stack)-1].name != name {
				return nil, false
			}
			if stack[len(stack)-1].mark {
				emit("==")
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
			next.mark = attrs["class"] == ""
		}
		if attrs["lang"] != "" {
			next.span.lang = attrs["lang"]
		}
		stack = append(stack, next)
		if next.mark {
			emit("==")
		}
	}
	emit(out[pos:])
	return spans, len(stack) == 1 && !strings.Contains(strings.Join(inlineAttrRe.FindAllString(out, -1), ""), "<")
}

// inlineTestUnits devuelve los links y las imágenes de line que no están en la
// etiqueta de otro: los índices de FindStringSubmatchIndex, y si es imagen.
// Los links los busca core.
func inlineTestUnits(line string) (units [][]int, image []bool) {
	b := []byte(line)
	cover := func(loc []int, with string) { copy(b[loc[0]:loc[1]], strings.Repeat(with, loc[1]-loc[0])) }
	for _, sp := range markdownCodeSpans(line) {
		cover(sp, "#")
	}
	noDest := docxMaskLinkDestinations(line)
	for i := range b {
		if noDest[i] != line[i] && b[i] != '#' {
			b[i] = 'x'
		}
	}
	for _, span := range []string{`\.[a-z]+`, `lang=(fr|en)`} {
		for _, loc := range regexp.MustCompile(`\[[^\[\]]+\]\{`+span+`\}`).FindAllIndex(b, -1) {
			cover(loc, "#")
		}
	}
	for i := range b {
		if b[i] == 'x' {
			b[i] = line[i]
		}
	}
	type unit struct {
		loc   []int
		image bool
	}
	var all []unit
	next := docxScanInlineImages(string(b))
	for loc := next(0); loc != nil; loc = next(loc[1]) {
		all = append(all, unit{loc, true})
		if loc[2] == loc[3] && strings.HasPrefix(line[loc[4]:loc[5]], "javascript:") {
			cover(loc, "\xff") // no deja nada, así que no hace de etiqueta
			continue
		}
		cover(loc, "#")
	}
	for pos := 0; ; {
		loc := renderer.FindInlineLinkIndex(string(b[pos:]))
		if loc == nil {
			break
		}
		for i := range loc[:4] {
			loc[i] += pos
		}
		if label := string(b[loc[2]:loc[3]]); strings.Count(label, "\xff") == len(label) {
			pos = loc[3]
			continue
		}
		all = append(all, unit{loc, false})
		pos = loc[1]
	}
	slices.SortFunc(all, func(a, b unit) int { return a.loc[0] - b.loc[0] })
	end := 0
	for _, u := range all {
		if u.loc[0] >= end {
			units, image = append(units, u.loc), append(image, u.image)
			end = u.loc[1]
		}
	}
	return units, image
}

var inlineTestUnitMark = regexp.MustCompile("\\[([\ue000-\ue7ff])\\][\ue000-\ue7ff]")

// wantInlineSpans son los tramos que debe llevar el DOCX: los del HTML de line
// con cada link e imagen en su lugar como una sola pieza, y los del HTML de
// cada etiqueta por separado. Un formato contiene un link entero o queda
// entero en su etiqueta, como en CommonMark.
func wantInlineSpans(line string) (spans []inlineSpan, ok bool) {
	units, image := inlineTestUnits(line)
	var outer strings.Builder
	pos := 0
	for i, u := range units {
		outer.WriteString(line[pos:u[0]])
		// Con corchetes, porque [ver [a](url)]{.info} no es un span.
		fmt.Fprintf(&outer, "[%c]%[1]c", rune(0xe000+i))
		pos = u[1]
	}
	outer.WriteString(line[pos:])
	around, ok := htmlInlineSpans(outer.String())
	if !ok {
		return nil, false
	}
	for _, s := range around {
		text, pos := s.text, 0
		for _, m := range inlineTestUnitMark.FindAllStringSubmatchIndex(text, -1) {
			s.text = text[pos:m[0]]
			spans = appendInlineSpan(spans, s)
			pos = m[1]
			i := int([]rune(text[m[2]:m[3]])[0] - 0xe000)
			u := units[i]
			// El HTML recorta la línea, no la etiqueta.
			label, ok := wantInlineSpans("\ue800" + line[u[2]:u[3]] + "\ue800")
			if !ok {
				return nil, false
			}
			var link inlineSpan
			if !image[i] {
				one, _ := htmlInlineSpans("[x" + line[u[3]:u[1]])
				link = one[0]
			}
			for _, l := range label {
				l.text = strings.ReplaceAll(l.text, "\ue800", "")
				if image[i] && !strings.HasPrefix(line[u[4]:u[5]], "javascript:") {
					l = inlineSpan{text: l.text} // el alt no lleva formato
				}
				l.bold, l.italic, l.strike = l.bold || s.bold, l.italic || s.italic, l.strike || s.strike
				l.code, l.underline = l.code || s.code, l.underline || s.underline || link.underline
				if l.lang == "" {
					l.lang = s.lang
				}
				l.dest = link.dest
				spans = appendInlineSpan(spans, l)
			}
		}
		s.text = text[pos:]
		spans = appendInlineSpan(spans, s)
	}
	return spans, true
}

// docxInlineSpans son los tramos de las runs de p.
func docxInlineSpans(g *DOCXGenerator, runs []domain.Run) []inlineSpan {
	var spans []inlineSpan
	for _, r := range runs {
		s := inlineSpan{
			text: r.Text(), bold: r.Bold(), italic: r.Italic(), strike: r.Strike(),
			code: r.Font().Name == g.style.CodeFontFamily, underline: r.Underline() != domain.UnderlineNone,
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
	if err := g.renderInlineMarkdown(p, line); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	return docxInlineSpans(g.DOCXGenerator, p.Runs())
}

var docxInlineHTMLCases = []string{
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
	for _, line := range []string{"![a](javascript:x)", "![](javascript:x)", "![a **b**](javascript:x)"} {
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
	words := []string{"uno", "dos tres", "viejo_plan", "`c*d`", "`**kwargs`", "2*3", "ñandú", "a & b", `\*`, "*", "`](https://w.com)`"}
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
			total, compared, nested, byParts, failed := 10000, 0, 0, 0, 0
			for i := 0; i < total; i++ {
				// El HTML recorta la línea; el DOCX la recibe ya recortada.
				line := strings.TrimSpace(gen(r))
				if docxInlineKnownDifference(line) {
					continue
				}
				want, ok := wantInlineSpans(line)
				if !ok {
					continue
				}
				compared++
				if whole, ok := htmlInlineSpans(line); ok && !slices.Equal(whole, want) {
					// El HTML solo se aparta si hay un delimitador en una
					// etiqueta.
					byParts++
					units, _ := inlineTestUnits(line)
					if !slices.ContainsFunc(units, func(u []int) bool { return strings.ContainsAny(line[u[2]:u[3]], "*~=") }) {
						t.Errorf("%q\n por partes %v\n HTML %v", line, want, whole)
					}
				}
				if slices.ContainsFunc(want, func(s inlineSpan) bool {
					return s.bold && s.italic || s.dest != "" && (s.bold || s.italic || s.code || s.strike)
				}) {
					nested++
				}
				if got := renderInlineSpans(t, g, line); !slices.Equal(got, want) {
					if failed++; failed <= 10 {
						t.Errorf("%q\n DOCX %v\n want %v", line, got, want)
					}
				}
			}
			t.Logf("%d líneas comparadas, %d con formatos anidados, %d en las que el HTML cruza un link, %d distintas", compared, nested, byParts, failed)
			if compared < total*6/10 || nested < total*8/100 {
				t.Errorf("de %d líneas comparó %d, %d con formatos anidados", total, compared, nested)
			}
		})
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
// Markdown en línea. El encabezado sale del HTML que arma el parser y no lleva
// hipervínculos.
func TestDOCXInlineNestedSurfaces(t *testing.T) {
	const line = "*Nota: el **viejo** plan*. ***ambos*** y **a *b* c** en [**la** `guía`](https://x.com) ~~***no***~~"
	spans, ok := htmlInlineSpans(line)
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
		"encabezado":       {source: "## " + line, bold: true},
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
