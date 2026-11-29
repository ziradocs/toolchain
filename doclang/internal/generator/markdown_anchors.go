// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// markdownLinkTargetPatterns reconocen el destino #id de un vínculo en el
// Markdown que escribe este generador: [x](#id), [x](<#id>), [x](#id "t"),
// la definición [x]: #id y el href de un HTML crudo, con la sintaxis de un
// atributo HTML: el nombre sin distinguir mayúsculas, espacios alrededor del
// = y el valor entre comillas dobles, simples o sin comillas.
var markdownLinkTargetPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\]\(\s*<?#([^)\s>"']+)`),
	regexp.MustCompile(`(?m)^\s{0,3}\[[^\]]+\]:\s*<?#([^\s>]+)`),
	regexp.MustCompile(`(?i)\bhref\s*=\s*(?:"#([^"]+)"|'#([^']+)'|#([^\s"'=<>` + "`" + `]+))`),
}

// collectMarkdownLinkTargets anota en into el destino de cada vínculo de md
// que un lector de Markdown ve como vínculo: no cuenta lo que está dentro de
// un bloque de código cercado, de un code span ni de un comentario HTML. Un
// destino con %XX cuenta también decodificado, que es como lo busca un
// navegador (y el DOCX): [b](#notas%2D2) llega al id notas-2.
func collectMarkdownLinkTargets(md string, into map[string]bool) {
	md = markdownWithoutCode(md)
	for _, p := range markdownLinkTargetPatterns {
		for _, m := range p.FindAllStringSubmatch(md, -1) {
			for _, target := range m[1:] {
				if target == "" {
					continue
				}
				into[target] = true
				if strings.Contains(target, "%") {
					if decoded, err := url.PathUnescape(target); err == nil {
						into[decoded] = true
					}
				}
			}
		}
	}
}

// markdownWithoutCode devuelve md con los bloques de código cercados, los
// code spans y los comentarios HTML cambiados por espacios (los saltos de
// línea se quedan, para que una definición siga empezando su línea). Ante la
// duda cuenta como texto: una cerca, un code span o un comentario sin cierre
// no tapan nada, porque un {#id} de más solo se ve, y uno de menos deja un
// vínculo roto. La sangría no abre código: una sublista se escribe en la
// columna de contenido de su item, que puede pasar de cuatro espacios.
func markdownWithoutCode(md string) string {
	if !strings.ContainsAny(md, "`~<") {
		return md
	}
	lines := strings.SplitAfter(md, "\n")
	var b, prose strings.Builder
	flush := func() {
		b.WriteString(blankInlineCode(prose.String()))
		prose.Reset()
	}
	for i := 0; i < len(lines); i++ {
		char, n := markdownFenceOpen(lines[i])
		end := -1
		if n > 0 {
			for j := i + 1; j < len(lines); j++ {
				if markdownFenceCloses(lines[j], char, n) {
					end = j
					break
				}
			}
		}
		if end < 0 {
			prose.WriteString(lines[i])
			continue
		}
		flush()
		for ; i <= end; i++ {
			b.WriteString(blankText(lines[i]))
		}
		i--
	}
	flush()
	return b.String()
}

// markdownFenceOpen dice si line abre un bloque de código cercado
// (CommonMark: hasta tres espacios, y tres o más ` o ~; el info string de
// una cerca de backticks no lleva backticks). Devuelve el carácter y el largo.
func markdownFenceOpen(line string) (byte, int) {
	rest, ok := trimFenceIndent(line)
	if !ok || len(rest) < 3 || (rest[0] != '`' && rest[0] != '~') {
		return 0, 0
	}
	char := rest[0]
	n := 0
	for n < len(rest) && rest[n] == char {
		n++
	}
	if n < 3 || (char == '`' && strings.Contains(rest[n:], "`")) {
		return 0, 0
	}
	return char, n
}

// markdownFenceCloses dice si line cierra una cerca de n caracteres char.
func markdownFenceCloses(line string, char byte, n int) bool {
	rest, ok := trimFenceIndent(line)
	if !ok {
		return false
	}
	k := 0
	for k < len(rest) && rest[k] == char {
		k++
	}
	return k >= n && strings.TrimRight(rest[k:], " \t\r\n") == ""
}

func trimFenceIndent(line string) (string, bool) {
	spaces := 0
	for spaces < len(line) && line[spaces] == ' ' {
		spaces++
	}
	return line[spaces:], spaces <= 3
}

