// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/renderer"
)

// Lectura del Markdown en línea para el DOCX.
//
// Es la misma que la del HTML (documentInline en
// core/renderer/document_inline.go), sobre los mismos tokens (inline.Scan).
// Primero se aparta lo que no se escribe como está en la fuente: código,
// comentarios, saltos, ligas sueltas, escapes y entidades. Luego se arman las
// imágenes y las ligas, y al final corren los formatos, por separado en cada
// etiqueta y afuera, así que un formato contiene la liga entera o queda entero
// en su etiqueta.
//
// Los formatos corren una pasada cada uno, en un orden fijo, y cada una deja
// literal el match que cruza lo que ya resolvió otra. De ahí salen las
// combinaciones: en "*el **viejo** plan*" la negrita se resuelve antes que la
// cursiva, y la cursiva la envuelve entera. Donde el HTML inserta etiquetas,
// aquí se anotan rangos de la fuente, y de ellos sale el árbol que
// (*DOCXGenerator).writeInline convierte en runs.

// docxInlineKind es el formato de un docxInlineNode.
type docxInlineKind int

const (
	docxInlineCode docxInlineKind = iota
	docxInlineMark                // ==texto==
	docxInlineStrike
	docxInlineBold
	docxInlineItalic
	docxInlineSpan // [texto]{.clase}; arg es la clase
	docxInlineLang // [texto]{lang=xx}; arg es el tag
	docxInlineImage
	docxInlineLink
	docxInlineAutolink // text es lo que se ve y arg la dirección
	docxInlineBreak
	// docxInlineLiteral es un tramo que se escribe como text: un escape, una
	// entidad, o nada (un comentario).
	docxInlineLiteral
	// docxInlineBlockedImage es el "![" de una imagen con el destino bloqueado,
	// que no se escribe. Su alt es texto de la línea, como en el HTML.
	docxInlineBlockedImage
)

// docxInlineNode es un formato en línea sobre content[start:end], con
// delimitadores; lo de adentro es content[innerStart:innerEnd], y children
// sus formatos, en orden y sin encimarse. arg es el destino de una liga (sin
// título y con sus referencias resueltas) o el de una imagen (como se escribió,
// con su título), la clase o el tag.
type docxInlineNode struct {
	kind                 docxInlineKind
	start, end           int
	innerStart, innerEnd int
	arg, text            string
	children             []docxInlineNode
}

// Los patrones de formato son copias de los de core
// (inlineHighlightPattern y los que siguen), que no se exportan. Un
// delimitador abre si no lo sigue un espacio, ASCII o de Unicode.
const (
	docxInlineEdge       = `[^\s\p{Zs}]`
	docxInlineEdgeNoStar = `[^*\s\p{Zs}]`
)

var (
	docxInlineHighlightPattern = regexp.MustCompile(`==(` + docxInlineEdge + `.*?)==`)
	docxInlineStrikePattern    = regexp.MustCompile(`~~(` + docxInlineEdge + `.*?)~~`)

	docxInlineBoldItalicPattern       = newDocxEmphasisPattern(true, `(^|[^*])\*\*\*(`+docxInlineEdgeNoStar+`|`+docxInlineEdgeNoStar+`.*?[^*])\*\*\*($|[^*])`)
	docxInlineItalicEndsBoldPattern   = newDocxEmphasisPattern(true, `(^|[^*])\*\*((?:`+docxInlineEdgeNoStar+`[^*]*)?)\*(`+docxInlineEdgeNoStar+`[^*\n]*)\*\*\*($|[^*])`)
	docxInlineItalicStartsBoldPattern = newDocxEmphasisPattern(true, `(^|[^*])\*\*\*(`+docxInlineEdgeNoStar+`[^*\n]*)\*([^*]*)\*\*($|[^*])`)
	docxInlineBoldPattern             = newDocxEmphasisPattern(false, `\*\*(`+docxInlineEdgeNoStar+`.*?)\*\*`)
	docxInlineItalicPattern           = newDocxEmphasisPattern(false, `\*(`+docxInlineEdgeNoStar+`[^*\n]*)\*`)
)

