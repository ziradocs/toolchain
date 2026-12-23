// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mmonterroca/docxgo/v2/domain"
)

// El lenguaje de un bloque de código no se ve en el DOCX, y un programa que
// lo lee (para volver a armar la fuente) no tenía de dónde sacarlo. Va en el
// nombre de un marcador en la primera línea del bloque: _Code<n>_<lenguaje>,
// con n desde 1 en el orden del documento, que lo hace único. Word no enlista
// los marcadores que empiezan con guion bajo, como los _Toc de los
// encabezados. El bloque son esa línea y los párrafos seguidos con el mismo
// fondo y los mismos bordes (ver addCodeSpacer): docxgo solo abre y cierra un
// marcador en el mismo párrafo.
//
// Un marcador de Word admite letras, dígitos y guion bajo, hasta 40
// caracteres. En <lenguaje> quedan tal cual las letras y los dígitos ASCII, y
// cada otro byte de su UTF-8, incluido el guion bajo, es _XX en hexadecimal
// (mayúsculas): c++ es c_2B_2B y objective-c es objective_2Dc. Es la
// codificación por ciento de una URL con _ en lugar de %, así que
// decodeURIComponent(s.replaceAll("_", "%")) lo lee.
//
// El lenguaje es todo lo que la cerca dice antes del nombre de archivo, también
// {1,3-5} o [etiqueta]. Si así no cabe, el marcador trae solo su primera
// palabra: python de "python {1,3-5} [app.py]". Si tampoco cabe, el bloque no
// lleva marcador (cortarla daría otro lenguaje), igual que uno sin lenguaje.

// docxMaxBookmarkName es el largo máximo del nombre de un marcador en Word.
const docxMaxBookmarkName = 40

// docxCodeMark es la primera línea de un bloque de código con lenguaje.
type docxCodeMark struct {
	para     domain.Paragraph
	language string
}

// codeMarkName es el nombre del marcador del bloque n: con el lenguaje entero
// o, si no cabe, con su primera palabra. ok es false si el lenguaje está
// vacío, no es UTF-8 válido o tampoco cabe esa palabra.
func codeMarkName(n int, language string) (name string, ok bool) {
	words := strings.Fields(language)
	if len(words) == 0 || !utf8.ValidString(language) {
		return "", false
	}
	for _, l := range []string{language, words[0]} {
		if name = "_Code" + strconv.Itoa(n) + "_" + escapeCodeLanguage(l); len(name) <= docxMaxBookmarkName {
			return name, true
		}
	}
	return "", false
}

// escapeCodeLanguage deja las letras y los dígitos ASCII y escribe cada otro
// byte como _XX.
func escapeCodeLanguage(language string) string {
	var b strings.Builder
	for i := 0; i < len(language); i++ {
		c := language[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "_%02X", c)
		}
	}
	return b.String()
}

// markCodeBlocks pone los marcadores de los bloques de código, con w:id desde
// nextID, el primero que dejan libre los de los encabezados y los objetos
// etiquetados (ver resolveAnchorLinks).
func (g *DOCXGenerator) markCodeBlocks(nextID int) {
	n := 1
	for _, m := range g.codeMarks {
		name, ok := codeMarkName(n, m.language)
		if !ok {
			if m.language != "" {
				g.logger.Debug("DOCX", "code block language %q does not fit in a bookmark name; left out", m.language)
			}
			continue
		}
		bookmarkable, ok := m.para.(interface{ SetBookmark(id, name string) })
		if !ok {
			continue
		}
		bookmarkable.SetBookmark(strconv.Itoa(nextID), name)
		nextID++
		n++
	}
}
