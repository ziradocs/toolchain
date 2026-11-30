// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package generator

import (
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/renderer"
)

// El Markdown inline del PPTX (prosa, celdas, encabezados) sigue las reglas
// del HTML de core (renderer.ProcessInlineMarkdownFormatsSecure) donde las
// dos difieren y el PPTX perdía caracteres o daba un formato que el HTML no
// da:
//
//   - Un code span es una racha de N backticks que solo cierra otra racha de
//     exactamente N, y un backtick escapado no abre (CommonMark). Con el
//     regex de un backtick, una "c" entre un backtick y dos salía en código
//     con un backtick menos, y un backtick escapado seguido de `c` perdía
//     los dos.
//   - Los code spans se encuentran primero y la negrita, la cursiva, los
//     tokens y los spans de idioma no los parten, como en el HTML, que los
//     esconde detrás de un centinela antes de las demás pasadas. Un code
//     span dentro de una negrita sale en código y en negritas.
//   - El Markdown se aplica línea por línea: un énfasis no cruza un salto.
//   - Los formatos se buscan en el orden de las pasadas del HTML y no se
//     cruzan: la negrita cierra en el primer "**" (un "*" suelto adentro se
//     ve), una cursiva puede ir dentro de una negrita y al revés, `***x***`
//     es las dos, y un tachado o un resaltado, que el PPTX escribe con sus
//     marcas, no deja que una negrita lo cruce.
//
// Lo comprueba TestPPTXSplitInline_DifferentialAgainstHTML contra
// data.ProcessTextWithVariablesAndMarkdown.

// pptxSplitInline segmenta content en texto plano + code/bold/italic, tokens
// de clase, spans de idioma y vínculos. Un vínculo [texto](destino) se
// escribe como su texto, con el formato que lleve, sin su Markdown: si el
// destino es externo (http, https, mailto, tel, ftp) el texto es un
// hipervínculo de PowerPoint; uno interno (#id, también el que deja un \ref),
// uno relativo y uno cuyo esquema el HTML bloquea son texto plano
// (pptxLinkTarget). Su destino y su título no llevan formato (ver
// pptxMaskLinkDestinations). Una imagen inline sigue con su Markdown, salvo
// la que tiene un destino que el HTML bloquea, que sale como su texto
// alternativo (ver pptxLinks).
func pptxSplitInline(content string) []pptxInlineSegment {
	return pptxSplitLines(content)
}

// pptxSplitLines parte content por línea, como el HTML, y une los segmentos
// con el salto dentro del texto plano que lo rodea: un párrafo de varias
// líneas sin formato sigue siendo un solo segmento, y Paragraph.Text escribe
// cada salto como un <a:br/>. El último segmento plano se arma en un
// strings.Builder: concatenarlo línea por línea copiaba todo lo acumulado
// cada vez, y una cita de decenas de miles de líneas tardaba segundos.
func pptxSplitLines(content string) []pptxInlineSegment {
	if !strings.Contains(content, "\n") {
		return pptxSplitLine(content)
	}
	var out []pptxInlineSegment
	var plain strings.Builder
	pending := false
	flush := func() {
		if pending {
			out = append(out, pptxInlineSegment{text: plain.String()})
			plain.Reset()
			pending = false
		}
	}
	for i, line := range strings.Split(content, "\n") {
		if i > 0 {
			plain.WriteString("\n")
			pending = true
		}
		for j, seg := range pptxSplitLine(line) {
			if !pptxPlainSegment(seg) {
				flush()
				out = append(out, seg)
				continue
			}
			// Dentro de una línea, un segmento plano después de otro sigue
			// aparte, como lo dejó pptxSplitLine; el primero de la línea se
			// une con el salto.
			if j > 0 || i == 0 {
				flush()
			}
			plain.WriteString(seg.text)
			pending = true
		}
	}
	flush()
	return out
}

// pptxPlainSegment dice si seg no lleva ningún formato.
func pptxPlainSegment(seg pptxInlineSegment) bool {
	return seg == pptxInlineSegment{text: seg.text}
}