// docxEmphasisPattern es un patrón de negrita o cursiva: line, como en core, y
// lines, el mismo cuando el texto tiene varias líneas (ver eachEmphasis).
// context dice si empieza y termina con un grupo de contexto.
type docxEmphasisPattern struct {
	line, lines *regexp.Regexp
	context     bool
}

func newDocxEmphasisPattern(context bool, expr string) docxEmphasisPattern {
	return docxEmphasisPattern{
		line:    regexp.MustCompile(expr),
		lines:   regexp.MustCompile(`(?s)` + strings.ReplaceAll(expr, `[^*\n]`, `[^*]`)),
		context: context,
	}
}

// docxSpanTokenTextPattern reconoce un span con clase, `[texto]{.clase}`. Es
// una copia de inlineSpanPattern de core; el de idioma sí está exportado
// (renderer.InlineLangSpanPattern).
var docxSpanTokenTextPattern = regexp.MustCompile(`\[([^\[\]]+)\]\{\.([a-zA-Z0-9-]+)\}`)

// docxInlineFill ocupa el lugar de lo que ya se resolvió. Como las etiquetas
// y centinelas del HTML, no es espacio ni parte de ninguna sintaxis en línea.
const docxInlineFill = '#'

// docxInlineByte es un byte de la línea como la ven los formatos, y el tramo de
// la fuente que representa. Lo resuelto es relleno, y un comentario no deja
// ninguno.
type docxInlineByte struct {
	c          byte
	start, end int
	// dest es cuántos bytes ocupa el destino "(…)" que empieza aquí, o 0.
	dest int
	// En una liga suelta, auto es su lugar en autolinks, desde 1, y raw el byte
	// de la fuente.
	auto int
	raw  byte
	// dropped: units lo quita de la línea.
	dropped bool
	// split: aquí sigue en otra línea una fórmula, y ningún formato lo cruza: ahí
	// un asterisco es un superíndice.
	split bool
}

// docxInlineURL es una liga suelta. En la etiqueta de otra liga es solo texto.
type docxInlineURL struct {
	node    docxInlineNode
	inLabel bool
}

// docxInlineReader lleva las pasadas de docxParseInline.
type docxInlineReader struct {
	content string
	line    []docxInlineByte
	nodes   []docxInlineNode
	// autolinks son las ligas sueltas, que pasan a nodes al final.
	autolinks []docxInlineURL
}

// docxParseInline devuelve los formatos de content, en orden. content es una
// línea con las que le siguen por un salto forzado, o las de una cita.
//
// Es lineal en el largo de content: el número de pasadas es fijo, los matches
// de una pasada no se enciman, y una etiqueta solo puede ir adentro de otra (la
// de una imagen en la de una liga).
func docxParseInline(content string) []docxInlineNode {
	tokens := inline.Scan(content, inline.Line)
	if len(tokens) == 0 && !strings.ContainsAny(content, "*~=["+docxTickMark+docxNewlineMark) {
		return nil
	}
	r := &docxInlineReader{content: content, line: make([]docxInlineByte, 0, len(content))}
	last := 0
	for _, tok := range tokens {
		r.source(last, tok.Start)
		r.token(tok)
		last = tok.End
	}
	r.source(last, len(content))
	r.units(docxInlineImage)
	r.units(docxInlineLink)
	r.formats(0, len(r.line))
	for _, u := range r.autolinks {
		if u.inLabel {
			r.unlink(u.node)
		} else {
			r.nodes = append(r.nodes, u.node)
		}
	}

	slices.SortFunc(r.nodes, func(a, b docxInlineNode) int { return a.start - b.start })
	next := 0
	return docxInlineTree(r.nodes, &next, 0, len(content))
}

