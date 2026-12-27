// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package footnote es la sintaxis de las notas al pie de un documento: qué
// línea define una nota (`[^x]: texto`) y cómo se guardan sus párrafos en el
// Content de un TextElement. La comparten el parser, el formatter y el
// renderer, para que los tres lean lo mismo.
//
// Una definición no tiene nodo propio en el AST: es un TextElement cuyo
// Content empieza con `[^x]:`. Con varios párrafos, Content los lleva
// separados por ParagraphBreak y sin la sangría con que se escribieron.
package footnote

import (
	"strings"
	"unicode"
)

const (
	// ParagraphBreak separa los párrafos de una nota dentro de Content.
	ParagraphBreak = "\n\n"
	// Indent son las columnas de sangría con que se escribe cada párrafo de
	// una nota después del primero. Una definición lleva menos que eso.
	Indent = 4
)

// Label lee la marca `[^x]` que empieza en s[at] y devuelve la etiqueta y el
// índice que sigue al "]". La etiqueta no está vacía ni lleva espacios,
// controles, corchetes o backticks.
func Label(s string, at int) (label string, end int, ok bool) {
	if !strings.HasPrefix(s[at:], "[^") {
		return "", 0, false
	}
	start := at + 2
	for i := start; i < len(s); i++ {
		switch c := s[i]; {
		case c == ']':
			if i == start || strings.ContainsFunc(s[start:i], invisible) {
				return "", 0, false
			}
			return s[start:i], i + 1, true
		case c <= ' ' || c == '[' || c == '`' || c == 0x7f:
			return "", 0, false
		}
	}
	return "", 0, false
}

// Definition lee content como la definición de una nota: su etiqueta y el
// índice donde empieza su texto. No lo es si después del ":" no hay nada.
func Definition(content string) (label string, text int, ok bool) {
	label, text, ok = opening(content)
	if !ok {
		return "", 0, false
	}
	text += len(content[text:]) - len(strings.TrimLeft(content[text:], " \t\r\n"))
	if text == len(content) {
		return "", 0, false
	}
	return label, text, true
}

// Opens dice si una línea ya recortada abre una definición. El texto puede
// venir en la línea siguiente, así que `[^x]:` sola también la abre.
func Opens(trimmed string) bool {
	_, _, ok := opening(trimmed)
	return ok
}

func opening(s string) (string, int, bool) {
	label, end, ok := Label(s, 0)
	if !ok || end >= len(s) || s[end] != ':' {
		return "", 0, false
	}
	return label, end + 1, true
}

// Paragraphs devuelve los párrafos de content si es una definición con más
// de uno, el primero con su `[^x]:`. En cualquier otro caso devuelve nil.
func Paragraphs(content string) []string {
	if !strings.Contains(content, ParagraphBreak) {
		return nil
	}
	if _, _, ok := Definition(content); !ok {
		return nil
	}
	return strings.Split(content, ParagraphBreak)
}

// Source escribe content como va en la fuente: repone la sangría de los
// párrafos de una nota después del primero. Lo que no es una definición con
// varios párrafos queda igual.
func Source(content string) string {
	paragraphs := Paragraphs(content)
	if paragraphs == nil {
		return content
	}
	return strings.Join(paragraphs, ParagraphBreak+strings.Repeat(" ", Indent))
}

// invisible son los caracteres que una etiqueta no puede llevar por no verse:
// espacios, controles y los de formato (bidi, ancho cero).
func invisible(r rune) bool {
	return unicode.IsSpace(r) || unicode.In(r, unicode.Cc, unicode.Cf) || r == unicode.ReplacementChar
}