// pptxSplitLine segmenta una línea.
//
// Los formatos se buscan en el orden de las pasadas del HTML
// (processInlineFormats en core): code spans, resaltado, tachado, negrita,
// cursiva, tokens y spans de idioma. Cada pasada busca con lo anterior
// tapado (los code spans, los escapes, los destinos de los enlaces y los
// delimitadores de la negrita, que en el HTML ya son etiquetas) y descarta un
// match que cruce uno anterior, como replaceFormat y
// bracketContentTagsBalanced descartan el que deja sus etiquetas mal
// anidadas. Lo que queda está anidado o separado, y cada formato se escribe
// con el estilo de los que lo rodean (pptxEmitLine).
func pptxSplitLine(line string) []pptxInlineSegment {
	if line == "" {
		return nil
	}
	code := pptxCodeSpans(line)
	hay := pptxMaskCodeSpans(pptxMaskLinkDestinations(line), code)
	emphasis := pptxMaskEscapes(hay)

	var kept []pptxMatch
	bounds := newPptxBounds(len(line))
	for _, sp := range code {
		m := pptxMatch{kind: pptxCodeKind, loc: []int{sp[0], sp[1], sp[2], sp[3]}}
		kept = append(kept, m)
		bounds.add(m)
	}
	pass := func(kind int, re *regexp.Regexp, text string) {
		var found []pptxMatch
		for _, loc := range re.FindAllStringSubmatchIndex(text, -1) {
			m := pptxMatch{kind: kind, loc: loc}
			if !bounds.crossedBy(m) {
				found = append(found, m)
			}
		}
		for _, m := range found {
			kept = append(kept, m)
			bounds.add(m)
		}
	}
	pass(pptxMarkKind, pptxHighlightRe, emphasis)
	pass(pptxDelKind, pptxStrikeRe, emphasis)
	// Las tres formas con "***" corren antes que la negrita, como en el HTML;
	// sus asteriscos, como los de la negrita, ya son etiquetas para las
	// pasadas que siguen.
	stars := []byte(emphasis)
	for _, p := range pptxStarPatterns {
		for _, loc := range p.re.FindAllStringSubmatchIndex(string(stars), -1) {
			nodes, groups := p.shape(loc)
			if bounds.crossedByAny(groups) {
				continue
			}
			for _, m := range nodes {
				kept = append(kept, m)
				bounds.add(m)
			}
			for _, d := range p.delimiters(loc) {
				for i := d[0]; i < d[1]; i++ {
					stars[i] = 0x1a
				}
			}
		}
	}
	before := len(kept)
	pass(pptxBoldKind, pptxBoldRe, string(stars))
	for _, m := range kept[before:] {
		for _, i := range []int{m.loc[0], m.loc[0] + 1, m.loc[1] - 2, m.loc[1] - 1} {
			stars[i] = 0x1a
		}
	}
	pass(pptxItalicKind, pptxItalicRe, string(stars))
	pass(pptxTokenKind, pptxSpanTokenRe, hay)
	pass(pptxLangKind, renderer.InlineLangSpanPattern, hay)
	if strings.Contains(line, "](") {
		for _, m := range pptxLinks(line, code, kept, bounds) {
			if !bounds.crossedBy(m) {
				kept = append(kept, m)
				bounds.add(m)
			}
		}
	}
	return pptxEmitLine(line, kept)
}

