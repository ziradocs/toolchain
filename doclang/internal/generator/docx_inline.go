// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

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
	// docxInlineBlockedImage es la sintaxis de una imagen con el destino
	// bloqueado: no se escribe, y su alt queda como texto entre dos nodos de
	// estos. El primero lleva el destino en arg.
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
	docxInlineHighlightPattern        = regexp.MustCompile(`==(` + docxInlineEdge + `.*?)==`)
	docxInlineStrikePattern           = regexp.MustCompile(`~~(` + docxInlineEdge + `.*?)~~`)
	docxInlineBoldItalicPattern       = regexp.MustCompile(`(^|[^*])\*\*\*(` + docxInlineEdgeNoStar + `|` + docxInlineEdgeNoStar + `.*?[^*])\*\*\*($|[^*])`)
	docxInlineItalicEndsBoldPattern   = regexp.MustCompile(`(^|[^*])\*\*((?:` + docxInlineEdgeNoStar + `[^*]*)?)\*(` + docxInlineEdgeNoStar + `[^*\n]*)\*\*\*($|[^*])`)
	docxInlineItalicStartsBoldPattern = regexp.MustCompile(`(^|[^*])\*\*\*(` + docxInlineEdgeNoStar + `[^*\n]*)\*([^*]*)\*\*($|[^*])`)
	docxInlineBoldPattern             = regexp.MustCompile(`\*\*(` + docxInlineEdgeNoStar + `.*?)\*\*`)
	docxInlineItalicPattern           = regexp.MustCompile(`\*(` + docxInlineEdgeNoStar + `[^*\n]*)\*`)
	docxInlineMultilineBoldPattern    = regexp.MustCompile(`\*\*(` + docxInlineEdgeNoStar + `[^*]*)\*\*`)
	docxInlineMultilineItalicPattern  = regexp.MustCompile(`\*(` + docxInlineEdgeNoStar + `[^*]*)\*`)
)

// docxSpanTokenTextPattern reconoce un span con clase, `[texto]{.clase}`. Es
// una copia de inlineSpanPattern de core; el de idioma sí está exportado
// (renderer.InlineLangSpanPattern).
var docxSpanTokenTextPattern = regexp.MustCompile(`\[([^\[\]]+)\]\{\.([a-zA-Z0-9-]+)\}`)

// docxInlineFill ocupa el lugar de lo que ya se resolvió. Como las etiquetas
// y centinelas del HTML, no es espacio ni parte de ninguna sintaxis en línea.
const docxInlineFill = '#'

// docxInlineGone ocupa el lugar de la sintaxis que el HTML quita sin dejar
// nada. No es UTF-8 válido, así que no se confunde con texto del autor.
const docxInlineGone = 0xff

// docxInlineReader lleva las pasadas de docxParseInline. text es content, del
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
// de una pasada no se enciman, y las de links e imágenes usan un solo
// linkScanner.
func docxParseInline(content string) []docxInlineNode {
	if !strings.ContainsAny(content, "*~[`") {
		return nil
	}
	r := &docxInlineReader{content: content, tags: make([]int8, len(content))}

	// El código y los destinos son literales: los formatos no los ven.
	codeSpans := markdownCodeSpans(content)
	noDestinations := docxMaskLinkDestinations(content)
	r.text = []byte(noDestinations)
	for _, sp := range codeSpans {
		// Un formato de una sola línea tampoco cruza el salto de un código.
		r.fill(sp[0], sp[1], true)
		a, b := codeSpanContentBounds(content, sp[0], sp[1])
		r.nodes = append(r.nodes, docxInlineNode{kind: docxInlineCode, start: sp[0], end: sp[1], innerStart: a, innerEnd: b})
	}
	r.text = []byte(docxMaskEscapes(string(r.text)))

	r.formats()
	r.brackets()

	// Los links y las imágenes sí leen los destinos.
	for i := range r.text {
		if noDestinations[i] != content[i] {
			r.text[i] = content[i]
		} else if r.text[i] == docxInlineEscaped {
			r.text[i] = docxInlineFill
		}
	}
	for _, sp := range codeSpans {
		r.fill(sp[0], sp[1], false)
	}
	r.images()
	r.links()

	slices.SortFunc(r.nodes, func(a, b docxInlineNode) int { return a.start - b.start })
	next := 0
	return r.tree(&next, 0, len(content))
}

