// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"go.ziradocs.com/core/v2/ast"
	"html"
	"net/url"
	"regexp"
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
	// unclosed guarda, por carácter, el largo más corto de una cerca que ya
	// no encontró cierre hasta el final: una cerca posterior igual o más
	// larga tampoco lo encuentra, y así cada búsqueda fallida se hace una vez.
	unclosed := map[byte]int{}
	for i := 0; i < len(lines); i++ {
		char, n := markdownFenceOpen(lines[i])
		end := -1
		if shortest, ok := unclosed[char]; ok && n >= shortest {
			n = 0
		}
		if n > 0 {
			for j := i + 1; j < len(lines); j++ {
				if markdownFenceCloses(lines[j], char, n) {
					end = j
					break
				}
			}
			if end < 0 {
				unclosed[char] = n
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

var (
	// markdownLinkTail es el final de un vínculo en línea desde su `](`:
	// destino y título. Lo que hay ahí es del vínculo, no un code span.
	markdownLinkTail = regexp.MustCompile(`^\]\(\s*(?:<[^<>\n]*>|[^\s()<>]*)(?:\s+(?:"[^"]*"|'[^']*'|\([^()]*\)))?\s*\)`)
	// markdownHTMLTag es una etiqueta HTML de apertura o de cierre, con sus
	// atributos (CommonMark, "raw HTML").
	markdownHTMLTag = regexp.MustCompile(`^(?:<[A-Za-z][A-Za-z0-9-]*(?:\s+[A-Za-z_:][A-Za-z0-9_.:-]*(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'=<>` + "`" + `]+))?)*\s*/?>|</[A-Za-z][A-Za-z0-9-]*\s*>)`)
)

// markdownInlineWindow es lo más que se mira hacia adelante para reconocer
// el final de un vínculo o una etiqueta HTML, para que el escáner siga siendo
// lineal. Un vínculo o una etiqueta más largos no se reconocen, y un backtick
// dentro de ellos puede abrir un code span.
const markdownInlineWindow = 1024

// blankInlineCode tapa los code spans y los comentarios HTML de s, de
// izquierda a derecha como un lector de Markdown: lo que abre primero gana, y
// una barra invertida antes de un ` o un < los deja como texto. El final de
// un vínculo (`](destino "título")`) y una etiqueta HTML se saltan enteros,
// porque en CommonMark y en Pandoc ganan sobre el code span que abriría un
// backtick dentro de ellos. Un code span cierra con una corrida de backticks
// del mismo largo en la misma línea. Un comentario que empieza una línea (un
// bloque HTML) cierra en el primer -->, aunque esté líneas abajo; uno en
// medio de una línea, solo en esa línea. Un code span o un comentario en línea
// pueden cruzar líneas dentro de un párrafo, pero no de un item de lista a
// otro, y desde aquí no se sabe dónde termina un bloque: en la duda, el
// vínculo cuenta.
//
// Es lineal en el largo de s: una búsqueda de cierre que falla se recuerda
// para su línea (la de un comentario de bloque, para todo s), y una búsqueda
// posterior igual falla sin volver a recorrer.
func blankInlineCode(s string) string {
	if !strings.ContainsAny(s, "`<") {
		return s
	}
	b := []byte(s)
	lineStart, lineEnd := 0, -1
	bounds := func(i int) {
		if i <= lineEnd {
			return
		}
		lineStart = strings.LastIndexByte(s[lineEnd+1:i], '\n') + lineEnd + 2
		if k := strings.IndexByte(s[i:], '\n'); k >= 0 {
			lineEnd = i + k
		} else {
			lineEnd = len(s)
		}
	}
	// noSpanClose[n] es el fin (más uno) de la línea en la que ya no hay
	// cierre para un code span de n backticks; noCommentClose, el de la línea
	// sin cierre para un comentario en línea; noBlockClose dice que no queda
	// ningún -->.
	noSpanClose := map[int]int{}
	noCommentClose, noBlockClose := -1, false
	window := func(i int) string {
		return s[i:min(len(s), i+markdownInlineWindow)]
	}
	for i := 0; i < len(b); {
		switch {
		case b[i] == '\\':
			i += 2
		case b[i] == '`':
			bounds(i)
			n := 0
			for i+n < len(b) && b[i+n] == '`' {
				n++
			}
			end := -1
			if noSpanClose[n] != lineEnd+1 {
				if end = markdownSpanClose(s, i+n, lineEnd, n); end < 0 {
					noSpanClose[n] = lineEnd + 1
				}
			}
			if end < 0 {
				i += n
				continue
			}
			blankBytes(b[i:end])
			i = end
		case b[i] == ']' && i+1 < len(b) && b[i+1] == '(':
			if loc := markdownLinkTail.FindStringIndex(window(i)); loc != nil {
				i += loc[1]
				continue
			}
			i++
		case b[i] == '<' && strings.HasPrefix(s[i:], "<!--"):
			bounds(i)
			block := i-lineStart <= 3 && strings.TrimLeft(s[lineStart:i], " ") == ""
			close := -1
			switch {
			case noBlockClose:
			case block:
				if close = strings.Index(s[i+4:], "-->"); close < 0 {
					noBlockClose = true
				}
			case noCommentClose != lineEnd:
				if close = strings.Index(s[i+4:lineEnd], "-->"); close < 0 {
					noCommentClose = lineEnd
				}
			}
			if close < 0 {
				i += 4
				continue
			}
			end := i + 4 + close + 3
			blankBytes(b[i:end])
			i = end
		case b[i] == '<':
			if loc := markdownHTMLTag.FindStringIndex(window(i)); loc != nil {
				i += loc[1]
				continue
			}
			i++
		default:
			i++
		}
	}
	return string(b)
}

// markdownSpanClose busca en s[from:limit] una corrida de exactamente n
// backticks y devuelve dónde termina, o -1.
func markdownSpanClose(s string, from, limit, n int) int {
	for j := from; j < limit; {
		if s[j] != '`' {
			j++
			continue
		}
		k := j
		for k < limit && s[k] == '`' {
			k++
		}
		if k-j == n {
			return k
		}
		j = k
	}
	return -1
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

// markdownTextHeadingPattern es una línea que un lector de Markdown toma
// como encabezado ATX, también dentro de una cita: hasta tres espacios, de
// uno a seis #, y el texto (o nada) sin los # de cierre.
var markdownTextHeadingPattern = regexp.MustCompile(`^(?:[ ]{0,3}>[ ]?)*[ ]{0,3}#{1,6}(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)

// markdownTextHeadings son los encabezados que deja como texto la salida out
// de un elemento: los # de una cita o un bloque especial, o un `##` vacío en
// un párrafo. No cuenta los de un encabezado (renderElement ya los anota) ni
// los de una columna de ::: grid, que mezcla los dos, ni nada dentro de
// código.
func markdownTextHeadings(element ast.Element, out string) []string {
	switch el := element.(type) {
	case *ast.HeadingElement, *ast.GridElement:
		return nil
	case *ast.TextElement:
		if el.Level > 0 {
			return nil
		}
	}
	if !strings.Contains(out, "#") {
		return nil
	}
	var texts []string
	for _, line := range strings.Split(markdownWithoutCode(out), "\n") {
		if m := markdownTextHeadingPattern.FindStringSubmatch(line); m != nil {
			texts = append(texts, m[1])
		}
	}
	return texts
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
//     el título del documento, el de la tabla de contenido o un # escrito
//     como texto (en una cita), que no tienen id, no se toca.
//
// Es una pasada en orden de documento que vuelve a empezar solo cuando, con
// tabla de contenido, una sección pasa a declarar su id y un encabezado
// anterior ya tenía ese id en Pandoc. Pasa de dos maneras: un encabezado se
// queda con la entrada de la tabla de la sección (su título en minúsculas),
// o la sección misma se queda con el destino de otro y declara el suyo. Cada
// reinicio agrega al menos una declaración, así que el peor caso es
// cuadrático; hace falta una cadena de títulos que crecen, de miles de
// caracteres, para notarlo.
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

	// Cada encabezado sabe una vez su id automático de Pandoc; la pasada de
	// abajo lo numera.
	bases := make([]string, len(headings))
	for i, h := range headings {
		bases[i] = pandocIdentifier(h.text)
	}

	// Una pasada en orden de documento, como reparte Pandoc: lo que decide un
	// encabezado solo cambia los ids de los que vienen después, así que cada
	// uno se decide con el id que de verdad le toca. Solo se vuelve a empezar
	// si una sección pasa a declarar su id (por su entrada de la tabla o
	// porque se quedó con un destino ajeno) y un encabezado anterior ya se
	// quedó con él.
	for {
		owner, tocKey := markdownAnchorOwners(headings, byID, linked, declared, toc)
		used := map[string]bool{}
		next := map[string]int{}
		first := map[string]int{}
		restart := false
		for i, h := range headings {
			id := h.id
			if id == "" || !declared[id] {
				auto, commit := pandocUniqueID(bases[i], used, next)
				id = auto
				// El título del documento y el de la tabla de contenido, que no
				// tienen id, se quedan con lo que les toque: no se arregla.
				if o, ok := owner[auto]; ok && o != i && h.id != "" {
					switch {
					case tocKey[auto] && headings[o].id != headings[o].derived:
						// La entrada de la tabla de una sección sin {#id} apunta
						// a su título en minúsculas, y este encabezado anterior
						// se queda con él: la sección declara su id y la tabla
						// la enlaza por ese id.
						sec := headings[o].id
						declared[sec] = true
						delete(owner, auto)
						delete(tocKey, auto)
						if _, taken := owner[sec]; !taken {
							owner[sec] = o
						}
						if _, held := first[sec]; held {
							restart = true
						}
					default:
						// Este encabezado se queda con un id ajeno: declara el
						// suyo.
						declared[h.id] = true
						id = h.id
						if h.section >= 0 && toc {
							// Una sección que declara su id pasa a enlazarse por
							// él en la tabla.
							if tocKey[h.key] && owner[h.key] == i {
								delete(owner, h.key)
								delete(tocKey, h.key)
							}
							if _, taken := owner[id]; !taken {
								owner[id] = i
								if _, held := first[id]; held {
									restart = true
								}
							}
						}
					}
				}
				if id == auto {
					commit()
				}
			}
			used[id] = true
			if _, ok := first[id]; !ok {
				first[id] = i
			}
		}
		if !restart {
			return declared
		}
	}
}

// markdownAnchorOwners dice, para cada id al que apunta algo, qué encabezado
// tiene que recibirlo en Pandoc: el dueño del id de un vínculo, y con tabla
// de contenido cada sección, por su id si lo declara o por su título en
// minúsculas si no (tocKey). Un vínculo gana sobre una entrada de la tabla
// con el mismo destino.
func markdownAnchorOwners(headings []markdownHeading, byID map[string]int, linked, declared map[string]bool, toc bool) (map[string]int, map[string]bool) {
	owner := map[string]int{}
	tocKey := map[string]bool{}
	for target := range linked {
		if i, ok := byID[target]; ok {
			owner[target] = i
		}
	}
	if !toc {
		return owner, tocKey
	}
	for i, h := range headings {
		if h.section < 0 {
			continue
		}
		target := h.key
		if declared[h.id] {
			target = h.id
		}
		if _, taken := owner[target]; !taken {
			owner[target] = i
			tocKey[target] = !declared[h.id]
		}
	}
	return owner, tocKey
}

// pandocUniqueID es el id que Pandoc le da a un encabezado sin {#id} de id
// automático base: base, o si ya está tomado el primer base-N libre desde
// N = 1. next guarda por base desde dónde seguir buscando: los ids solo se
// agregan a used, así que los N ya probados siguen tomados. Devuelve también
// el next que queda si el id se usa (commit), para no avanzarlo si al final
// el encabezado declara otro.
func pandocUniqueID(base string, used map[string]bool, next map[string]int) (string, func()) {
	if !used[base] {
		return base, func() {}
	}
	n := next[base]
	if n == 0 {
		n = 1
	}
	id := base + "-" + strconv.Itoa(n)
	for used[id] {
		n++
		id = base + "-" + strconv.Itoa(n)
	}
	return id, func() { next[base] = n + 1 }
}

var (
	pandocHTMLPattern = regexp.MustCompile(`<!--.*?-->|</?[A-Za-z][^>]*>`)
	pandocLinkPattern = regexp.MustCompile(`!?\[([^\]]*)\](?:\([^)]*\)|\{[^}]*\})`)
)

var (
	pandocEmphasis2 = regexp.MustCompile(`(^|[^\p{L}\p{N}_])__([^_\s](?:[^_]*[^_\s])?)__([^\p{L}\p{N}_]|$)`)
	pandocEmphasis1 = regexp.MustCompile(`(^|[^\p{L}\p{N}_])_([^_\s](?:[^_]*[^_\s])?)_([^\p{L}\p{N}_]|$)`)
	// pandocSmart son las rayas y los puntos suspensivos que la extensión
	// smart de Pandoc vuelve un solo carácter (—, –, …), que el id no cuenta.
	pandocSmart = strings.NewReplacer("...", "", "---", "", "--", "")
)

// pandocProse quita de un tramo de texto fuera de code spans lo que Pandoc
// no cuenta para el id: el _énfasis_ y __fuerte__ con guion bajo (un \_
// escapado, o uno entre letras como en snake_case, se queda), y las rayas
// -- y --- y los puntos ... que smart vuelve tipográficos.
func pandocProse(s string) string {
	if strings.Contains(s, "_") {
		s = strings.ReplaceAll(s, `\_`, "\uE000")
		for range 3 {
			s = pandocEmphasis2.ReplaceAllString(s, "$1$2$3")
			s = pandocEmphasis1.ReplaceAllString(s, "$1$2$3")
		}
		s = strings.ReplaceAll(s, "\uE000", "_")
	}
	return pandocSmart.Replace(s)
}

// pandocPlainText es el texto de un encabezado como lo cuenta Pandoc: sin
// etiquetas HTML ni destinos de vínculo, salvo dentro de un code span, que
// cuenta tal cual.
func pandocPlainText(text string) string {
	var b strings.Builder
	prose := func(s string) {
		s = pandocLinkPattern.ReplaceAllString(pandocHTMLPattern.ReplaceAllString(s, ""), "$1")
		b.WriteString(html.UnescapeString(pandocProse(s)))
	}
	last := 0
	// Un largo de corrida que ya no encontró cierre no lo encuentra más
	// adelante: así el recorrido es lineal.
	noClose := map[int]bool{}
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
		if !noClose[n] {
			if end = markdownSpanClose(text, i+n, len(text), n); end < 0 {
				noClose[n] = true
			}
		}
		if end < 0 {
			i += n
			continue
		}
		prose(text[last:i])
		b.WriteString(text[i+n : end-n])
		last = end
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
	id := strings.TrimLeftFunc(strings.Join(strings.Fields(kept.String()), "-"), func(r rune) bool { return !unicode.IsLetter(r) })
	if id == "" {
		return "section"
	}
	return id
}