// pptxLinks devuelve los vínculos [texto](destino) de line como formatos
// pptxLinkKind: loc es el vínculo entero y su texto, y dest su destino. Los
// encuentra como la pasada de enlace del HTML, que corre después de las
// demás: sobre la línea con los code spans tapados, con cada imagen inline
// tapada entera (las imágenes corren antes, así que [![a](i)](u) es un
// vínculo) y con los corchetes y las llaves de cada token y span de idioma
// que el HTML ya volvió etiqueta. Un token desconocido o un idioma inválido
// se quedan como texto, también para el vínculo. Quien llama descarta el
// vínculo cuyo texto cruza otro formato, como bracketContentTagsBalanced en
// el HTML.
//
// Una imagen inline cuyo destino el HTML bloquea (javascript:, data:…) el
// HTML la cambia por su texto alternativo antes de buscar los vínculos, con
// el formato que el alt ya traiga; si el alt cruza otro formato, la deja
// literal. Aquí igual: la apertura "![" y el cierre "](destino)" de esa
// imagen salen como dos formatos vacíos (no escriben nada), el alt queda
// como texto de la línea, y los vínculos se buscan sin esos dos tramos, así
// que [![a](javascript:x)](https://b.com) es un vínculo con el texto "a".
// Una imagen con destino permitido sigue con su Markdown: el PPTX no dibuja
// imágenes dentro de un texto.
func pptxLinks(line string, code [][4]int, kept []pptxMatch, bounds pptxBounds) []pptxMatch {
	scan := []byte(pptxMaskCodeSpans(line, code))
	for _, m := range kept {
		if !pptxSpanResolves(line, m) {
			continue
		}
		scan[m.loc[0]] = 0x1a
		for i := m.loc[3]; i < m.loc[1]; i++ {
			scan[i] = 0x1a
		}
	}
	var out []pptxMatch
	removed := make([]bool, len(scan))
	if strings.Contains(line, "![") {
		images := newLinkScanner(string(scan), true)
		var found [][]int
		for from := 0; from < len(scan); {
			loc, _ := images.find(from)
			if loc == nil {
				break
			}
			found = append(found, loc)
			from = loc[1]
		}
		for _, loc := range found {
			dest := line[loc[4]:loc[5]]
			alt := pptxMatch{kind: pptxLinkKind, loc: []int{loc[0], loc[1], loc[2], loc[3]}}
			if bounds.crossedBy(alt) {
				// El HTML deja literal una imagen cuyo alt cruza otro
				// formato, y sus corchetes cuentan para los vínculos.
				continue
			}
			if renderer.SanitizeURL(renderer.EscapeURLSpaces(renderer.DecodeLinkDestination(dest))) == "" {
				out = append(out,
					pptxMatch{kind: pptxLinkKind, loc: []int{loc[0], loc[2], loc[2], loc[2]}},
					pptxMatch{kind: pptxLinkKind, loc: []int{loc[3], loc[1], loc[1], loc[1]}})
				for i := loc[0]; i < loc[2]; i++ {
					removed[i] = true
				}
				for i := loc[3]; i < loc[1]; i++ {
					removed[i] = true
				}
				continue
			}
			for i := loc[0]; i < loc[1]; i++ {
				scan[i] = 0x1a
			}
		}
	}
	// Los vínculos se buscan sobre la línea sin los tramos quitados; pos
	// lleva cada byte de esa línea a su lugar en line.
	compact := make([]byte, 0, len(scan))
	pos := make([]int, 0, len(scan)+1)
	for i, b := range scan {
		if !removed[i] {
			compact = append(compact, b)
			pos = append(pos, i)
		}
	}
	pos = append(pos, len(scan))
	at := func(i int) int { return pos[i] }
	endAt := func(i int) int {
		if i == 0 {
			return pos[0]
		}
		return pos[i-1] + 1
	}
	links := newLinkScanner(string(compact), false)
	for from := 0; from < len(compact); {
		loc, _ := links.find(from)
		if loc == nil {
			break
		}
		destFrom, destTo := at(loc[4]), endAt(loc[5])
		if loc[5] == loc[4] {
			destTo = destFrom
		}
		out = append(out, pptxMatch{kind: pptxLinkKind, loc: []int{at(loc[0]), endAt(loc[1]), at(loc[2]), endAt(loc[3])}, dest: line[destFrom:destTo]})
		from = loc[1]
	}
	return out
}

