// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/inlinelink"
)

// TokenKind says what a Token is.
type TokenKind int

const (
	// Code is a code span, delimiters included. Text is what is between them.
	Code TokenKind = iota
	// Comment is an HTML comment. It is not drawn.
	Comment
	// Break is a line break: a backslash at the end of a line, or `<br>`. Text
	// is a space, for the places that hold only one line.
	Break
	// Autolink is a link written as its own address: `<https://…>`,
	// `<name@…>`, `https://…` or `www.…`. Text is what is shown and URL where
	// it goes. Inside the text of a link it is only its Text.
	Autolink
	// Escape is a backslash and an ASCII punctuation character. Text is the
	// character. In a formula, `$$…$$` or `\(…\)` in one line, the backslashes
	// belong to LaTeX and only `\*`, `\=` and `\~` are escapes.
	Escape
	// Entity is a character reference, such as `&nbsp;` or `&#8212;`. Text is
	// what it stands for.
	Entity
	// Destination is the `(…)` that follows the text of a link or an image,
	// parentheses included. It is literal: a generator reads it with
	// renderer.ParseLinkDestination.
	Destination
)

// Token is a piece of a text that is not drawn as it is written.
type Token struct {
	Kind TokenKind
	// Start and End delimit the token in the text.
	Start, End int
	Text       string
	URL        string
}

// Scan finds the tokens of text from left to right, in linear time. They do
// not overlap. What Text and URL hold is author text: escape it, and filter URL
// like the destination of any other link.
//
// The lines of a fenced code block written inside the text have no tokens, and
// neither does an HTML tag, which a document shows as it is written.
func Scan(text string, kind Kind) []Token {
	if !strings.ContainsAny(text, "\\`<&]") && !strings.Contains(text, "://") && !strings.Contains(text, "www.") {
		return nil
	}
	s := &scanner{text: text, kind: kind, unitEnd: -1, lineEnd: -1}
	if kind != Line && strings.Contains(text, "\n") && (strings.Contains(text, "```") || strings.Contains(text, "~~~")) {
		s.lines = strings.Split(text, "\n")
		s.fences = fence.NewIndex()
		s.starts = make([]int, len(s.lines))
		for i := 1; i < len(s.lines); i++ {
			s.starts[i] = s.starts[i-1] + len(s.lines[i-1]) + 1
		}
	}
	s.scan()
	return s.tokens
}

type scanner struct {
	text   string
	kind   Kind
	tokens []Token

	// La línea y la unidad de Markdown donde va el recorrido. Una liga cabe en
	// una línea; un code span, en una unidad: la línea con las que le siguen
	// por un salto forzado o, en Prose, por ser del mismo item.
	lineEnd, unitEnd int
	// open cuenta los "[" sin cerrar de la unidad.
	open int

	// links busca destinos en text[linksAt:lineEnd].
	links   *inlinelink.Finder
	linksAt int

	ticks *tickRuns
	// domains es para las ligas sueltas.
	domains domainRun
	// unclosed: no hay más "-->" en el texto.
	unclosed bool

	// mathEnd es el final de la fórmula donde va el recorrido, y noMath la línea
	// donde ya no cierra ninguna de cada tipo.
	mathEnd int
	noMath  [2]int

	// Solo si text puede traer cercas de código.
	lines  []string
	starts []int
	fences *fence.Index
}

func (s *scanner) add(kind TokenKind, start, end int, text, url string) {
	s.tokens = append(s.tokens, Token{Kind: kind, Start: start, End: end, Text: text, URL: url})
}

func (s *scanner) scan() {
	t := s.text
	for i := 0; i < len(t); {
		if i > s.lineEnd {
			if next := s.enter(i); next > i {
				i = next
				continue
			}
		}
		switch c := t[i]; c {
		case '\\':
			switch {
			case i+1 < len(t) && t[i+1] == '\n':
				s.lineEnd = i + 1
				end := i + 2
				for end < len(t) && (t[end] == ' ' || t[end] == '\t') {
					end++
				}
				s.add(Break, i, end, " ", "")
				i = end
			case i+1 < len(t) && s.inMath(i) && !strings.ContainsRune("*=~", rune(t[i+1])):
				i += 2
			case i+1 < len(t) && inlinelink.IsPunct(t[i+1]):
				s.add(Escape, i, i+2, t[i+1:i+2], "")
				i += 2
			default:
				i++
			}
		case '$':
			s.inMath(i)
			i++
		case '`':
			i = s.code(i)
		case '<':
			i = s.angle(i)
		case '[':
			s.open++
			i++
		case ']':
			i++
			if s.open > 0 {
				s.open--
				if i < len(t) && t[i] == '(' {
					if end, ok := s.destination(i + 1); ok {
						s.add(Destination, i, end, "", "")
						i = end
					}
				}
			}
		case '&':
			if text, n := entity(t[i:]); n > 0 {
				s.add(Entity, i, i+n, text, "")
				i += n
			} else {
				i++
			}
		case 'h', 'H', 'w':
			if end, url := bareLink(t, i, s.lineEnd, s.open > 0, s.afterToken(i), &s.domains); end > i {
				text := DecodeEntities(t[i:end])
				s.add(Autolink, i, end, text, url+text)
				i = end
			} else {
				i++
			}
		default:
			i++
		}
	}
}

