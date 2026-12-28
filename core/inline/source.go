// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"bytes"
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/internal/doctext"
	"go.ziradocs.com/core/v2/internal/inlinelink"
)

// StripComments returns text without its HTML comments. The space that
// separated one from the text goes with it, and so does a line that held
// nothing else. A comment in code or in the destination of a link stays.
func StripComments(text string, kind Kind) string {
	if !strings.Contains(text, "<!--") {
		return text
	}
	text, _ = stripComments(text, Scan(text, kind))
	return text
}

// stripComments quita los comentarios de tokens y devuelve los demás en su
// lugar nuevo.
func stripComments(text string, tokens []Token) (string, []Token) {
	var kept []Token
	out := make([]byte, 0, len(text))
	last := 0
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.Kind != Comment {
			shift := len(out) - last
			tok.Start, tok.End = tok.Start+shift, tok.End+shift
			kept = append(kept, tok)
			continue
		}
		// Los comentarios seguidos, con espacios entre ellos, son uno.
		start, end := tok.Start, skipSpace(text, tok.End)
		for i+1 < len(tokens) && tokens[i+1].Kind == Comment && tokens[i+1].Start == end {
			i++
			end = skipSpace(text, tokens[i].End)
		}
		out = append(out, text[last:start]...)
		before := len(out)
		for before > 0 && (out[before-1] == ' ' || out[before-1] == '\t') {
			before--
		}
		opens := before == 0 || out[before-1] == '\n'
		closes := end == len(text) || text[end] == '\n'
		switch {
		case opens && closes:
			// Sólo había comentarios: se va la línea entera. Si es la última,
			// se va con el salto, también forzado, que la separa de la
			// anterior.
			if end < len(text) {
				end++
			} else if before > 0 {
				before--
				if HardBreak(string(out[bytes.LastIndexByte(out[:before], '\n')+1 : before])) {
					before--
				}
			}
			out = out[:before]
		case closes:
			out = out[:before]
		case opens || before < len(out):
			// Ya hay un espacio antes, o es la sangría.
		default:
			end = tokens[i].End
		}
		// Un salto forzado llega hasta el texto que sigue.
		if n := len(kept) - 1; n >= 0 {
			kept[n].End = min(kept[n].End, len(out))
		}
		last = end
	}
	return string(append(out, text[last:]...)), kept
}

func skipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// Document is what the inline Markdown of a document needs to know about the
// rest of it: its link reference definitions. A nil *Document has none.
type Document struct {
	// links es el destino, con su título, de cada etiqueta, como se escribió.
	links map[string]string
	// used son las etiquetas que alguna liga usa. Sólo se llena en Read, y sólo si
	// hay definiciones que lo necesitan.
	used    map[string]bool
	reading bool
	// doubtful son las etiquetas cuya definición quizá es texto (isAddress): true
	// si es la que gana.
	doubtful map[string]bool
}

// Read collects the link reference definitions of doc. They count as
// paragraphs of a section, one definition per line: in a list, a quote, a
// `:::` block or a column they are text. When two have the same label the
// first one wins. One that no link uses and whose destination does not look
// like an address, `[Note]: important`, is text too.
func Read(doc *ast.AST) *Document {
	d := &Document{links: map[string]string{}, used: map[string]bool{}, doubtful: map[string]bool{}}
	if doc == nil {
		return d
	}
	paragraphs := map[*string]bool{}
	for i := range doc.ContentBlocks {
		for _, el := range doc.ContentBlocks[i].Elements {
			for _, def := range definitions(el) {
				paragraphs[&el.(*ast.TextElement).Content] = true
				_, defined := d.links[def.key]
				if !defined {
					d.links[def.key] = def.link
				}
				if !def.address {
					d.doubtful[def.key] = d.doubtful[def.key] || !defined
				}
			}
		}
	}
	if len(d.doubtful) == 0 {
		return d
	}
	d.reading = true
	doctext.Walk(doc, func(f doctext.Field) {
		if f.Role != doctext.Plain && !paragraphs[f.Text] {
			d.Source(*f.Text, Kind(f.Kind))
		}
	})
	d.reading = false
	for key, wins := range d.doubtful {
		if wins && !d.used[key] {
			delete(d.links, key)
		}
	}
	return d
}

