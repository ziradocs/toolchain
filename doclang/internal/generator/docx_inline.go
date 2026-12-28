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
	"go.ziradocs.com/core/v2/renderer"
)

// Lectura del Markdown en línea para el DOCX.
//
// El HTML (processInlineFormats en core/renderer/sanitizer.go) no lee la línea
// de izquierda a derecha: corre una pasada por formato, en un orden fijo, y
// cada una deja literal el match que cruza una etiqueta que ya puso otra. De
// ahí salen las combinaciones: en "*el **viejo** plan*" la negrita se resuelve
// antes que la cursiva, y la cursiva la envuelve entera. docxParseInline corre
// las mismas pasadas en el mismo orden, pero en vez de insertar etiquetas
// anota rangos sobre la fuente, y devuelve el árbol que
// (*DOCXGenerator).writeInline convierte en runs.
//
// En una cosa no sigue al HTML: en "[Plan Básico*](b) y [Plan Pro*](p)" el HTML
// abre la cursiva en una etiqueta y la cierra en la otra, y pierde los dos
// links. Aquí los links y las imágenes se leen antes (docxInlineUnits) y las
// pasadas corren aparte en cada etiqueta y en lo de afuera, donde el link es
// una sola pieza: un formato lo contiene entero o queda entero en su etiqueta,
// como en CommonMark.
//
// Antes cada formato era un patrón suelto y ganaba el que empezaba primero:
// "***ambos***" salía con asteriscos a la vista y la etiqueta de un link no
// llevaba formato (#390).

// docxInlineKind es el formato de un docxInlineNode.
type docxInlineKind int

const (
	docxInlineCode docxInlineKind = iota
	docxInlineStrike
	docxInlineBold
	docxInlineItalic
	docxInlineSpan // [texto]{.clase}; arg es la clase
	docxInlineLang // [texto]{lang=xx}; arg es el tag
	docxInlineImage
	docxInlineLink
	// docxInlineBlockedImage es una imagen con el destino bloqueado: se
	// escribe solo su alt, con su formato.
	docxInlineBlockedImage
)