// blankInlineCode tapa los code spans y los comentarios HTML de s, de
// izquierda a derecha como un lector de Markdown: lo que abre primero gana, y
// una barra invertida antes de un ` o un < los deja como texto. Un code span
// cierra con una corrida de backticks del mismo largo en la misma línea. Un
// comentario que empieza una línea (un bloque HTML) cierra en el primer -->,
// aunque esté líneas abajo; uno en medio de una línea, solo en esa línea. Un
// code span o un comentario en línea pueden cruzar líneas dentro de un
// párrafo, pero no de un item de lista a otro, y desde aquí no se sabe dónde
// termina un bloque: en la duda, el vínculo cuenta.
func blankInlineCode(s string) string {
	if !strings.ContainsAny(s, "`<") {
		return s
	}
	b := []byte(s)
	lineEnd := func(i int) int {
		if k := strings.IndexByte(s[i:], '\n'); k >= 0 {
			return i + k
		}
		return len(b)
	}
	for i := 0; i < len(b); {
		switch {
		case b[i] == '\\':
			i += 2
		case b[i] == '`':
			n := 0
			for i+n < len(b) && b[i+n] == '`' {
				n++
			}
			limit := lineEnd(i)
			end := -1
			for j := i + n; j < limit; {
				if b[j] != '`' {
					j++
					continue
				}
				k := j
				for k < limit && b[k] == '`' {
					k++
				}
				if k-j == n {
					end = k
					break
				}
				j = k
			}
			if end < 0 {
				i += n
				continue
			}
			blankBytes(b[i:end])
			i = end
		case b[i] == '<' && strings.HasPrefix(s[i:], "<!--"):
			limit := lineEnd(i)
			if markdownLineStart(s, i) {
				limit = len(b)
			}
			close := strings.Index(s[i+4:limit], "-->")
			if close < 0 {
				i += 4
				continue
			}
			end := i + 4 + close + 3
			blankBytes(b[i:end])
			i = end
		default:
			i++
		}
	}
	return string(b)
}

// markdownLineStart dice si s[i] empieza su línea, tras hasta tres espacios.
func markdownLineStart(s string, i int) bool {
	start := strings.LastIndexByte(s[:i], '\n') + 1
	return i-start <= 3 && strings.TrimLeft(s[start:i], " ") == ""
}