// source agrega content[from:to] como está escrito. Un carácter que el HTML
// escapa ocupa más de uno, y eso decide si dos formatos seguidos comparten el
// que los separa ("***a***&***b***").
func (r *docxInlineReader) source(from, to int) {
	for i := from; i < to; i++ {
		c := r.content[i]
		if c >= docxTickMark[0] {
			// El backtick o el salto de línea de un valor.
			n := docxInlineNode{kind: docxInlineLiteral, start: i, innerStart: i, innerEnd: i, text: "`"}
			mark := docxTickMark
			if strings.HasPrefix(r.content[i:to], docxNewlineMark) {
				n.kind, n.text, mark = docxInlineBreak, " ", docxNewlineMark
			}
			if strings.HasPrefix(r.content[i:to], mark) {
				n.end = i + len(mark)
				r.nodes = append(r.nodes, n)
				r.line = append(r.line, docxInlineByte{c: docxInlineFill, start: i, end: n.end})
				i = n.end - 1
				continue
			}
		}
		r.line = append(r.line, docxInlineByte{c: c, start: i, end: i + 1})
		if strings.IndexByte(`&<>"'`, c) >= 0 {
			r.line = append(r.line, docxInlineByte{c: docxInlineFill, start: i + 1, end: i + 1})
		}
	}
}

// piece agrega content[start:end] como una sola pieza.
func (r *docxInlineReader) piece(start, end int) {
	r.line = append(r.line,
		docxInlineByte{c: docxInlineFill, start: start, end: end},
		docxInlineByte{c: docxInlineFill, start: end, end: end})
}

func (r *docxInlineReader) token(tok inline.Token) {
	n := docxInlineNode{start: tok.Start, end: tok.End, innerStart: tok.Start, innerEnd: tok.Start, text: tok.Text}
	switch tok.Kind {
	case inline.Comment:
		n.kind, n.text = docxInlineLiteral, ""
		r.nodes = append(r.nodes, n)
		return
	case inline.Destination:
		at := len(r.line)
		r.source(tok.Start, tok.End)
		r.line[at].dest = len(r.line) - at
		return
	case inline.Autolink:
		if docxLinkBlocked(tok.URL) {
			r.source(tok.Start, tok.End)
			return
		}
		n.kind, n.arg, n.text = docxInlineAutolink, docxUnmark(tok.URL, "`", " "), docxUnmark(tok.Text, "`", " ")
		r.autolink(n)
		return
	case inline.Code:
		n.kind = docxInlineCode
		n.innerStart, n.innerEnd = codeSpanContentBounds(r.content, tok.Start, tok.End)
	case inline.Break:
		n.kind = docxInlineBreak
	default:
		n.kind = docxInlineLiteral
	}
	r.nodes = append(r.nodes, n)
	r.piece(tok.Start, tok.End)
	r.line[len(r.line)-1].split = tok.Kind == inline.Break && r.content[tok.Start] == '\n'
	if source := r.content[tok.Start:tok.End]; tok.Kind == inline.Code && strings.Contains(strings.ReplaceAll(source, "\\\n", ""), "\n") {
		// Un formato de una sola línea tampoco cruza el salto de un código.
		r.line = append(r.line, docxInlineByte{c: '\n', start: tok.End, end: tok.End})
	}
}

// autolink agrega la liga suelta n como una pieza, con los bytes de su texto.
func (r *docxInlineReader) autolink(n docxInlineNode) {
	r.autolinks = append(r.autolinks, docxInlineURL{node: n})
	at := len(r.line)
	r.piece(n.start, n.end)
	from, to, ok := docxAutolinkText(r.content, n)
	if !ok {
		r.line[at].auto = len(r.autolinks)
		return
	}
	r.line = r.line[:at]
	for i := from; i < to; i++ {
		b := docxInlineByte{c: docxInlineFill, start: i, end: i + 1, auto: len(r.autolinks), raw: r.content[i]}
		if i == from {
			b.start = n.start
		}
		if i == to-1 {
			b.end = n.end
		}
		r.line = append(r.line, b)
	}
}

// docxAutolinkText es dónde está en la fuente el texto de la liga suelta n. ok
// es false si lleva una entidad, porque entonces no está como se ve.
func docxAutolinkText(content string, n docxInlineNode) (from, to int, ok bool) {
	from, to = n.start, n.end
	if content[from] == '<' {
		from, to = from+1, to-1
	}
	return from, to, content[from:to] == n.text
}