// afterToken dice si en i acaba de terminar un salto o un comentario: ahí
// empieza texto nuevo aunque el carácter anterior sea un ">".
func (s *scanner) afterToken(i int) bool {
	if len(s.tokens) == 0 {
		return false
	}
	last := s.tokens[len(s.tokens)-1]
	return last.End == i && (last.Kind == Break || last.Kind == Comment)
}

// enter lee dónde terminan la línea y la unidad que siguen en i. Si ahí abre
// una cerca de código devuelve dónde sigue el texto después de ella.
func (s *scanner) enter(i int) int {
	t := s.text
	inUnit := i <= s.unitEnd
	if !inUnit && s.fences != nil && (i == 0 || t[i-1] == '\n') {
		at := sort.SearchInts(s.starts, i)
		if f, ok := s.fences.At(s.lines, at); ok && !(f.Char == '`' && strings.Contains(f.Info, "`")) {
			end, _, _ := s.fences.End(s.lines, at, f)
			if end+1 < len(s.lines) {
				return s.starts[end+1]
			}
			return len(t)
		}
	}
	s.lineEnd = lineEnd(t, i)
	s.links = nil
	if inUnit {
		return i
	}
	s.open = 0
	s.unitEnd = s.lineEnd
	item := s.kind == Prose && ListItem.MatchString(t[i:s.lineEnd])
	for start := i; s.unitEnd < len(t); {
		next := lineEnd(t, s.unitEnd+1)
		if s.kind != Line && !HardBreak(t[start:s.unitEnd]) && !(item && continuesItem(t[s.unitEnd+1:next])) {
			break
		}
		start, s.unitEnd = s.unitEnd+1, next
	}
	return i
}

func lineEnd(t string, i int) int {
	if k := strings.IndexByte(t[i:], '\n'); k >= 0 {
		return i + k
	}
	return len(t)
}

// HardBreak says whether line ends in the backslash of a forced line break.
func HardBreak(line string) bool {
	n := len(line) - len(strings.TrimRight(line, `\`))
	return n%2 == 1
}

// spanToken es el bloque que hace de `[x]{…}` un texto con clase o idioma.
var spanToken = regexp.MustCompile(`^\{(?:\.|lang=)[a-zA-Z0-9-]+\}`)

// ListItem matches the marker of a list item in Prose.
var ListItem = regexp.MustCompile(`^[ \t]*(?:[-*+]|[0-9]{1,9}[.)]) +`)

func continuesItem(line string) bool {
	return strings.TrimSpace(line) != "" && !ListItem.MatchString(line)
}

// destination lee el destino que sigue al "(" de una liga y devuelve el índice
// que sigue a su ")".
// inMath dice si i está en una fórmula de una línea, `$$…$$` o `\(…\)`, o la
// abre. El HTML las muestra como fórmula (MathJax), así que ahí la diagonal es
// de LaTeX, menos la de `\*`, `\=` y `\~`, que siempre fueron escapes.
func (s *scanner) inMath(i int) bool {
	if i < s.mathEnd {
		return true
	}
	line := s.text[i:s.lineEnd]
	for k, delimiters := range [][2]string{{"$$", "$$"}, {`\(`, `\)`}} {
		if !strings.HasPrefix(line, delimiters[0]) || s.noMath[k] == s.lineEnd {
			continue
		}
		if end := strings.Index(line[2:], delimiters[1]); end >= 0 {
			s.mathEnd = i + 2 + end + 2
			return true
		}
		s.noMath[k] = s.lineEnd
	}
	return false
}

func (s *scanner) destination(i int) (int, bool) {
	if s.links == nil {
		s.links, s.linksAt = inlinelink.New(s.text[i:s.lineEnd], false, false), i
	}
	p, ok := s.links.Destination(i - s.linksAt)
	return i + p.Consumed, ok
}

// tickRuns son las corridas de backticks de un texto, por largo.
type tickRuns struct {
	byLen map[int][]int
}

// code lee la corrida de backticks que empieza en i: un code span, o los
// backticks tal cual si no cierra en su unidad.
func (s *scanner) code(i int) int {
	t := s.text
	if s.ticks == nil {
		s.ticks = &tickRuns{byLen: map[int][]int{}}
		for k := i; k < len(t); {
			if t[k] != '`' {
				k++
				continue
			}
			n := tickRun(t, k)
			s.ticks.byLen[n] = append(s.ticks.byLen[n], k)
			k += n
		}
	}
	n := tickRun(t, i)
	starts := s.ticks.byLen[n]
	for len(starts) > 0 && starts[0] < i+n {
		starts = starts[1:]
	}
	s.ticks.byLen[n] = starts
	if len(starts) == 0 || starts[0] >= s.unitEnd {
		return i + n
	}
	end := starts[0] + n
	s.add(Code, i, end, strings.ReplaceAll(t[i+n:starts[0]], "\n", " "), "")
	return end
}

