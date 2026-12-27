// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"regexp"
	"slices"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
)

// Tachado `~~texto~~`. El HTML lo resuelve antes que la negrita, la cursiva,
// los spans y los vínculos (processInlineFormats en
// core/renderer/sanitizer.go): un formato que cruce uno de sus bordes queda
// literal. El walker del DOCX se queda con el match que empieza primero, así
// que no puede tener esa precedencia; por eso los `~~` que el HTML convierte
// en <del> se marcan antes, sobre el texto entero, y ningún otro pattern
// acepta un match que se lleve solo una de las dos marcas.

// Marcas que ocupan el lugar de cada `~~` de apertura y de cierre. Miden lo
// mismo que el delimitador y no son espacio, así que una negrita abre pegada
// a ellas como en el HTML abre pegada a <del>.
const (
	docxStrikeOpen  = "\x01\x01"
	docxStrikeClose = "\x02\x02"
)

var (
	// docxStrikeSourcePattern y docxHighlightSourcePattern son copias de
	// inlineStrikethroughPattern e inlineHighlightPattern de core, que no
	// se exportan.
	docxStrikeSourcePattern    = regexp.MustCompile(`~~([^\s\p{Zs}].*?)~~`)
	docxHighlightSourcePattern = regexp.MustCompile(`==([^\s\p{Zs}].*?)==`)
	docxStrikeMarkPattern      = regexp.MustCompile(docxStrikeOpen + `(.*?)` + docxStrikeClose)
	docxStrikeMarkRemover      = strings.NewReplacer(docxStrikeOpen, "", docxStrikeClose, "")
	// docxStrikeMarkRestorer devuelve los `~~` en lo que se escribe tal
	// cual. El walker no siempre empareja los code spans como core, y ahí
	// una marca puede caer en un código, en un destino o en la etiqueta de
	// un vínculo sin su pareja.
	docxStrikeMarkRestorer = strings.NewReplacer(docxStrikeOpen, "~~", docxStrikeClose, "~~")
)

// docxMarkStrike devuelve content, del mismo largo, con los `~~` que el HTML
// convierte en <del> cambiados por las marcas. Como en el HTML, no cuentan los
// que están en un code span, en el destino o el título de un vínculo o una
// imagen, o escapados (`\~`), ni el par que cruza un borde de un ==resaltado==.
func docxMarkStrike(content string) string {
	if !strings.Contains(content, "~~") {
		return content
	}
	masked := []byte(docxMaskEscapes(docxMaskLinkDestinations(content)))
	if strings.Contains(content, "`") {
		for _, sp := range markdownCodeSpans(content) {
			for i := sp[0]; i < sp[1]; i++ {
				if masked[i] != '\n' {
					masked[i] = 'x'
				}
			}
		}
	}
	highlights := docxHighlightSourcePattern.FindAllIndex(masked, -1)
	b := []byte(content)
	first := 0
	for _, loc := range docxStrikeSourcePattern.FindAllIndex(masked, -1) {
		// Ni los tachados ni los resaltados se enciman, así que los que
		// terminan antes de este tachado tampoco tocan los que siguen.
		for first < len(highlights) && highlights[first][1] <= loc[0] {
			first++
		}
		if docxStrikeCrosses(loc[0]+2, loc[1]-2, highlights[first:]) {
			continue
		}
		copy(b[loc[0]:], docxStrikeOpen)
		copy(b[loc[1]-2:], docxStrikeClose)
	}
	return string(b)
}

// docxStrikeCrosses dice si el tramo [from, to) se lleva solo uno de los dos
// delimitadores de algún resaltado. highlights va en orden.
func docxStrikeCrosses(from, to int, highlights [][]int) bool {
	inside := func(a int) bool { return from <= a && a+2 <= to }
	for _, h := range highlights {
		if h[0] >= to {
			break
		}
		if inside(h[0]) != inside(h[1]-2) {
			return true
		}
	}
	return false
}

// docxDropStrike es content sin los `~~` que el DOCX escribe como tachado:
// lo que se ve, para medir las columnas de una tabla.
func docxDropStrike(content string) string {
	return docxStrikeMarkRemover.Replace(docxMarkStrike(content))
}

// docxStrikeMarks son las posiciones de las marcas de content, en orden:
// apertura y cierre alternados, porque los tachados no se anidan.
func docxStrikeMarks(content string) []int {
	var marks []int
	for i := 0; i+1 < len(content); i++ {
		if m := content[i : i+2]; m == docxStrikeOpen || m == docxStrikeClose {
			marks = append(marks, i)
			i++
		}
	}
	return marks
}

// docxStrikeBalanced dice si [from, to) tiene las dos marcas de cada tachado
// que toca.
func docxStrikeBalanced(marks []int, from, to int) bool {
	i, _ := slices.BinarySearch(marks, from)
	j, _ := slices.BinarySearch(marks, to)
	return i == j || i%2 == 0 && j%2 == 0
}

// docxStrikeBound descarta los matches de next que cruzan un borde de un
// tachado y sigue buscando después de cada uno, como core deja literal el
// match entero (replaceFormat). Uno que empieza dentro de un code span no
// existe para core, que ya lo escondió: ahí se sigue desde el fin del código,
// para no saltarse la apertura que venga después. from, y con él el inicio de
// cada match, solo crece.
func docxStrikeBound(marks []int, codeSpans [][]int, next func(from int) []int) func(from int) []int {
	k := 0
	return func(from int) []int {
		loc := next(from)
		for loc != nil && !docxStrikeBalanced(marks, loc[0], loc[1]) {
			resume := loc[1]
			for k < len(codeSpans) && codeSpans[k][1] <= loc[0] {
				k++
			}
			if k < len(codeSpans) && codeSpans[k][0] <= loc[0] {
				resume = min(resume, codeSpans[k][1])
			}
			loc = next(resume)
		}
		return loc
	}
}

// docxStrikePattern escribe tachado lo que va entre las marcas; adentro puede
// ir cualquier otro Markdown en línea. Va en cada lista de patterns: un texto
// marcado que se recorre sin él dejaría las marcas en el .docx.
func (g *DOCXGenerator) docxStrikePattern() docxInlinePattern {
	return docxInlinePattern{
		regex: docxStrikeMarkPattern,
		// emphasis: también envuelve texto que se mide sin sus marcas (ver
		// docxHeaderRunes).
		emphasis: true,
		apply: func(p domain.Paragraph, text string, _ string, _ string, postRun func(r domain.Run) error) error {
			strike := func(r domain.Run) error {
				if err := r.SetStrike(true); err != nil {
					return err
				}
				if postRun != nil {
					return postRun(r)
				}
				return nil
			}
			return g.walkDocxInlinePatterns(p, text, g.docxInlinePatterns(), strike)
		},
	}
}