// unlink deja la liga suelta n, que está en la etiqueta de otra, como texto.
func (r *docxInlineReader) unlink(n docxInlineNode) {
	from, to, ok := docxAutolinkText(r.content, n)
	n.kind = docxInlineLiteral
	switch {
	case !ok:
		r.nodes = append(r.nodes, n)
	case from > n.start:
		r.nodes = append(r.nodes,
			docxInlineNode{kind: n.kind, start: n.start, innerStart: n.start, innerEnd: n.start, end: from},
			docxInlineNode{kind: n.kind, start: to, innerStart: to, innerEnd: to, end: n.end})
	}
}

// units arma las imágenes o las ligas de la línea: una etiqueta con los
// corchetes en pares, a lo más uno dentro de otro, seguida de un destino. Las
// imágenes van antes que las ligas: en [![alt](img.png)](url) la etiqueta es la
// imagen entera. Un destino sin etiqueta es texto.
func (r *docxInlineReader) units(kind docxInlineKind) {
	type bracket struct{ at, depth int }
	var open []bracket
	attrs := attrsScanner{text: r.content, quote: `"`}
	dropped := false
	for i := 0; i < len(r.line); i++ {
		if n := r.line[i].dest; n > 0 {
			// Ninguna etiqueta lleva un destino adentro.
			open = open[:0]
			i += n - 1
			continue
		}
		switch r.line[i].c {
		case '[':
			open = append(open, bracket{at: i})
		case ']':
			if len(open) == 0 {
				continue
			}
			b := open[len(open)-1]
			open = open[:len(open)-1]
			if len(open) > 0 {
				up := &open[len(open)-1]
				up.depth = max(up.depth, b.depth+1)
			}
			if i+1 == len(r.line) || r.line[i+1].dest == 0 || b.depth > 1 {
				continue
			}
			end := i + 1 + r.line[i+1].dest
			if kind == docxInlineLink {
				if i > b.at+1 {
					r.link(b.at, i, end)
					open = open[:0]
					i = end - 1
				}
				continue
			}
			if b.at == 0 || r.line[b.at-1].c != '!' {
				continue
			}
			destEnd := end
			// Los atributos de la imagen ({width=30%}) se consumen, como en el
			// HTML, y no se representan.
			if e, ok := attrs.blockEnd(r.line[end-1].end); ok {
				for end < len(r.line) && r.line[end].start < e {
					end++
				}
			}
			dropped = r.image(b.at, i, destEnd, end) || dropped
			open = open[:0]
			i = end - 1
		}
	}
	if dropped {
		r.line = slices.DeleteFunc(r.line, func(b docxInlineByte) bool { return b.dropped })
	}
}

// link arma la liga con el "[" en at, el "]" en i y el destino hasta end.
func (r *docxInlineReader) link(at, i, end int) {
	for k := at + 1; k < i; k++ {
		if b := &r.line[k]; b.auto > 0 {
			r.autolinks[b.auto-1].inLabel = true
			if b.raw != 0 {
				b.c = b.raw
			}
			b.auto = 0
		}
	}
	r.formats(at+1, i)
	dest, _ := renderer.ParseLinkDestination(docxUnmark(r.content[r.line[i+1].end:r.line[end-1].end], "`", " "))
	r.nodes = append(r.nodes, docxInlineNode{
		kind: docxInlineLink, start: r.line[at].start, innerStart: r.line[at].end, innerEnd: r.line[i].start, end: r.line[end-1].end,
		arg: renderer.DecodeLinkDestination(dest.Dest),
	})
	r.cover(at, end)
	// Un corchete adentro, porque [ver [a](url)]{.info} no es un span.
	r.line[at+1].c = ']'
}