func tickRun(t string, i int) int {
	n := i
	for n < len(t) && t[n] == '`' {
		n++
	}
	return n - i
}

var (
	breakTag = regexp.MustCompile(`^<[bB][rR][ \t]*/?>`)
	// htmlTag es una etiqueta de apertura o de cierre de CommonMark, en una
	// línea.
	htmlTag  = regexp.MustCompile(`^<(?:/[A-Za-z][A-Za-z0-9-]*[ \t]*|[A-Za-z][A-Za-z0-9-]*(?:[ \t]+[A-Za-z_:][A-Za-z0-9_.:-]*(?:[ \t]*=[ \t]*(?:[^ \t\n"'=<>` + "`" + `]+|'[^'\n]*'|"[^"\n]*"))?)*[ \t]*/?)>`)
	mailLink = regexp.MustCompile(`^<([A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*)>$`)
	addrLink = regexp.MustCompile(`^<([A-Za-z][A-Za-z0-9+.-]{1,31}):[^\x00-\x20<>]*>$`)
)

// angle lee lo que empieza con el "<" de i: un comentario, un <br>, una liga
// <…> o una etiqueta, que se muestra tal cual.
func (s *scanner) angle(i int) int {
	t := s.text
	if strings.HasPrefix(t[i:], "<!--") {
		if s.unclosed {
			return i + 4
		}
		// `<!-->` y `<!--->` son comentarios completos.
		k := strings.Index(t[i+2:], "-->")
		if k < 0 {
			s.unclosed = true
			return i + 4
		}
		end := i + 2 + k + 3
		s.add(Comment, i, end, "", "")
		if end > s.lineEnd {
			// Sigue en otra línea, como si fuera la misma.
			s.lineEnd, s.links = lineEnd(t, end), nil
			s.unitEnd = max(s.unitEnd, s.lineEnd)
		}
		return end
	}
	line := t[i:s.lineEnd]
	if tag := breakTag.FindString(line); tag != "" {
		s.add(Break, i, i+len(tag), " ", "")
		return i + len(tag)
	}
	if k := strings.IndexAny(line[1:], " \t<>"); k >= 0 && line[k+1] == '>' {
		link := line[:k+2]
		if m := mailLink.FindStringSubmatch(link); m != nil {
			s.add(Autolink, i, i+len(link), m[1], "mailto:"+m[1])
			return i + len(link)
		}
		if m := addrLink.FindStringSubmatch(link); m != nil && AllowedScheme(strings.ToLower(m[1])) {
			address := DecodeEntities(link[1 : len(link)-1])
			s.add(Autolink, i, i+len(link), address, address)
			return i + len(link)
		}
	}
	if tag := htmlTag.FindString(line); tag != "" {
		return i + len(tag)
	}
	return i + 1
}

// AllowedScheme says whether a link can go to an address with this scheme, in
// lower case. An empty scheme is that of a relative address.
func AllowedScheme(scheme string) bool {
	switch scheme {
	case "http", "https", "mailto", "tel", "ftp", "":
		return true
	}
	return false
}

// charRef reconoce una referencia de carácter completa, terminada en ";" como
// exige CommonMark.
const charRef = `&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{0,31});`

var (
	charRefPattern = regexp.MustCompile(charRef)
	charRefAt      = regexp.MustCompile(`^` + charRef)
)

// entity lee la referencia de carácter con la que empieza s. n es 0 si no hay
// ninguna, o si su nombre no existe.
func entity(s string) (text string, n int) {
	ref := charRefAt.FindString(s)
	if ref == "" {
		return "", 0
	}
	text = decodeEntity(ref)
	if text == ref {
		return "", 0
	}
	return text, len(ref)
}

func decodeEntity(ref string) string {
	decoded := html.UnescapeString(ref)
	// Un nombre que no existe puede empezar con uno que sí ("&notit;" daría
	// "¬it;"): entonces no es una referencia.
	if utf8.RuneCountInString(decoded) > 2 {
		return ref
	}
	return decoded
}

// DecodeEntities replaces the character references of s (`&#106;`, `&colon;`,
// `&amp;`…) with what they stand for, once. A reference is complete, with its
// ";": in "?id=1&section=intro" there is none.
func DecodeEntities(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return charRefPattern.ReplaceAllStringFunc(s, decodeEntity)
}

// Plain returns text as a field without Markdown shows it, such as the caption
// of a figure: without comments, in one line, and with its character references,
// escapes and `<…>` links resolved. Code spans and emphasis stay as written.
func Plain(text string) string {
	tokens := Scan(text, Line)
	if len(tokens) == 0 {
		return text
	}
	text, tokens = stripComments(text, tokens)
	var b strings.Builder
	last := 0
	for _, tok := range tokens {
		switch tok.Kind {
		case Escape, Entity, Break, Autolink:
			b.WriteString(text[last:tok.Start])
			b.WriteString(tok.Text)
			last = tok.End
		}
	}
	b.WriteString(text[last:])
	return b.String()
}
