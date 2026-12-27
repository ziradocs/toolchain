// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/internal/fence"
)

// El Markdown en línea de un documento. Un documento es Markdown común, así
// que además de los formatos lee comentarios, <br>, ligas sueltas y por
// referencia, entidades y todas las diagonales de escape (paquete inline). Una
// presentación se dibuja como siempre, con processInlineFormats.
//
// Lo que se dibuja como documento lo dice el mapa de variables (isDocument), que
// ya llega a todos los renderers y a los que llenan los campos *HTML del AST.

// documentMarker marca un mapa de variables: el texto es de un documento. Lleva
// las ligas por referencia que define. Igual que literalCodeMarker, no se
// puede poner desde un frontmatter.
type documentMarker struct {
	links *inline.Document
}

const documentKey = "\xffdocument"

// withDocument devuelve una copia de variables marcada como de un documento con
// esas ligas.
func withDocument(variables map[string]interface{}, links *inline.Document) map[string]interface{} {
	marked := make(map[string]interface{}, len(variables)+1)
	for k, v := range variables {
		marked[k] = v
	}
	marked[documentKey] = documentMarker{links}
	return marked
}

// documentOnly son las marcas de variables sin sus valores, para un texto que ya
// los trae.
func documentOnly(variables map[string]interface{}) map[string]interface{} {
	marks := map[string]interface{}{}
	for _, key := range []string{documentKey, literalCodeKey} {
		if mark, ok := variables[key]; ok {
			marks[key] = mark
		}
	}
	return marks
}

// isDocument dice si el texto es de un documento. La opción de código literal
// es sólo de documentos, así que también lo dice: un generador que dibuja un
// elemento suelto con ella no tiene que marcar nada más.
func isDocument(variables map[string]interface{}) bool {
	_, ok := variables[documentKey].(documentMarker)
	return ok || isLiteralCode(variables)
}

// documentSource es la fuente de un campo sin comentarios y con las ligas por
// referencia resueltas, antes de sustituir las {{variables}}. En una
// presentación es el mismo texto.
func documentSource(text string, variables map[string]interface{}, kind inline.Kind) string {
	if !isDocument(variables) {
		return text
	}
	marker, _ := variables[documentKey].(documentMarker)
	return marker.links.Source(text, kind)
}

// proseHTML es el HTML de unas líneas de prosa con las variables ya sustituidas.
func proseHTML(lines []string, document bool) string {
	if !document {
		return inlineLines(lines, ProcessInlineMarkdownSecureLine)
	}
	inFence := fence.Prose(lines)
	if inFence == nil {
		return inlineLines(documentLines(lines), documentInlineHTML)
	}
	// Dentro de una cerca el texto se queda como está escrito.
	var units []string
	var literal []bool
	for i := 0; i < len(lines); {
		j := i
		for j < len(lines) && inFence[j] == inFence[i] {
			j++
		}
		part := lines[i:j]
		if !inFence[i] {
			part = documentLines(part)
		}
		for _, unit := range part {
			units, literal = append(units, unit), append(literal, inFence[i])
		}
		i = j
	}
	i := -1
	return inlineLines(units, func(line string) string {
		// inlineLines salta las líneas en blanco.
		for i++; strings.TrimSpace(units[i]) == ""; i++ {
		}
		return lineHTML(line, !literal[i])
	})
}

// lineHTML es el HTML de un texto de una sola línea: un título, un encabezado.
func lineHTML(text string, document bool) string {
	if document {
		return documentInlineHTML(text)
	}
	return ProcessInlineMarkdownSecureLine(text)
}

// documentLines junta las líneas que une un salto forzado, para que un formato
// pueda empezar en una y terminar en la otra.
func documentLines(lines []string) []string {
	var out []string
	for i := 0; i < len(lines); {
		unit := []string{strings.TrimLeft(lines[i], " \t")}
		for i++; i < len(lines) && inline.HardBreak(lines[i-1]) && strings.TrimSpace(lines[i]) != ""; i++ {
			unit = append(unit, strings.TrimSpace(lines[i]))
		}
		out = append(out, strings.Join(unit, "\n"))
	}
	return out
}

func documentInlineHTML(text string) string { return documentInline(text, nil) }

// piece es lo que documentInline ya dibujó: código, un salto, una imagen o una
// liga. En el texto lo representa un centinela <zdXn/>, que las pasadas de
// formato toman por una etiqueta vacía. X es 'c', 'b', 'e', 'u' (una liga
// suelta) o 'a' (una con etiqueta). El último lleva además un "]", para que un
// [span]{.clase} no la pueda abarcar, como en una presentación.
type piece struct {
	html string
	// inner es el texto de una liga, lo que queda de ella dentro de otra.
	inner string
	// plain es el texto sin formato, para un alt.
	plain string
}