// image arma la imagen con el "[" en at, el "]" en i, el destino hasta destEnd
// y sus atributos hasta end. Dice si dejó algo que quitar de la línea.
func (r *docxInlineReader) image(at, i, destEnd, end int) (dropped bool) {
	start, stop := r.line[at-1].start, r.line[end-1].end
	arg := docxUnmark(r.content[r.line[i+1].end:r.line[destEnd-1].start], "`", " ")
	if dest := docxImageDestPath(arg); docxLinkBlocked(renderer.DecodeLinkDestination(dest)) {
		// Queda el alt, como texto de la línea.
		r.nodes = append(r.nodes,
			docxInlineNode{kind: docxInlineBlockedImage, start: start, innerStart: start, innerEnd: start, end: r.line[at].end, arg: dest},
			docxInlineNode{kind: docxInlineLiteral, start: r.line[i].start, innerStart: r.line[i].start, innerEnd: r.line[i].start, end: stop})
		for _, part := range [][2]int{{at - 1, at + 1}, {i, end}} {
			for k := part[0]; k < part[1]; k++ {
				r.line[k].dropped = true
			}
		}
		return true
	}
	r.formats(at+1, i)
	r.nodes = append(r.nodes, docxInlineNode{
		kind: docxInlineImage, start: start, innerStart: r.line[at].end, innerEnd: r.line[i].start, end: stop, arg: arg,
	})
	r.cover(at-1, end)
	return false
}

// cover cambia line[from:to] por relleno.
func (r *docxInlineReader) cover(from, to int) {
	for i := from; i < to; i++ {
		r.line[i] = docxInlineByte{c: docxInlineFill, start: r.line[i].start, end: r.line[i].end}
	}
}

// formats corre los formatos sobre line[from:to]: una etiqueta, o la línea con
// cada liga e imagen como una sola pieza.
func (r *docxInlineReader) formats(from, to int) {
	for i := from; i < to; i++ {
		if r.line[i].split {
			r.formats(from, i)
			from = i + 1
		}
	}
	text := make([]byte, to-from)
	for i := range text {
		text[i] = r.line[from+i].c
	}
	if !bytes.ContainsAny(text, "*~=[") {
		return
	}
	f := &docxInlineFormats{reader: r, line: r.line[from:to], text: text, tags: make([]int8, len(text))}
	f.delimiters()
	f.brackets()
}

// docxInlineFormats son las pasadas de formato sobre un tramo de la línea. text
// son sus bytes, con lo resuelto tapado. tags marca dónde el HTML tendría una
// etiqueta: 1 donde empieza un delimitador de apertura y -1 donde empieza uno
// de cierre.
type docxInlineFormats struct {
	reader *docxInlineReader
	line   []docxInlineByte
	text   []byte
	tags   []int8
}

// add resuelve un formato cuyos delimitadores son text[start:innerStart] y
// text[innerEnd:end].
func (f *docxInlineFormats) add(kind docxInlineKind, start, innerStart, innerEnd, end int, arg string) {
	for i := start; i < end; i++ {
		if i < innerStart || i >= innerEnd {
			f.text[i] = docxInlineFill
		}
	}
	f.tags[start], f.tags[innerEnd] = 1, -1
	f.reader.nodes = append(f.reader.nodes, docxInlineNode{
		kind: kind, start: f.line[start].start, innerStart: f.line[innerStart-1].end, innerEnd: f.line[innerEnd].start, end: f.line[end-1].end, arg: arg,
	})
}

// balanced dice si [from, to) no corta ningún formato ya resuelto: es
// htmlTagsWellNested de core sobre las etiquetas de ese tramo. Basta contar
// la profundidad, porque lo resuelto hasta aquí ya está bien anidado.
func (f *docxInlineFormats) balanced(from, to int) bool {
	depth := 0
	for _, t := range f.tags[from:to] {
		if depth += int(t); depth < 0 {
			return false
		}
	}
	return depth == 0
}

// each llama a found con cada match de re cuyos grupos de contenido no cortan
// un formato ya resuelto; los demás quedan literales, como en replaceFormat
// de core.
func (f *docxInlineFormats) each(re *regexp.Regexp, groups []int, found func(loc []int)) {
	for _, loc := range re.FindAllSubmatchIndex(f.text, -1) {
		if f.wellNested(loc, groups) {
			found(loc)
		}
	}
}

func (f *docxInlineFormats) wellNested(loc, groups []int) bool {
	return !slices.ContainsFunc(groups, func(g int) bool { return !f.balanced(loc[2*g], loc[2*g+1]) })
}