// DefinitionText says whether el, an element of a section, holds only link
// reference definitions, and returns what is drawn of it: the lines that are
// text because no link uses them and they do not hold an address. It is "" for
// the usual definition, which is not drawn.
func (d *Document) DefinitionText(el ast.Element) (text string, ok bool) {
	defs := definitions(el)
	var lines []string
	for _, def := range defs {
		if !def.address && (d == nil || !d.used[def.key]) {
			lines = append(lines, def.line)
		}
	}
	return strings.Join(lines, "\n"), len(defs) > 0
}

type definition struct {
	line, key, link string
	// address dice si el destino parece una dirección.
	address bool
}

func definitions(el ast.Element) []definition {
	t, ok := el.(*ast.TextElement)
	if !ok || t.IsRawHTML || t.Level > 0 || !strings.Contains(t.Content, "]:") {
		return nil
	}
	var out []definition
	for _, line := range strings.Split(StripComments(t.Content, Lines), "\n") {
		def, ok := parseDefinition(line)
		if !ok {
			return nil
		}
		out = append(out, def)
	}
	return out
}

// DefinesLink says whether line is a link reference definition:
// `[label]: destination "title"`.
func DefinesLink(line string) bool {
	if !strings.Contains(line, "]:") {
		return false
	}
	_, ok := parseDefinition(StripComments(line, Line))
	return ok
}

func parseDefinition(line string) (definition, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") || strings.HasPrefix(line, "[^") {
		return definition{}, false
	}
	end := 1
	for ; end < len(line) && line[end] != ']'; end++ {
		if line[end] == '[' {
			return definition{}, false
		}
		if line[end] == '\\' {
			end++
		}
	}
	if end+1 >= len(line) || line[end+1] != ':' {
		return definition{}, false
	}
	key, link := doctext.LabelKey(line[1:end]), strings.TrimSpace(line[end+2:])
	if key == "" || link == "" {
		return definition{}, false
	}
	// Lo que sigue a los dos puntos es lo que va entre los paréntesis de una
	// liga: el destino y, si lo lleva, el título.
	p, ok := inlinelink.Scan(link + ")")
	if !ok || p.Spaced || p.Consumed != len(link)+1 {
		return definition{}, false
	}
	return definition{line, key, link, isAddress(strings.Trim(link[p.DestStart:p.DestEnd], "<>"))}, true
}

// addressPrefix es el principio de un destino que con seguridad es una dirección.
var addressPrefix = regexp.MustCompile(`(?i)^(?:(?:https?|ftp)://|mailto:|www\.|\.{0,2}/.)`)

// isAddress dice si dest, el destino de una definición, es con seguridad una
// dirección: una URL, una ruta que empieza con "/", "./" o "../", o el "#" solo
// de los comentarios `[//]: # (…)`. De lo demás no se puede saber: `N/A`,
// `#1234`, `01/02/2026` o `<pendiente>` son texto del autor, y ocultarlo cuando
// nadie usa la definición lo perdería sin aviso.
func isAddress(dest string) bool {
	return dest == "" || dest == "#" || addressPrefix.MatchString(dest)
}

// Source returns text, the source of one field of the document, without
// comments and with its reference links and images as inline ones. The title of
// a section keeps its text in the copy that Body returns, because its anchor
// comes from it: pass it here when drawing it.
func (d *Document) Source(text string, kind Kind) string {
	text = StripComments(text, kind)
	if d == nil || len(d.links) == 0 || !strings.Contains(text, "[") {
		return text
	}
	return d.inlineLinks(text, kind)
}