func (r *docxInlineReader) fill(from, to int, keepNewlines bool) {
	for i := from; i < to; i++ {
		if !keepNewlines || r.text[i] != '\n' {
			r.text[i] = docxInlineFill
		}
	}
}

// wrap resuelve un par de delimitadores: [start, innerStart) y [innerEnd, end).
func (r *docxInlineReader) wrap(start, innerStart, innerEnd, end int) {
	r.fill(start, innerStart, false)
	r.fill(innerEnd, end, false)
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
		if !slices.ContainsFunc(groups, func(g int) bool { return !r.balanced(loc[2*g], loc[2*g+1]) }) {
			found(loc)
		}
	}
}

// formats corre las pasadas de resaltado, tachado, negrita y cursiva.
func (r *docxInlineReader) formats() {
	pair := func(re *regexp.Regexp, kind docxInlineKind) {
		r.each(re, []int{1}, func(loc []int) {
			r.add(docxInlineNode{kind: kind, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1]})
		})
	}
	// El resaltado sale con sus "==" (#283), pero decide, como en el HTML, qué
	// formatos se cruzan con él.
	r.each(docxInlineHighlightPattern, []int{1}, func(loc []int) { r.wrap(loc[0], loc[2], loc[3], loc[1]) })
	pair(docxInlineStrikePattern, docxInlineStrike)
	stars := bytes.Clone(r.text)

	// Las tres formas de negrita con cursiva pegada van antes que la negrita
	// y la cursiva sueltas, que se llevarían dos de sus tres asteriscos.
	r.each(docxInlineBoldItalicPattern, []int{2}, func(loc []int) {
		a, b := loc[4], loc[5]
		r.add(docxInlineNode{kind: docxInlineBold, start: a - 3, innerStart: a - 1, innerEnd: b + 1, end: b + 3})
		r.add(docxInlineNode{kind: docxInlineItalic, start: a - 1, innerStart: a, innerEnd: b, end: b + 1})
	})
	r.each(docxInlineItalicEndsBoldPattern, []int{2, 3}, func(loc []int) {
		a, b := loc[6], loc[7]
		r.add(docxInlineNode{kind: docxInlineBold, start: loc[4] - 2, innerStart: loc[4], innerEnd: b + 1, end: b + 3})
		r.add(docxInlineNode{kind: docxInlineItalic, start: a - 1, innerStart: a, innerEnd: b, end: b + 1})
	})
	r.each(docxInlineItalicStartsBoldPattern, []int{2, 3}, func(loc []int) {
		a, b := loc[4], loc[5]
		r.add(docxInlineNode{kind: docxInlineBold, start: a - 3, innerStart: a - 1, innerEnd: loc[7], end: loc[7] + 2})
		r.add(docxInlineNode{kind: docxInlineItalic, start: a - 1, innerStart: a, innerEnd: b, end: b + 1})
	})
	pair(docxInlineBoldPattern, docxInlineBold)
	pair(docxInlineItalicPattern, docxInlineItalic)

	// El HTML lee por separado cada línea de una cita y deja literal un
	// énfasis que sigue en la otra; el DOCX siempre lo ha escrito, si no lleva
	// otro adentro, y aquí lo toma de lo que las pasadas de arriba dejaron.
	if !strings.Contains(r.content, "\n") {
		return
	}
	multiline := func(re *regexp.Regexp, kind docxInlineKind) {
		r.each(re, []int{1}, func(loc []int) {
			if bytes.IndexByte(r.text[loc[2]:loc[3]], '\n') >= 0 && bytes.IndexByte(stars[loc[2]:loc[3]], '*') < 0 {
				r.add(docxInlineNode{kind: kind, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1]})
				// Una cursiva sí envuelve la negrita de esta pasada: ***a\nb***.
				copy(stars[loc[0]:loc[2]], r.text[loc[0]:loc[2]])
				copy(stars[loc[3]:loc[1]], r.text[loc[3]:loc[1]])
			}
		})
	}
	multiline(docxInlineMultilineBoldPattern, docxInlineBold)
	multiline(docxInlineMultilineItalicPattern, docxInlineItalic)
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