func blankBytes(b []byte) {
	for i := range b {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
}

func blankText(s string) string {
	b := []byte(s)
	blankBytes(b)
	return string(b)
}

// markdownHeading es un encabezado tal como lo escribe el Markdown, en orden
// de documento: el título del documento, el de la tabla de contenido, el de
// cada sección y cada encabezado de nivel 2-6.
type markdownHeading struct {
	// text es lo que va después de los # (con la numeración, si la hay), sin
	// el {#id}.
	text string
	// id es el del encabezado en el HTML; "" para el título del documento y
	// el de la tabla de contenido, que no tienen id ahí y nunca escriben
	// {#id}.
	id string
	// section es el índice del bloque cuando es el título de una sección, o
	// -1.
	section int
	// key es el título en minúsculas con guiones (markdownTOCSlug, sin la
	// numeración): dos encabezados con la misma key se repiten.
	key string
	// derived es renderer.DeriveAnchor del título, para una sección.
	derived string
	// always dice que el encabezado escribe {#id} aunque nada lo pida: uno de
	// nivel 2-6 cuyo id no es de respaldo.
	always bool
}

// planMarkdownAnchors decide qué encabezados escriben {#id} y devuelve sus
// ids. Un encabezado lo escribe si:
//
//   - es de nivel 2-6 y su id no es de respaldo (seccion, seccion-N), o
//   - su id no es el que deriva su título y un vínculo del documento apunta
//     a ese id, o
//   - es una sección con tabla de contenido, su id no es el que deriva su
//     título, y el título en minúsculas no llega a ella: se repite (en otra
//     sección o en un encabezado de nivel 2-6 anterior sin {#id}), tiene
//     {{variables}}, o su id, que no es de respaldo, lleva sufijo, o
//   - otro encabezado anterior se queda en Pandoc con el id al que apunta un
//     vínculo o una entrada de la tabla de contenido. Pandoc da a un
//     encabezado sin {#id} el id de su texto, y si ya está tomado le pone
//     -1, -2…, mientras doclang numera desde -2; y a un encabezado sin
//     letras le da "section". Así `# Anexo`, `# Anexo`, `# Anexo 1` dejan el
//     anexo-1 de Pandoc en el segundo Anexo, y un `## 🚀` se queda con el
//     section de un `## Section` posterior. Un {#id} en el que apunta no
//     sirve, porque Pandoc lleva el vínculo al primer encabezado con ese id:
//     el que lo declara es el anterior, con su propio id. Si el anterior es
//     el título del documento, que no tiene id, no se toca.
//
// Una entrada de la tabla de contenido apunta al id de su sección si la
// sección lo declara, y si no al título en minúsculas. Un vínculo cuyo id no
// es de ningún encabezado, o que Pandoc no le da a nadie (un título con
// acentos o puntuación que Pandoc deriva distinto), no se toca.
func planMarkdownAnchors(headings []markdownHeading, linked map[string]bool, toc bool) map[string]bool {
	declared := map[string]bool{}
	byID := map[string]int{}
	seen := map[string]bool{}
	for i, h := range headings {
		// El título del documento y el de la tabla de contenido no tienen
		// key: no cuentan para la repetición. Un encabezado de nivel 2-6 que
		// declara su id tampoco: en Pandoc no se queda con el texto en
		// minúsculas.
		repeated := h.key != "" && seen[h.key]
		if h.id != "" {
			byID[h.id] = i
			switch {
			case h.section < 0:
				if h.always || linked[h.id] {
					declared[h.id] = true
				}
			case h.id == h.derived:
			case linked[h.id]:
				declared[h.id] = true
			case toc && (repeated || !isMarkdownFallbackAnchor(h.id, h.derived)):
				declared[h.id] = true
			}
		}
		if h.key != "" && (h.section >= 0 || h.id == "" || !declared[h.id]) {
			seen[h.key] = true
		}
	}

	targets := make([]string, 0, len(linked))
	for target := range linked {
		if _, ok := byID[target]; ok {
			targets = append(targets, target)
		}
	}
	sort.Strings(targets)

	// Cada vuelta declara un encabezado más y vuelve a contar: declarar uno
	// cambia los ids que Pandoc reparte a los siguientes.
	for {
		first := map[string]int{}
		for i, id := range pandocHeadingIDs(headings, declared) {
			if _, ok := first[id]; !ok {
				first[id] = i
			}
		}
		// squatter es el encabezado anterior que se queda con target en
		// Pandoc, si no es h y se le puede declarar su propio id.
		squatter := func(target string, h int) (int, bool) {
			f, ok := first[target]
			if !ok || f == h || headings[f].id == "" {
				return 0, false
			}
			return f, true
		}
		changed := false
		for _, target := range targets {
			if f, ok := squatter(target, byID[target]); ok && !declared[headings[f].id] {
				declared[headings[f].id] = true
				changed = true
				break
			}
		}
		for i := 0; toc && !changed && i < len(headings); i++ {
			h := headings[i]
			if h.section < 0 {
				continue
			}
			target := h.key
			if declared[h.id] {
				target = h.id
			}
			f, ok := squatter(target, i)
			switch {
			case !ok:
			case !declared[h.id] && h.id != h.derived:
				declared[h.id] = true
				changed = true
			case !declared[headings[f].id]:
				declared[headings[f].id] = true
				changed = true
			}
		}
		if !changed {
			return declared
		}
	}
}

// pandocHeadingIDs son los ids que `pandoc -f markdown` les da a headings:
// el {#id} de los declarados, y a los demás su identificador automático, con
// -1, -2… si ya está tomado. Pandoc registra los ids en orden de documento,
// así que un {#id} posterior no le quita su id a un encabezado anterior.
func pandocHeadingIDs(headings []markdownHeading, declared map[string]bool) []string {
	used := map[string]bool{}
	out := make([]string, len(headings))
	for i, h := range headings {
		id := h.id
		if id == "" || !declared[id] {
			base := pandocIdentifier(h.text)
			id = base
			for n := 1; used[id]; n++ {
				id = base + "-" + strconv.Itoa(n)
			}
		}
		used[id] = true
		out[i] = id
	}
	return out
}

var (
	pandocHTMLPattern = regexp.MustCompile(`<!--.*?-->|</?[A-Za-z][^>]*>`)
	pandocLinkPattern = regexp.MustCompile(`!?\[([^\]]*)\](?:\([^)]*\)|\{[^}]*\})`)
)

// pandocPlainText es el texto de un encabezado como lo cuenta Pandoc: sin
// etiquetas HTML ni destinos de vínculo, salvo dentro de un code span, que
// cuenta tal cual.
func pandocPlainText(text string) string {
	var b strings.Builder
	prose := func(s string) {
		b.WriteString(html.UnescapeString(pandocLinkPattern.ReplaceAllString(pandocHTMLPattern.ReplaceAllString(s, ""), "$1")))
	}
	last := 0
	for i := 0; i < len(text); {
		if text[i] != '`' {
			i++
			continue
		}
		n := 0
		for i+n < len(text) && text[i+n] == '`' {
			n++
		}
		end := -1
		for j := i + n; j < len(text); {
			if text[j] != '`' {
				j++
				continue
			}
			k := j
			for k < len(text) && text[k] == '`' {
				k++
			}
			if k-j == n {
				end = j
				break
			}
			j = k
		}
		if end < 0 {
			i += n
			continue
		}
		prose(text[last:i])
		b.WriteString(text[i+n : end])
		last = end + n
		i = last
	}
	prose(text[last:])
	return b.String()
}

// pandocIdentifier es el identificador automático de Pandoc (extensión
// auto_identifiers) para el texto de un encabezado: el texto sin formato, en
// minúsculas, sin lo que no es letra, dígito, _, - o ., con guiones entre
// palabras, desde la primera letra; "section" si no queda nada. El texto de
// un vínculo o un span cuenta, su destino no.
func pandocIdentifier(text string) string {
	plain := strings.ToLower(pandocPlainText(text))
	var kept strings.Builder
	for _, r := range plain {
		if unicode.IsSpace(r) || unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-' || r == '.' {
			kept.WriteRune(r)
		}
	}
	words := strings.Fields(kept.String())
	for i, w := range words {
		// Un _ al borde de una palabra es el de un _énfasis_, que Pandoc no
		// cuenta; uno entre letras (snake_case) sí.
		words[i] = strings.Trim(w, "_")
	}
	id := strings.TrimLeftFunc(strings.Join(words, "-"), func(r rune) bool { return !unicode.IsLetter(r) })
	if id == "" {
		return "section"
	}
	return id
}