// inlineLinks cambia `[texto][x]`, `[x][]` y `[x]` por `[texto](destino)` si x
// está definida. Las imágenes van primero, como en el renderer, para que una
// pueda ir en el texto de una liga.
func (d *Document) inlineLinks(text string, kind Kind) string {
	// masked es text con lo que no abre ni cierra corchetes tapado, sin cambiar
	// los índices.
	masked := []byte(text)
	// opened[i] es el último "[" del texto antes de i, o -1.
	opened := make([]int, len(text)+1)
	cover := func(start, end int) {
		for i := start; i < end; i++ {
			masked[i] = 'x'
		}
	}
	destinations := map[int]int{}
	scanned := newScan(text, kind)
	for _, m := range scanned.math {
		// En una fórmula `a[1]` no es una liga.
		cover(m[0], m[1])
	}
	for _, tok := range scanned.tokens {
		if tok.Kind == Destination {
			destinations[tok.Start] = tok.End
		} else {
			cover(tok.Start, tok.End)
		}
	}
	opened[0] = -1
	for i, c := range masked {
		opened[i+1] = opened[i]
		if c == '[' {
			opened[i+1] = i
		}
	}
	type edit struct {
		start, end int
		link       string
	}
	var edits []edit
	for _, images := range []bool{true, false} {
		var open []int
		for i := 0; i < len(masked); i++ {
			switch masked[i] {
			case '\n':
				open = open[:0]
			case '[':
				open = append(open, i)
			case ']':
				if len(open) == 0 {
					continue
				}
				start := open[len(open)-1]
				open = open[:len(open)-1]
				image := start > 0 && masked[start-1] == '!'
				if images && !image {
					continue
				}
				end, link := d.reference(text, masked, start, i, opened[i] == start, destinations)
				if link != "" {
					edits = append(edits, edit{i + 1, end, "(" + link + ")"})
				}
				if end == 0 {
					continue
				}
				if image {
					start--
				} else if link != "" || destinations[i+1] > 0 {
					// Una liga no va dentro de otra.
					open = open[:0]
				}
				cover(start, end)
				i = end - 1
			}
		}
	}
	if len(edits) == 0 {
		return text
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var b strings.Builder
	last := 0
	for _, e := range edits {
		b.WriteString(text[last:e.start])
		b.WriteString(e.link)
		last = e.end
	}
	b.WriteString(text[last:])
	return b.String()
}

// reference lee lo que sigue al "]" en text[at], que cierra el "[" de start.
// link es el destino si es una liga por referencia, y end dónde termina la
// construcción, o 0 si el corchete es texto. innermost dice que no hay otro "["
// en medio: una etiqueta no lleva corchetes, y así cada carácter se compara una
// sola vez aunque los corchetes estén anidados.
func (d *Document) reference(text string, masked []byte, start, at int, innermost bool, destinations map[int]int) (end int, link string) {
	next := at + 1
	if end := destinations[next]; end > 0 {
		return end, ""
	}
	if span := spanToken.FindString(text[next:]); span != "" {
		return next + len(span), ""
	}
	label := text[start+1 : at]
	if next+1 < len(masked) && masked[next] == '[' && masked[next+1] != '^' {
		for i := next + 1; i < len(masked) && masked[i] != '[' && masked[i] != '\n'; i++ {
			if masked[i] != ']' {
				continue
			}
			if strings.TrimSpace(text[next+1:i]) != "" {
				label = text[next+1 : i]
			} else if !innermost {
				return i + 1, ""
			}
			// Con una etiqueta sin definir es texto, aunque la otra lo esté.
			return i + 1, d.link(label)
		}
	}
	if !innermost || strings.HasPrefix(label, "^") {
		return 0, ""
	}
	if strings.HasPrefix(text[next:], ":") && d.doubtful[doctext.LabelKey(label)] {
		// `[TODO]: otra cosa` repite la etiqueta, no la usa.
		return 0, ""
	}
	if link := d.link(label); link != "" {
		return next, link
	}
	return 0, ""
}

// link es el destino de una etiqueta, o "" si no está definida.
func (d *Document) link(label string) string {
	key := doctext.LabelKey(label)
	link := d.links[key]
	if link != "" && d.reading {
		d.used[key] = true
	}
	return link
}