// pptxSpanResolves dice si m es un token de clase o un span de idioma que el
// HTML vuelve etiqueta: uno conocido, con un idioma válido.
func pptxSpanResolves(line string, m pptxMatch) bool {
	switch m.kind {
	case pptxTokenKind:
		_, known := pptxSpanTokenStyle[line[m.loc[4]:m.loc[5]]]
		return known
	case pptxLangKind:
		return a11y.IsValidLangTag(line[m.loc[4]:m.loc[5]])
	}
	return false
}

// pptxLinkTarget es el hipervínculo de PowerPoint de un vínculo con destino
// dest, o "" si se escribe como texto plano. El destino se decodifica y se
// filtra como en el HTML (renderer.DecodeLinkDestination y
// renderer.ClassifyURL, sin SanitizeURL, que escapa para un atributo HTML):
//
//   - uno con esquema permitido (http, https, mailto, tel, ftp) es el
//     hipervínculo;
//   - uno interno (#id, también el que deja un \ref) es texto: el PPTX no
//     escribe saltos a lámina;
//   - uno relativo (docs/a.pdf) es texto, como en el DOCX: el PPTX no sabe
//     dónde quedará el archivo;
//   - uno que el HTML bloquea (javascript:, data:...) es texto, como en el
//     HTML.
func pptxLinkTarget(dest string) string {
	target := renderer.EscapeURLSpaces(renderer.DecodeLinkDestination(dest))
	if problem, scheme := renderer.ClassifyURL(target); problem != renderer.URLAllowed || scheme == "" {
		return ""
	}
	return renderer.ValidateURLScheme(target)
}

// pptxNode es un formato de la línea con los que tiene adentro.
type pptxNode struct {
	pptxMatch
	kids []*pptxNode
}