var (
	pieceMark = regexp.MustCompile(`<zd[a-z](\d+)\]?/>`)
	// innerLinkMark es una liga suelta ya dibujada.
	innerLinkMark = regexp.MustCompile(`<zdu(\d+)/>`)

	// La etiqueta de una liga puede llevar un par de corchetes adentro, que es
	// lo que hace falta para `[[Ctrl]{.kbd}](url)`. El destino es <zdln]/>.
	// Tras una imagen se descartan los atributos de una de bloque
	// (inlineAttrsBody), como en una presentación.
	documentImagePattern = regexp.MustCompile(`!\[((?:[^\[\]]|\[[^\[\]]*\])*)\]<zdl(\d+)\]/>(` + inlineAttrsBody + `)?`)
	documentLinkPattern  = regexp.MustCompile(`\[((?:[^\[\]]|\[[^\[\]]*\])+)\]<zdl(\d+)\]/>`)
	destinationMark      = regexp.MustCompile(`<zdl(\d+)\]/>`)

	// charMark es un carácter que no abre ni cierra nada: el de un escape o el de
	// una entidad. EscapeHTML escribe así el apóstrofo.
	charMark = regexp.MustCompile(`&#(\d+);`)
)

// documentInline es el HTML de una unidad de Markdown de un documento, sin
// escapar: una línea, con las que le siguen por un salto forzado. record, si no
// es nil, recibe cada liga e imagen con destino.
//
// Primero se aparta lo que es literal, luego se dibujan las imágenes y las
// ligas, y al final los formatos, por separado dentro de cada liga y fuera de
// ellas. Así un formato contiene la liga entera o queda en su texto, y nunca
// la cruza.
func documentInline(text string, record func(InlineLink)) string {
	tokens := inline.Scan(text, inline.Line)
	if len(tokens) == 0 {
		return inlineFormats(EscapeHTML(text))
	}
	d := documentPieces{record: record}
	var b strings.Builder
	last := 0
	for _, tok := range tokens {
		source := text[tok.Start:tok.End]
		b.WriteString(EscapeHTML(text[last:tok.Start]))
		last = tok.End
		switch tok.Kind {
		case inline.Comment:
			// Llega aquí sólo desde el valor de una {{variable}}.
		case inline.Code:
			code := commonMarkCodeSpanContent(EscapeHTML(tok.Text))
			b.WriteString(d.hide('c', piece{html: "<code>" + code + "</code>", plain: code}))
		case inline.Break:
			b.WriteString(d.hide('b', piece{html: "<br>", plain: " "}))
		case inline.Escape, inline.Entity:
			b.WriteString(literalChars(tok.Text))
		case inline.Autolink:
			shown := EscapeHTML(tok.Text)
			url := SanitizeURL(tok.URL)
			if url == "" {
				b.WriteString(EscapeHTML(source))
				continue
			}
			b.WriteString(d.hide('u', piece{html: `<a href="` + url + `">` + shown + `</a>`, inner: shown, plain: shown}))
		case inline.Destination:
			d.destinations = append(d.destinations, source)
			fmt.Fprintf(&b, "<zdl%d]/>", len(d.destinations)-1)
		}
	}
	b.WriteString(EscapeHTML(text[last:]))
	out := b.String()

	if len(d.destinations) > 0 {
		out = documentImagePattern.ReplaceAllStringFunc(out, d.image)
		out = documentLinkPattern.ReplaceAllStringFunc(out, d.link)
		// Un destino sin su etiqueta es texto.
		out = destinationMark.ReplaceAllStringFunc(out, func(m string) string {
			return EscapeHTML(d.destinations[markIndex(destinationMark, m)])
		})
	}
	out = d.expand(inlineFormats(out))
	return charMark.ReplaceAllStringFunc(out, func(m string) string {
		return EscapeHTML(string(rune(markIndex(charMark, m))))
	})
}

// documentPieces es el estado de una llamada a documentInline.
type documentPieces struct {
	pieces       []piece
	destinations []string
	record       func(InlineLink)
}

func (d *documentPieces) hide(kind byte, p piece) string {
	d.pieces = append(d.pieces, p)
	end := "/>"
	if kind == 'a' {
		end = "]/>"
	}
	return "<zd" + string(kind) + strconv.Itoa(len(d.pieces)-1) + end
}