// images corre la pasada de ![alt](destino), antes que la de links: en
// [![alt](img.png)](url) la etiqueta es la imagen entera y el destino es url.
func (r *docxInlineReader) images() {
	if !strings.Contains(r.content, "![") {
		return
	}
	next := docxScanInlineImages(string(r.text))
	for pos := 0; pos < len(r.text); {
		loc := next(pos)
		if loc == nil {
			return
		}
		pos = loc[1]
		if !r.balanced(loc[2], loc[3]) {
			continue
		}
		if dest := docxImageDestPath(r.content[loc[4]:loc[5]]); docxLinkBlocked(dest) {
			// El HTML quita la sintaxis y deja el alt, con su formato, como
			// si no hubiera imagen.
			for i := loc[0]; i < loc[1]; i++ {
				if i < loc[2] || i >= loc[3] {
					r.text[i] = docxInlineGone
				}
			}
			r.nodes = append(r.nodes,
				docxInlineNode{kind: docxInlineBlockedImage, start: loc[0], innerStart: loc[2], innerEnd: loc[2], end: loc[2], arg: dest},
				docxInlineNode{kind: docxInlineBlockedImage, start: loc[3], innerStart: loc[1], innerEnd: loc[1], end: loc[1]})
			continue
		}
		n := docxInlineNode{kind: docxInlineImage, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1], arg: r.content[loc[4]:loc[5]]}
		r.add(n)
		// Para los links la imagen es una sola pieza.
		r.fill(n.start, n.end, false)
		clear(r.tags[n.start:n.end])
	}
}

// links corre la pasada de [texto](destino).
func (r *docxInlineReader) links() {
	if !strings.Contains(r.content, "](") {
		return
	}
	scan := newLinkScanner(string(r.text), false)
	for pos := 0; pos < len(r.text); {
		loc, _ := scan.find(pos)
		if loc == nil {
			return
		}
		if bytes.Count(r.text[loc[2]:loc[3]], []byte{docxInlineGone}) == loc[3]-loc[2] {
			// Una etiqueta vacía no es un link.
			pos = loc[3]
			continue
		}
		pos = loc[1]
		// Un formato que empieza en el destino y termina después cortaría el
		// link: el destino de [[a]{.kbd}](x*y) z* no se tapó, porque hasta
		// que se resuelve el span no hay link.
		if r.balanced(loc[2], loc[3]) && r.balanced(loc[3], loc[1]) {
			r.add(docxInlineNode{kind: docxInlineLink, start: loc[0], innerStart: loc[2], innerEnd: loc[3], end: loc[1], arg: r.content[loc[4]:loc[5]]})
		}
	}
}

// tree arma los hijos de [from, to) con los nodos que siguen desde next. Un
// nodo dentro de un delimitador (una imagen en el destino de un link) no se
// escribe.
func (r *docxInlineReader) tree(next *int, from, to int) []docxInlineNode {
	var out []docxInlineNode
	for *next < len(r.nodes) && r.nodes[*next].start < to {
		n := r.nodes[*next]
		*next++
		if n.start < from || n.end > to {
			continue
		}
		n.children = r.tree(next, n.innerStart, n.innerEnd)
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