// eachEmphasis es each para la negrita y la cursiva, que en una cita pueden
// seguir en otra línea. El HTML lee cada línea por separado, y en
// "**a\nb**, **c**" pone en negrita la coma; aquí el énfasis empieza donde lo
// abrió el autor.
//
// Un asterisco suelto no se lleva así el énfasis de la línea que sigue: el que
// cruza un salto de línea tiene que abrir y cerrar como pide CommonMark
// (docxFlanking), y si no, se sigue buscando desde su apertura.
func (f *docxInlineFormats) eachEmphasis(p docxEmphasisPattern, groups []int, found func(loc []int)) {
	if bytes.IndexByte(f.text, '\n') < 0 {
		f.each(p.line, groups, found)
		return
	}
	var locs [][]int
	for pos := 0; ; {
		loc := p.lines.FindSubmatchIndex(f.text[pos:])
		if loc == nil {
			break
		}
		for i := range loc {
			loc[i] += pos
		}
		// Sin los caracteres de contexto que pide el patrón.
		start, end := loc[0], loc[1]
		if p.context {
			start, end = loc[3], loc[len(loc)-2]
		}
		ok := f.wellNested(loc, groups)
		if bytes.IndexByte(f.text[start:end], '\n') >= 0 {
			opens, _ := docxFlanking(f.reader.content, f.line[start].start)
			_, closes := docxFlanking(f.reader.content, f.line[end-1].start)
			ok = ok && opens && closes
			if !ok {
				for pos = start; f.text[pos] == '*'; pos++ {
				}
				continue
			}
		}
		if ok {
			locs = append(locs, loc)
		}
		pos = end
	}
	for _, loc := range locs {
		found(loc)
	}
}

// docxFlanking dice si los asteriscos que rodean s[i] pueden abrir y cerrar un
// énfasis según CommonMark (left- y right-flanking).
func docxFlanking(s string, i int) (opens, closes bool) {
	from, to := i, i+1
	for from > 0 && s[from-1] == '*' {
		from--
	}
	for to < len(s) && s[to] == '*' {
		to++
	}
	class := func(c rune, size int) (space, punct bool) {
		return size == 0 || unicode.IsSpace(c), size > 0 && (unicode.IsPunct(c) || unicode.IsSymbol(c))
	}
	spaceBefore, punctBefore := class(utf8.DecodeLastRuneInString(s[:from]))
	spaceAfter, punctAfter := class(utf8.DecodeRuneInString(s[to:]))
	opens = !spaceAfter && (!punctAfter || spaceBefore || punctBefore)
	closes = !spaceBefore && (!punctBefore || spaceAfter || punctAfter)
	return opens, closes
}

// delimiters corre las pasadas de resaltado, tachado, negrita y cursiva.
func (f *docxInlineFormats) delimiters() {
	pair := func(kind docxInlineKind) func(loc []int) {
		return func(loc []int) { f.add(kind, loc[0], loc[2], loc[3], loc[1], "") }
	}
	f.each(docxInlineHighlightPattern, []int{1}, pair(docxInlineMark))
	f.each(docxInlineStrikePattern, []int{1}, pair(docxInlineStrike))

	// Las tres formas de negrita con cursiva pegada van antes que la negrita
	// y la cursiva sueltas, que se llevarían dos de sus tres asteriscos.
	f.eachEmphasis(docxInlineBoldItalicPattern, []int{2}, func(loc []int) {
		a, b := loc[4], loc[5]
		f.add(docxInlineBold, a-3, a-1, b+1, b+3, "")
		f.add(docxInlineItalic, a-1, a, b, b+1, "")
	})
	f.eachEmphasis(docxInlineItalicEndsBoldPattern, []int{2, 3}, func(loc []int) {
		a, b := loc[6], loc[7]
		f.add(docxInlineBold, loc[4]-2, loc[4], b+1, b+3, "")
		f.add(docxInlineItalic, a-1, a, b, b+1, "")
	})
	f.eachEmphasis(docxInlineItalicStartsBoldPattern, []int{2, 3}, func(loc []int) {
		a, b := loc[4], loc[5]
		f.add(docxInlineBold, a-3, a-1, loc[7], loc[7]+2, "")
		f.add(docxInlineItalic, a-1, a, b, b+1, "")
	})
	f.eachEmphasis(docxInlineBoldPattern, []int{1}, pair(docxInlineBold))
	f.eachEmphasis(docxInlineItalicPattern, []int{1}, pair(docxInlineItalic))
}