func markIndex(mark *regexp.Regexp, m string) int {
	i, _ := strconv.Atoi(mark.FindStringSubmatch(m)[1])
	return i
}

// expand cambia cada centinela por lo que se dibujó. Una pieza sólo lleva
// adentro otras anteriores, así que termina.
func (d *documentPieces) expand(text string) string {
	if !strings.Contains(text, "<zd") {
		return text
	}
	return pieceMark.ReplaceAllStringFunc(text, func(m string) string {
		return d.expand(d.pieces[markIndex(pieceMark, m)].html)
	})
}

// plain es un texto ya con formatos sin sus etiquetas.
func (d *documentPieces) plain(text string) string {
	text = pieceMark.ReplaceAllStringFunc(text, func(m string) string {
		return d.pieces[markIndex(pieceMark, m)].plain
	})
	return bracketTagRe.ReplaceAllString(text, "")
}

// destination lee el destino i: la dirección filtrada y escapada, y el atributo
// title.
func (d *documentPieces) destination(i int) (dest LinkDestination, url, title string) {
	dest, _ = ParseLinkDestination(d.destinations[i][1:])
	url = SanitizeURL(EscapeURLSpaces(DecodeLinkDestination(dest.Dest)))
	if dest.Title != "" {
		title = ` title="` + EscapeHTMLAttribute(DecodeLinkDestination(dest.Title)) + `"`
	}
	return dest, url, title
}

func (d *documentPieces) image(m string) string {
	parts := documentImagePattern.FindStringSubmatch(m)
	alt := d.plain(inlineFormats(parts[1]))
	i, _ := strconv.Atoi(parts[2])
	dest, url, title := d.destination(i)
	if d.record != nil {
		d.record(InlineLink{Image: true, Text: alt, Destination: dest.Dest, Dropped: url == "", Spaced: dest.Spaced, DroppedAttributes: parts[3] != ""})
	}
	if url == "" {
		return parts[1] + parts[3]
	}
	return d.hide('e', piece{html: `<img src="` + url + `" alt="` + NormalizeAttributeWhitespace(alt) + `"` + title + `>`, plain: alt})
}

func (d *documentPieces) link(m string) string {
	parts := documentLinkPattern.FindStringSubmatch(m)
	// Una liga suelta dentro de otra es sólo su texto.
	label := innerLinkMark.ReplaceAllStringFunc(parts[1], func(m string) string {
		return d.pieces[markIndex(innerLinkMark, m)].inner
	})
	inner := inlineFormats(label)
	i, _ := strconv.Atoi(parts[2])
	dest, url, title := d.destination(i)
	if d.record != nil {
		d.record(InlineLink{Text: d.expand(inner), Destination: dest.Dest, Dropped: url == "", Spaced: dest.Spaced})
	}
	html := inner
	if url != "" {
		html = `<a href="` + url + `"` + title + `>` + inner + `</a>`
	}
	return d.hide('a', piece{html: html, inner: inner, plain: d.plain(inner)})
}

// literalChars escribe s como referencias de carácter, que ninguna pasada
// reconoce como delimitador.
func literalChars(s string) string {
	var b strings.Builder
	for _, r := range s {
		b.WriteString("&#" + strconv.Itoa(int(r)) + ";")
	}
	return b.String()
}

var imageAltPattern = regexp.MustCompile(`<img [^>]*?alt="([^"]*)"[^>]*>`)

// documentTitleText es el texto de un título, escapado y sin sus marcas ni sus
// ligas, para los lugares que lo repiten fuera del cuerpo: el índice, el
// <title> y el encabezado de página. Es el título que dibuja BlockTitleHTML
// sin sus etiquetas, así que dicen lo mismo.
func documentTitleText(title string, variables map[string]interface{}) string {
	html := BlockTitleHTML(title, headingVariables(variables))
	html = strings.ReplaceAll(html, "<br>", " ")
	html = imageAltPattern.ReplaceAllString(html, "$1")
	return strings.Join(strings.Fields(bracketTagRe.ReplaceAllString(html, "")), " ")
}

var linkTagPattern = regexp.MustCompile(`</?a\b[^>]*>`)

// tocHeadingHTML es el HTML de un encabezado para el índice, donde va dentro de
// una liga y en un renglón: con sus formatos, sin ligas ni saltos.
func tocHeadingHTML(html string) string {
	return linkTagPattern.ReplaceAllString(strings.ReplaceAll(html, "<br>", " "), "")
}

// oddBackslashes dice si s termina en una diagonal que escapa lo que sigue.
func oddBackslashes(s string) bool {
	return (len(s)-len(strings.TrimRight(s, `\`)))%2 == 1
}