// docxInlineNode es un formato en línea sobre content[start:end], con
// delimitadores; lo de adentro es content[innerStart:innerEnd], y children
// sus formatos, en orden y sin encimarse. arg es el destino de un link o una
// imagen (el de la imagen, con su título), la clase o el tag.
type docxInlineNode struct {
	kind                 docxInlineKind
	start, end           int
	innerStart, innerEnd int
	arg                  string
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

// docxInlineGone ocupa el lugar de una imagen que el HTML quita sin dejar nada:
// bloqueada y sin alt. No es UTF-8 válido, así que no se confunde con texto del
// autor.
const docxInlineGone = 0xff

// docxInlineReader lleva las pasadas de docxParseInline sobre un tramo de la
// línea: una etiqueta, o lo que queda afuera de todas. text es content, del
// mismo largo, con lo resuelto tapado. tags marca dónde el HTML tendría una
// etiqueta: 1 donde empieza un delimitador de apertura y -1 donde empieza uno
// de cierre.
type docxInlineReader struct {
	content string
	text    []byte
	tags    []int8
	nodes   []docxInlineNode
}

// docxParseInline devuelve los formatos de content, en orden.
//
// Es lineal en el largo de content: el número de pasadas es fijo, los matches
// de una pasada no se enciman, las de links e imágenes usan un solo
// linkScanner, y una etiqueta solo puede ir adentro de otra (la de una imagen
// en la de un link).
func docxParseInline(content string) []docxInlineNode {
	if !strings.ContainsAny(content, "*~[`") {
		return nil
	}
	var nodes []docxInlineNode

	// El código y los destinos son literales: los formatos no los ven.
	codeSpans := markdownCodeSpans(content)
	noDestinations := docxMaskLinkDestinations(content)
	text := []byte(noDestinations)
	for _, sp := range codeSpans {
		// Un formato de una sola línea tampoco cruza el salto de un código.
		docxInlineCover(text, sp[0], sp[1], true)
		a, b := codeSpanContentBounds(content, sp[0], sp[1])
		nodes = append(nodes, docxInlineNode{kind: docxInlineCode, start: sp[0], end: sp[1], innerStart: a, innerEnd: b})
	}
	units := docxInlineUnits(content, noDestinations, text, codeSpans)
	nodes = append(nodes, units...)

	text = []byte(docxMaskEscapes(string(text)))
	// read corre las pasadas en [from, to); inside son sus links e imágenes.
	read := func(from, to int, inside []docxInlineNode) {
		r := &docxInlineReader{content: content[from:to], text: bytes.Clone(text[from:to])}
		for next := from; len(inside) > 0; inside = inside[1:] {
			u := inside[0]
			if u.start < next {
				continue // en la etiqueta de la anterior
			}
			// Los corchetes se quedan: [ver [a](url)]{.info} no es un span.
			docxInlineCover(r.text, u.start-from, u.end-from, false)
			r.text[u.innerStart-1-from], r.text[u.innerEnd-from] = '[', ']'
			next = u.end
		}
		if bytes.ContainsAny(r.text, "*~=[") {
			r.tags = make([]int8, len(r.text))
			r.formats()
			r.brackets()
		}
		for _, n := range r.nodes {
			n.start, n.innerStart, n.innerEnd, n.end = n.start+from, n.innerStart+from, n.innerEnd+from, n.end+from
			nodes = append(nodes, n)
		}
	}
	read(0, len(content), units)
	for i, u := range units {
		inside := units[i+1:]
		for k, v := range inside {
			if v.start >= u.innerEnd {
				inside = inside[:k]
				break
			}
		}
		read(u.innerStart, u.innerEnd, inside)
	}

	slices.SortFunc(nodes, func(a, b docxInlineNode) int { return a.start - b.start })
	next := 0
	return docxInlineTree(nodes, &next, 0, len(content))
}

// docxInlineUnits devuelve los links y las imágenes de content, en orden: los
// que el HTML reconoce si ningún formato se cruza con ellos. text es content
// con el código y los destinos tapados.
//
// Las imágenes van antes que los links: en [![alt](img.png)](url) la etiqueta
// es la imagen entera y el destino es url. Y antes que las dos van los spans,
// porque una etiqueta no lleva "]": [[k]{.kbd}](url) es un link solo cuando
// [k]{.kbd} ya se resolvió.
func docxInlineUnits(content, noDestinations string, text []byte, codeSpans [][]int) []docxInlineNode {
	if !strings.Contains(content, "](") {
		return nil
	}
	text = bytes.Clone(text)
	for _, loc := range docxSpanTokenTextPattern.FindAllIndex(text, -1) {
		docxInlineCover(text, loc[0], loc[1], false)
	}
	for _, loc := range renderer.InlineLangSpanPattern.FindAllSubmatchIndex(text, -1) {
		if a11y.IsValidLangTag(content[loc[4]:loc[5]]) {
			docxInlineCover(text, loc[0], loc[1], false)
		}
	}
	for i := range text {
		if noDestinations[i] != content[i] {
			text[i] = content[i]
		}
	}
	for _, sp := range codeSpans {
		docxInlineCover(text, sp[0], sp[1], false)
	}

	var units []docxInlineNode
	images := docxScanInlineImages(string(text))
	for pos := 0; strings.Contains(content, "!["); {
		loc := images(pos)
		if loc == nil {
			break
		}
		n := docxInlineNode{kind: docxInlineImage, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1], arg: content[loc[4]:loc[5]]}
		docxInlineCover(text, n.start, n.end, false)
		if dest := docxImageDestPath(n.arg); docxLinkBlocked(dest) {
			n.kind, n.arg = docxInlineBlockedImage, dest
			if n.innerStart == n.innerEnd {
				copy(text[n.start:n.end], bytes.Repeat([]byte{docxInlineGone}, n.end-n.start))
			}
		}
		units = append(units, n)
		pos = n.end
	}
	links := newLinkScanner(string(text), false)
	for pos := 0; pos < len(text); {
		loc, _ := links.find(pos)
		if loc == nil {
			break
		}
		if bytes.Count(text[loc[2]:loc[3]], []byte{docxInlineGone}) == loc[3]-loc[2] {
			// Una etiqueta vacía no es un link.
			pos = loc[3]
			continue
		}
		pos = loc[1]
		units = append(units, docxInlineNode{kind: docxInlineLink, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1], arg: content[loc[4]:loc[5]]})
	}
	slices.SortFunc(units, func(a, b docxInlineNode) int { return a.start - b.start })
	return units
}

// docxInlineCover tapa text[from:to].
func docxInlineCover(text []byte, from, to int, keepNewlines bool) {
	for i := from; i < to; i++ {
		if !keepNewlines || text[i] != '\n' {
			text[i] = docxInlineFill
		}
	}
}

// wrap resuelve un par de delimitadores: [start, innerStart) y [innerEnd, end).
func (r *docxInlineReader) wrap(start, innerStart, innerEnd, end int) {
	docxInlineCover(r.text, start, innerStart, false)
	docxInlineCover(r.text, innerEnd, end, false)
	r.tags[start], r.tags[innerEnd] = 1, -1
}