// pptxEmitLine escribe los segmentos de line con los formatos de kept, que
// están anidados o separados: cada uno con el estilo de los que lo rodean.
func pptxEmitLine(line string, kept []pptxMatch) []pptxInlineSegment {
	sort.SliceStable(kept, func(a, b int) bool {
		if kept[a].loc[0] != kept[b].loc[0] {
			return kept[a].loc[0] < kept[b].loc[0]
		}
		return kept[a].loc[1] > kept[b].loc[1]
	})
	root := &pptxNode{pptxMatch: pptxMatch{loc: []int{0, len(line), 0, len(line)}}}
	stack := []*pptxNode{root}
	for _, m := range kept {
		for len(stack) > 1 && m.loc[0] >= stack[len(stack)-1].loc[1] {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		if m.loc[0] < parent.loc[2] || m.loc[1] > parent.loc[3] {
			continue // no cabe en el texto de su padre; no pasa, pero no se escribe a medias
		}
		n := &pptxNode{pptxMatch: m}
		parent.kids = append(parent.kids, n)
		stack = append(stack, n)
	}
	return pptxResolveScripts(pptxEmitRange(line, root.loc[2], root.loc[3], root.kids, pptxInlineSegment{}))
}

// pptxEmitRange escribe line[from:to], con los formatos kids adentro, sobre
// el estilo base.
func pptxEmitRange(line string, from, to int, kids []*pptxNode, base pptxInlineSegment) []pptxInlineSegment {
	var segments []pptxInlineSegment
	plainFrom := from
	flush := func(at int) {
		if at > plainFrom {
			seg := base
			seg.text = pptxUnescapeDelimiters(line[plainFrom:at])
			segments = append(segments, seg)
		}
		plainFrom = at
	}
	var walk func(kids []*pptxNode)
	walk = func(kids []*pptxNode) {
		for _, n := range kids {
			start, end := n.loc[0], n.loc[1]
			from, to := n.loc[2], n.loc[3]
			switch n.kind {
			case pptxCodeKind:
				flush(start)
				seg := base
				seg.text, seg.code = pptxCodeSpanContent(line[from:to]), true
				segments = append(segments, seg)
				plainFrom = end
			case pptxLinkKind:
				// El texto del vínculo, con su formato y sin su Markdown;
				// con destino externo, como hipervínculo.
				flush(start)
				style := base
				if target := pptxLinkTarget(n.dest); target != "" {
					style.link = target
				}
				segments = append(segments, pptxEmitRange(line, from, to, n.kids, style)...)
				plainFrom = end
			case pptxMarkKind, pptxDelKind:
				// El PPTX no tiene resaltado ni tachado: los delimitadores se
				// ven, como antes, y lo de adentro lleva su formato.
				walk(n.kids)
			case pptxBoldKind, pptxItalicKind, pptxBoldItalicKind:
				flush(start)
				style := base
				style.bold = style.bold || n.kind != pptxItalicKind
				style.italic = style.italic || n.kind != pptxBoldKind
				segments = append(segments, pptxEmitRange(line, from, to, n.kids, style)...)
				plainFrom = end
			case pptxLangKind, pptxTokenKind:
				style, known := base, true
				class := line[n.loc[4]:n.loc[5]]
				if n.kind == pptxLangKind {
					known = a11y.IsValidLangTag(class)
					style.lang = class
				} else {
					var token pptxInlineSegment
					token, known = pptxSpanTokenStyle[class]
					style.underline = style.underline || token.underline
					style.code = style.code || token.code
					if token.color != nil {
						style.color = token.color
					}
					if token.fontSizePt != 0 {
						style.fontSizePt = token.fontSizePt
					}
				}
				if !known {
					// Un token desconocido o un idioma inválido salen
					// literales, con corchetes y llaves, como en el HTML,
					// para que se vea el typo. Si lo de adentro lleva un
					// formato (que el HTML ya aplicó), se escribe con él.
					inner := pptxEmitRange(line, start, end, n.kids, base)
					if pptxAllBase(inner, base) {
						flush(start)
						flush(end)
					} else {
						walk(n.kids)
					}
					continue
				}
				flush(start)
				inner := pptxEmitRange(line, from, to, n.kids, style)
				mark := pptxScriptMarks[class]
				if mark != "" {
					open := base
					open.script, open.scriptMark = 1, mark
					segments = append(segments, open)
				}
				segments = append(segments, inner...)
				if mark != "" {
					closing := base
					closing.script = -1
					segments = append(segments, closing)
				}
				plainFrom = end
			}
		}
	}
	walk(kids)
	flush(to)
	return segments
}

// pptxAllBase dice si cada segmento de segs tiene el estilo base.
func pptxAllBase(segs []pptxInlineSegment, base pptxInlineSegment) bool {
	for _, s := range segs {
		b := base
		b.text = s.text
		if s != b {
			return false
		}
	}
	return true
}

// Las clases de formato que lee pptxSplitLine.
const (
	pptxCodeKind = iota
	pptxMarkKind
	pptxDelKind
	pptxBoldKind
	pptxItalicKind
	pptxBoldItalicKind
	pptxTokenKind
	pptxLangKind
	pptxLinkKind
)

var (
	// pptxHighlightRe y pptxStrikeRe son inlineHighlightPattern e
	// inlineStrikethroughPattern de core. El PPTX no tiene esos formatos, pero
	// los busca porque en el HTML corren antes que la negrita: lo que queda
	// adentro no se cruza con lo de afuera.
	pptxHighlightRe = regexp.MustCompile(`==([^\s\p{Zs}].*?)==`)
	pptxStrikeRe    = regexp.MustCompile(`~~([^\s\p{Zs}].*?)~~`)
)

// pptxStarPattern es una de las formas de core con "***", que corren antes
// que la negrita (processInlineFormats). Cada regex lleva un carácter de
// contexto a cada lado (grupos 1 y último), como en core, y por eso se buscan
// sobre la línea entera.
type pptxStarPattern struct {
	re *regexp.Regexp
	// shape devuelve los formatos (la negrita y la cursiva que lleva) y los
	// textos que no pueden cruzar un formato anterior (los grupos de
	// contenido de core).
	shape func(loc []int) ([]pptxMatch, [][2]int)
	// delimiters son los tramos de asteriscos que se vuelven etiquetas.
	delimiters func(loc []int) [][2]int
}

const pptxOpenEdgeNoStar = `[^*\s\p{Zs}]`

var pptxStarPatterns = []pptxStarPattern{
	{
		// ***x*** es negrita y cursiva (inlineBoldItalicPattern).
		re: regexp.MustCompile(`(^|[^*])\*\*\*(` + pptxOpenEdgeNoStar + `|` + pptxOpenEdgeNoStar + `.*?[^*])\*\*\*($|[^*])`),
		shape: func(l []int) ([]pptxMatch, [][2]int) {
			return []pptxMatch{{kind: pptxBoldItalicKind, loc: []int{l[3], l[5] + 3, l[4], l[5]}}}, [][2]int{{l[4], l[5]}}
		},
		delimiters: func(l []int) [][2]int { return [][2]int{{l[3], l[3] + 3}, {l[5], l[5] + 3}} },
	},
	{
		// **x *y*** es negrita con una cursiva al final
		// (inlineNestedItalicInBoldPattern).
		re: regexp.MustCompile(`(^|[^*])\*\*((?:` + pptxOpenEdgeNoStar + `[^*]*)?)\*(` + pptxOpenEdgeNoStar + `[^*\n]*)\*\*\*($|[^*])`),
		shape: func(l []int) ([]pptxMatch, [][2]int) {
			return []pptxMatch{
				{kind: pptxBoldKind, loc: []int{l[3], l[7] + 3, l[3] + 2, l[7] + 1}},
				{kind: pptxItalicKind, loc: []int{l[5], l[7] + 1, l[6], l[7]}},
			}, [][2]int{{l[4], l[5]}, {l[6], l[7]}}
		},
		delimiters: func(l []int) [][2]int { return [][2]int{{l[3], l[3] + 2}, {l[5], l[5] + 1}, {l[7], l[7] + 3}} },
	},
	{
		// ***x* y** es negrita que abre con una cursiva
		// (inlineLeadingItalicInBoldPattern).
		re: regexp.MustCompile(`(^|[^*])\*\*\*(` + pptxOpenEdgeNoStar + `[^*\n]*)\*([^*]*)\*\*($|[^*])`),
		shape: func(l []int) ([]pptxMatch, [][2]int) {
			return []pptxMatch{
				{kind: pptxBoldKind, loc: []int{l[3], l[7] + 2, l[3] + 2, l[7]}},
				{kind: pptxItalicKind, loc: []int{l[3] + 2, l[5] + 1, l[4], l[5]}},
			}, [][2]int{{l[4], l[5]}, {l[6], l[7]}}
		},
		delimiters: func(l []int) [][2]int { return [][2]int{{l[3], l[3] + 3}, {l[5], l[5] + 1}, {l[7], l[7] + 2}} },
	},
}

// pptxMatch es un formato encontrado en una línea: loc es el de
// FindStringSubmatchIndex (el match entero, el texto y, en un token o un
// span de idioma, la clase o el idioma).
type pptxMatch struct {
	kind int
	loc  []int
	// dest es el destino de un vínculo (pptxLinkKind), tal como se escribió.
	dest string
}

// pptxBounds guarda dónde empieza y dónde termina cada formato ya aceptado
// de una línea, para saber si uno nuevo lo cruza.
type pptxBounds struct {
	ends   [][]int // ends[i]: el fin de cada formato que empieza en i
	starts [][]int // starts[i]: el principio de cada formato cuyo último byte es i
}

func newPptxBounds(n int) pptxBounds {
	return pptxBounds{ends: make([][]int, n), starts: make([][]int, n)}
}

func (b pptxBounds) add(m pptxMatch) {
	b.ends[m.loc[0]] = append(b.ends[m.loc[0]], m.loc[1])
	b.starts[m.loc[1]-1] = append(b.starts[m.loc[1]-1], m.loc[0])
}

// crossedByAny es crossedBy para un formato con varios textos (las formas
// con "***"), cada uno como [inicio, fin].
func (b pptxBounds) crossedByAny(groups [][2]int) bool {
	for _, g := range groups {
		if b.crossedBy(pptxMatch{loc: []int{g[0], g[1], g[0], g[1]}}) {
			return true
		}
	}
	return false
}

// crossedBy dice si m deja mal anidado algún formato aceptado: el texto de m
// tiene adentro el principio de otro pero no su final, o al revés. Es lo que
// htmlTagsWellNested mira en el HTML, donde los delimitadores de los
// formatos anteriores ya son etiquetas. Recorre solo el texto de m, y los
// matches de una pasada no se enciman, así que cada pasada es lineal.
func (b pptxBounds) crossedBy(m pptxMatch) bool {
	from, to := m.loc[2], m.loc[3]
	for i := from; i < to; i++ {
		for _, end := range b.ends[i] {
			if end-1 >= to {
				return true
			}
		}
		for _, start := range b.starts[i] {
			if start < from {
				return true
			}
		}
	}
	return false
}

// pptxCodeSpans devuelve los code spans de una línea, cada uno como [inicio,
// fin, inicio del contenido, fin del contenido], con el emparejamiento de
// CommonMark que usa el HTML (renderer.findCodeSpans, que vive en
// core/internal/codespan y no está exportado; doclang tiene su copia,
// markdownCodeSpans): el delimitador es una racha de N backticks y solo otra
// racha de exactamente N la cierra; una racha sin cierre de su largo son
// backticks literales; un backtick precedido por una cantidad impar de
// barras invertidas no abre (la apertura empieza en el siguiente de la
// racha), y los cierres no miran escapes. Cada racha se indexa por largo y
// el cierre se busca con una búsqueda binaria.
func pptxCodeSpans(s string) [][4]int {
	if strings.Count(s, "`") < 2 {
		return nil
	}
	var starts, ends []int
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		starts, ends = append(starts, i), append(ends, j)
		i = j
	}
	if len(starts) < 2 {
		return nil
	}
	byLen := map[int][]int{}
	for k := range starts {
		byLen[ends[k]-starts[k]] = append(byLen[ends[k]-starts[k]], k)
	}
	var spans [][4]int
	for k := 0; k < len(starts); k++ {
		p := starts[k]
		if pptxOddBackslashesBefore(s, p) {
			p++
		}
		if p >= ends[k] {
			continue
		}
		idx := byLen[ends[k]-p]
		lo, hi := 0, len(idx)
		for lo < hi {
			m := (lo + hi) / 2
			if idx[m] <= k {
				lo = m + 1
			} else {
				hi = m
			}
		}
		if lo == len(idx) {
			continue
		}
		q := idx[lo]
		spans = append(spans, [4]int{p, ends[q], ends[k], starts[q]})
		k = q
	}
	return spans
}