// brackets corre las pasadas de [texto]{.clase} y [texto]{lang=xx}. Una clase
// que el HTML no conoce se resuelve igual (ver docxSpanStyle). Un tag inválido
// deja sus corchetes como texto, en vez de esconder el error del autor.
func (f *docxInlineFormats) brackets() {
	f.each(docxSpanTokenTextPattern, []int{1}, func(loc []int) {
		f.add(docxInlineSpan, loc[0], loc[2], loc[3], loc[1], string(f.text[loc[4]:loc[5]]))
	})
	f.each(renderer.InlineLangSpanPattern, []int{1}, func(loc []int) {
		if tag := string(f.text[loc[4]:loc[5]]); a11y.IsValidLangTag(tag) {
			f.add(docxInlineLang, loc[0], loc[2], loc[3], loc[1], tag)
		}
	})
}

// docxInlineTree arma los hijos de [from, to) con los nodos que siguen desde
// next. Un nodo dentro de un delimitador (un code span en el destino de un
// link) no se escribe.
func docxInlineTree(nodes []docxInlineNode, next *int, from, to int) []docxInlineNode {
	var out []docxInlineNode
	for *next < len(nodes) && nodes[*next].start < to {
		n := nodes[*next]
		*next++
		if n.start < from || n.end > to {
			continue
		}
		n.children = docxInlineTree(nodes, next, n.innerStart, n.innerEnd)
		out = append(out, n)
		from = n.end
	}
	return out
}

// code es el contenido del code span n. El salto forzado que cae en él es un
// espacio, como en el HTML.
func (n docxInlineNode) code(content string) string {
	return docxUnmark(strings.ReplaceAll(content[n.innerStart:n.innerEnd], "\\\n", "\\ "), "`", "\n")
}

// docxInlineText es el texto de content[from:to] sin sintaxis y en una línea,
// con los formatos nodes de ese tramo: el alt que el HTML le da a una imagen, o
// una entrada del índice. images dice si cuenta el alt de una imagen.
func docxInlineText(content string, nodes []docxInlineNode, from, to int, images bool) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(content[from:n.start])
		switch n.kind {
		case docxInlineCode:
			b.WriteString(n.code(content))
		case docxInlineLiteral, docxInlineBreak, docxInlineAutolink:
			b.WriteString(n.text)
		default:
			if images || n.kind != docxInlineImage {
				b.WriteString(docxInlineText(content, n.children, n.innerStart, n.innerEnd, images))
			}
		}
		from = n.end
	}
	b.WriteString(content[from:to])
	return b.String()
}

// docxLineBreak hace de salto de línea en el texto de una celda que se mide. No
// es "\n", que puede venir del valor de una {{variable}}.
const docxLineBreak = '\u2028'

// docxCellText es content sin las marcas de tachado y de resaltado y con sus
// entidades, saltos y ligas sueltas como se ven, para medir las columnas de una
// tabla. Las demás marcas se quedan: las quita quien mide.
func docxCellText(content string) string {
	nodes := docxParseInline(content)
	if len(nodes) == 0 {
		return content
	}
	var b strings.Builder
	from := 0
	put := func(start, end int, text string) {
		b.WriteString(content[from:start])
		b.WriteString(text)
		from = end
	}
	var walk func(nodes []docxInlineNode)
	walk = func(nodes []docxInlineNode) {
		for _, n := range nodes {
			switch n.kind {
			case docxInlineBreak:
				put(n.start, n.end, string(docxLineBreak))
			case docxInlineAutolink:
				put(n.start, n.end, n.text)
			case docxInlineLiteral:
				switch {
				case content[n.start] == '&':
					put(n.start, n.end, n.text)
				case n.text == "`":
					put(n.start, n.end, "\\`")
				}
			case docxInlineStrike, docxInlineMark:
				put(n.start, n.innerStart, "")
				walk(n.children)
				put(n.innerEnd, n.end, "")
			default:
				walk(n.children)
			}
		}
	}
	walk(nodes)
	b.WriteString(content[from:])
	return b.String()
}