func (r *docxInlineReader) add(n docxInlineNode) {
	r.wrap(n.start, n.innerStart, n.innerEnd, n.end)
	r.nodes = append(r.nodes, n)
}

// balanced dice si [from, to) no corta ningún formato ya resuelto: es
// htmlTagsWellNested de core sobre las etiquetas de ese tramo. Basta contar
// la profundidad, porque lo resuelto hasta aquí ya está bien anidado.
func (r *docxInlineReader) balanced(from, to int) bool {
	depth := 0
	for _, t := range r.tags[from:to] {
		if depth += int(t); depth < 0 {
			return false
		}
	}
	return depth == 0
}

// each llama a found con cada match de re cuyos grupos de contenido no cortan
// un formato ya resuelto; los demás quedan literales, como en replaceFormat
// de core.
func (r *docxInlineReader) each(re *regexp.Regexp, groups []int, found func(loc []int)) {
	for _, loc := range re.FindAllSubmatchIndex(r.text, -1) {
		if r.wellNested(loc, groups) {
			found(loc)
		}
	}
}

func (r *docxInlineReader) wellNested(loc, groups []int) bool {
	return !slices.ContainsFunc(groups, func(g int) bool { return !r.balanced(loc[2*g], loc[2*g+1]) })
}

// eachEmphasis es each para la negrita y la cursiva, que en una cita pueden
// seguir en otra línea. El HTML lee cada línea por separado, y en
// "**a\nb**, **c**" pone en negrita la coma; aquí el énfasis empieza donde lo
// abrió el autor.
//
// Un asterisco suelto no se lleva así el énfasis de la línea que sigue: el que
// cruza un salto de línea tiene que abrir y cerrar como pide CommonMark
// (docxFlanking), y si no, se sigue buscando desde su apertura.
func (r *docxInlineReader) eachEmphasis(p docxEmphasisPattern, groups []int, found func(loc []int)) {
	if !strings.Contains(r.content, "\n") {
		r.each(p.line, groups, found)
		return
	}
	var locs [][]int
	for pos := 0; ; {
		loc := p.lines.FindSubmatchIndex(r.text[pos:])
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
		ok := r.wellNested(loc, groups)
		if bytes.IndexByte(r.text[start:end], '\n') >= 0 {
			opens, _ := docxFlanking(r.content, start)
			_, closes := docxFlanking(r.content, end-1)
			ok = ok && opens && closes
			if !ok {
				for pos = start; r.text[pos] == '*'; pos++ {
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

// formats corre las pasadas de resaltado, tachado, negrita y cursiva.
func (r *docxInlineReader) formats() {
	pair := func(kind docxInlineKind) func(loc []int) {
		return func(loc []int) {
			r.add(docxInlineNode{kind: kind, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1]})
		}
	}
	// El resaltado sale con sus "==" (#283), pero decide, como en el HTML, qué
	// formatos se cruzan con él.
	r.each(docxInlineHighlightPattern, []int{1}, func(loc []int) { r.wrap(loc[0], loc[2], loc[3], loc[1]) })
	r.each(docxInlineStrikePattern, []int{1}, pair(docxInlineStrike))

	// Las tres formas de negrita con cursiva pegada van antes que la negrita
	// y la cursiva sueltas, que se llevarían dos de sus tres asteriscos.
	r.eachEmphasis(docxInlineBoldItalicPattern, []int{2}, func(loc []int) {
		a, b := loc[4], loc[5]
		r.add(docxInlineNode{kind: docxInlineBold, start: a - 3, innerStart: a - 1, innerEnd: b + 1, end: b + 3})
		r.add(docxInlineNode{kind: docxInlineItalic, start: a - 1, innerStart: a, innerEnd: b, end: b + 1})
	})
	r.eachEmphasis(docxInlineItalicEndsBoldPattern, []int{2, 3}, func(loc []int) {
		a, b := loc[6], loc[7]
		r.add(docxInlineNode{kind: docxInlineBold, start: loc[4] - 2, innerStart: loc[4], innerEnd: b + 1, end: b + 3})
		r.add(docxInlineNode{kind: docxInlineItalic, start: a - 1, innerStart: a, innerEnd: b, end: b + 1})
	})
	r.eachEmphasis(docxInlineItalicStartsBoldPattern, []int{2, 3}, func(loc []int) {
		a, b := loc[4], loc[5]
		r.add(docxInlineNode{kind: docxInlineBold, start: a - 3, innerStart: a - 1, innerEnd: loc[7], end: loc[7] + 2})
		r.add(docxInlineNode{kind: docxInlineItalic, start: a - 1, innerStart: a, innerEnd: b, end: b + 1})
	})
	r.eachEmphasis(docxInlineBoldPattern, []int{1}, pair(docxInlineBold))
	r.eachEmphasis(docxInlineItalicPattern, []int{1}, pair(docxInlineItalic))
}

// brackets corre las pasadas de [texto]{.clase} y [texto]{lang=xx}. Una clase
// que el HTML no conoce se resuelve igual (ver docxSpanStyle), y un tag
// inválido también, pero con sus corchetes adentro, porque se escriben.
func (r *docxInlineReader) brackets() {
	r.each(docxSpanTokenTextPattern, []int{1}, func(loc []int) {
		r.add(docxInlineNode{kind: docxInlineSpan, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1], arg: r.content[loc[4]:loc[5]]})
	})
	r.each(renderer.InlineLangSpanPattern, []int{1}, func(loc []int) {
		n := docxInlineNode{kind: docxInlineLang, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1], arg: r.content[loc[4]:loc[5]]}
		if docxInvalidLang(n) {
			n.innerStart, n.innerEnd = n.start, n.end
			r.nodes = append(r.nodes, n)
			return
		}
		r.add(n)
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

// docxInlineEscaped es lo que docxMaskEscapes pone en lugar de un delimitador
// escapado.
const docxInlineEscaped = 0x1a

// docxMaskEscapes devuelve s, del mismo largo, con el carácter de cada escape
// de delimitador (`\*`, `\=`, `\~`) cambiado por un byte de control que
// ningún patrón reconoce: ahí se buscan los formatos, y el texto de cada run
// sigue saliendo de s. Es la regla de core
// (escapeInlineDelimiters en core/renderer/sanitizer.go): `\\` es una barra
// escrita a mano y se deja con el carácter que la sigue, y `\_` no es un
// escape porque `_` no es delimitador en este dialecto.
func docxMaskEscapes(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	b := []byte(s)
	for i := 0; i+1 < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		switch b[i+1] {
		case '*', '=', '~':
			b[i+1] = docxInlineEscaped
			i++
		case '\\':
			i++
		}
	}
	return string(b)
}

// docxUnescapeDelimiters quita la barra de cada escape de delimitador en el
// texto de una run de relleno, con la misma lectura que docxMaskEscapes. Un
// code span no pasa por acá: ahí la barra se ve, como en el HTML.
func docxUnescapeDelimiters(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '*', '=', '~':
				b.WriteByte(s[i+1])
				i++
				continue
			case '\\':
				b.WriteString(`\\`)
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// docxMaskLinkDestinations es maskLinkDestinations con los code spans del
// DOCX (markdownCodeSpans): lo que los formatos no pueden ver. En el HTML el
// destino y el título son literales, como en CommonMark.
func docxMaskLinkDestinations(s string) string {
	return maskLinkDestinations(s, markdownCodeSpans)
}

// docxInlineText es el texto de content[from:to] sin sintaxis, con los
// formatos nodes de ese tramo: el alt que el HTML le da a una imagen.
func docxInlineText(content string, nodes []docxInlineNode, from, to int) string {
	var b strings.Builder
	for _, n := range nodes {
		b.WriteString(docxUnescapeDelimiters(content[from:n.start]))
		if n.kind == docxInlineCode {
			b.WriteString(content[n.innerStart:n.innerEnd])
		} else {
			b.WriteString(docxInlineText(content, n.children, n.innerStart, n.innerEnd))
		}
		from = n.end
	}
	b.WriteString(docxUnescapeDelimiters(content[from:to]))
	return b.String()
}

// docxDropStrike es content sin los `~~` que el DOCX escribe como tachado:
// lo que se ve, para medir las columnas de una tabla.
func docxDropStrike(content string) string {
	if !strings.Contains(content, "~~") {
		return content
	}
	var b strings.Builder
	from := 0
	skip := func(start, end int) {
		b.WriteString(content[from:start])
		from = end
	}
	var walk func(nodes []docxInlineNode)
	walk = func(nodes []docxInlineNode) {
		for _, n := range nodes {
			if n.kind == docxInlineStrike {
				skip(n.start, n.innerStart)
			}
			walk(n.children)
			if n.kind == docxInlineStrike {
				skip(n.innerEnd, n.end)
			}
		}
	}
	walk(docxParseInline(content))
	b.WriteString(content[from:])
	return b.String()
}