// pptxOddBackslashesBefore dice si antes de s[i] hay una cantidad impar de
// barras invertidas seguidas.
func pptxOddBackslashesBefore(s string, i int) bool {
	n := 0
	for k := i - 1; k >= 0 && s[k] == '\\'; k-- {
		n++
	}
	return n%2 == 1
}

// pptxMaskCodeSpans devuelve s, del mismo largo, con cada code span (sus
// backticks incluidos) cambiado por un byte de control que ningún patrón
// reconoce: así ni la negrita ni un token abren o cierran dentro de él.
func pptxMaskCodeSpans(s string, spans [][4]int) string {
	if len(spans) == 0 {
		return s
	}
	b := []byte(s)
	for _, sp := range spans {
		for i := sp[0]; i < sp[1]; i++ {
			b[i] = 0x1a
		}
	}
	return string(b)
}

// pptxCodeSpanContent es el texto de un code span con la normalización de
// CommonMark §6.1 que aplica el HTML (commonMarkCodeSpanContent en core): si
// empieza y termina con un espacio y no es todo espacios, se quita uno de
// cada lado: dos backticks alrededor de " `c` " dan el código "`c`".
func pptxCodeSpanContent(s string) string {
	if len(s) < 2 || s[0] != ' ' || s[len(s)-1] != ' ' || strings.Trim(s, " ") == "" {
		return s
	}
	return s[1 : len(s)-1]
}
