// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"golang.org/x/text/unicode/norm"
)

// Ancho fijo o autoajuste en las tablas de datos.
//
// Con autoajuste (el valor por omisión de Word) los anchos que escribe
// docxTableColumnWidths son una preferencia: una palabra que no se puede
// partir ensancha su columna, y si las palabras más largas de todas las
// columnas juntas no caben, la tabla rebasa el ancho del área de texto: se
// mete en el margen derecho y, si es más ancha, se sale de la hoja. Con
// ancho fijo (w:tblLayout fixed) los anchos escritos son la verdad y Word
// parte lo que no cabe, así que el reparto tiene que medir bien o parte
// palabras que con autoajuste salían enteras ("Telecomunicacion/es").
//
// La regla: una tabla se queda en autoajuste, exactamente como antes, salvo
// que ni la cota inferior quepa (docxTextMeter.tableOverflows): la palabra
// irrompible más larga de cada columna, medida del lado angosto (ver
// docxFitLowerBound) y con el relleno de la celda, sumada en todas las
// columnas. Si eso rebasa el ancho que la tabla tiene de verdad (el del
// área de texto, o el de la caja si va dentro de un aviso o una cita), la
// tabla lo rebasaría con seguridad, aunque fuera solo hacia el margen, y
// pasa a ancho fijo con el reparto de docxTextMeter.fixedColumnWidths. Una
// tabla dudosa se queda en autoajuste.
//
// En autoajuste los anchos escritos también importan: LibreOffice los toma
// como la verdad. Si alguno no alcanza para una palabra que se puede
// proteger, se reparten de nuevo (ver docxTextMeter.wholeWordWidths).

// docxGlyphAdvance es el avance de cada carácter ASCII imprimible (de U+0020
// a U+007E), en centésimas de em, normal y en negrita.
//
// Los números salen de medir: son los avances de Segoe UI y Segoe UI Bold
// en los PDF que exportó Word para Mac de los documentos de prueba
// (tablas, informe, avisos-url y superficies), redondeados a centésimas.
// Los caracteres que no aparecían en esos PDF se estimaron a partir de
// letras parecidas: en normal !"$&'()*+;<=?@KQWXZ[\]^`{|}~ y en negrita
// !"$%&'*+,-/0789;<=>?@GHJKQWYZ[\]^_`{|}~. Contra los anchos que midió
// Word en la tabla de superficies, el error es de menos de 1 % por palabra
// (ver TestDOCXTextMeter_Calibration); el kerning de Word deja la palabra
// real hasta 1 % más angosta que la suma.
//
// Con otra fuente proporcional la tabla es una aproximación: Calibri mide
// cerca de 8 % menos que Segoe UI, y Georgia no se midió.
var docxGlyphAdvance = [95][2]uint8{
	{27, 28}, {26, 30}, {37, 43}, {59, 59}, {54, 58}, {82, 85}, {80, 83}, {21, 24}, // ␠ ! " # $ % & '
	{30, 37}, {30, 37}, {41, 44}, {68, 68}, {22, 27}, {40, 42}, {22, 27}, {39, 42}, // ( ) * + , - . /
	{54, 58}, {54, 58}, {54, 58}, {54, 58}, {54, 58}, {54, 58}, {54, 58}, {54, 58}, // 0 1 2 3 4 5 6 7
	{54, 58}, {54, 58}, {22, 27}, {22, 27}, {68, 68}, {68, 68}, {68, 68}, {42, 45}, // 8 9 : ; < = > ?
	{95, 96}, {64, 70}, {57, 64}, {62, 62}, {70, 74}, {51, 53}, {49, 52}, {69, 72}, // @ A B C D E F G
	{71, 75}, {27, 32}, {36, 40}, {58, 64}, {47, 51}, {90, 96}, {75, 79}, {75, 76}, // H I J K L M N O
	{56, 61}, {75, 76}, {60, 65}, {53, 56}, {52, 59}, {69, 72}, {62, 67}, {95, 100}, // P Q R S T U V W
	{60, 66}, {55, 61}, {56, 58}, {30, 37}, {39, 42}, {30, 37}, {68, 68}, {42, 42}, // X Y Z [ \ ] ^ _
	{27, 30}, {51, 54}, {59, 62}, {46, 48}, {59, 62}, {52, 54}, {31, 38}, {59, 62}, // ` a b c d e f g
	{57, 60}, {24, 28}, {24, 28}, {50, 56}, {24, 28}, {86, 92}, {57, 60}, {59, 61}, // h i j k l m n o
	{59, 62}, {59, 62}, {35, 40}, {42, 44}, {34, 39}, {57, 60}, {48, 54}, {72, 80}, // p q r s t u v w
	{46, 55}, {48, 54}, {45, 48}, {30, 37}, {24, 27}, {30, 37}, {68, 68}, // x y z { | } ~
}

const (
	// docxCellTextPadTwips es lo que una celda le quita al ancho de su
	// texto según el XML: los márgenes por omisión de Word
	// (docxBoxCellMargin por lado; la tabla no escribe w:tblCellMar) y la
	// sangría del párrafo (docxCellPadH por lado), 168 twips por lado. En el
	// PDF de Word el texto empieza unos 175 twips dentro del borde de su
	// columna (7 más que el XML); el lado derecho no se pudo medir. Para la
	// cota inferior se usa lo del XML, el lado angosto; el reparto fijo usa
	// docxCellPaddingTwips (360), que cubre los dos lados medidos así.
	docxCellTextPadTwips = 2*docxBoxCellMargin + 2*docxCellPadH
	// docxCellTextPadNarrowTwips es lo mismo en una columna sin sangría (ver
	// docxCellPadMinWidth).
	docxCellTextPadNarrowTwips = 2 * docxBoxCellMargin

	// docxFitLowerBound vuelve la estimación de una fuente proporcional una
	// cota inferior: la tabla de avances es de Segoe UI y una fuente más
	// angosta (Calibri mide cerca de 8 % menos) haría pasar a fijo una tabla
	// que con autoajuste cabía. Una monoespaciada se mide exacta.
	docxFitLowerBound = 0.90

	// docxSubstituteFactor es cuánto más ancha que la del tema puede ser la
	// fuente con que se dibuja de verdad si la del tema no está: Noto Sans, la
	// sustituta de Segoe UI en LibreOffice para Linux, mide hasta 8 % más.
	docxSubstituteFactor = 1.08

	// docxMonoEm es el avance de una fuente monoespaciada (Courier New, Menlo,
	// DejaVu Sans Mono y casi todas miden 0.6 em); docxConsolasEm, el de
	// Consolas, más angosta (en el PDF de Word, 5.5 pt por carácter a 10 pt).
	docxMonoEm     = 0.60
	docxConsolasEm = 0.55

	// docxMeterError es el error que se acepta del estimador (ver
	// TestDOCXTextMeter_Calibration); los escalones de una tabla fija lo
	// suman para que una palabra protegida no quede justa.
	docxMeterError = 0.015

	// docxFixedMinColumnTwips es el piso de una columna de una tabla fija
	// (ver fixedColumnWidths): los márgenes de la celda y un em a 12 pt.
	docxFixedMinColumnTwips = 2*docxBoxCellMargin + 240
)

// docxRenderedHalfPoints es el tamaño, en medios puntos, con que Word dibuja
// una run a la que se le pidió halfPoints: el mismo. Antes docxgo no escribía
// w:sz a 11 pt ni el documento declaraba un tamaño por omisión, y Word para
// Mac dibujaba ese cuerpo a 12 pt; ahora docDefaults lleva el tamaño del
// cuerpo y finishDOCXPackage devuelve el w:sz de 11 pt (restoreRunSizes).
// Un tamaño sin valor es el del cuerpo por omisión del CSS.
func docxRenderedHalfPoints(halfPoints int) int {
	if halfPoints <= 0 {
		return docxHalfPoints(11)
	}
	return halfPoints
}

// docxMonoAdvance es el avance en em de una fuente monoespaciada por su
// nombre, o 0 si la fuente no parece monoespaciada.
func docxMonoAdvance(family string) float64 {
	f := strings.ToLower(family)
	if strings.Contains(f, "consolas") {
		return docxConsolasEm
	}
	for _, k := range []string{"courier", "mono", "menlo", "monaco", "code"} {
		if strings.Contains(f, k) {
			return docxMonoEm
		}
	}
	return 0
}

// docxTextKind es el estilo de un tramo de texto de una celda, para medirlo.
type docxTextKind uint8

const (
	docxTextPlain docxTextKind = iota
	docxTextBold
	docxTextCode
)

type docxStyledRune struct {
	r    rune
	kind docxTextKind
}

// docxTextMeter mide texto de tabla como lo dibuja Word: con la tabla de
// avances (o el ancho fijo de una monoespaciada) y al tamaño que Word usa de
// verdad. Las medidas son en twips. Con lower, el texto en fuente
// proporcional se mide con docxFitLowerBound; con substitute, con
// docxSubstituteFactor.
type docxTextMeter struct {
	bodyEm, codeEm     float64 // twips por em del cuerpo y del código en línea
	bodyMono, codeMono float64 // avance de la monoespaciada en em, o 0
	lower              bool
	substitute         bool
}

func (g *DOCXGenerator) docxTableMeter() docxTextMeter {
	body := docxRenderedHalfPoints(g.parseSize(g.style.FontSizeBase))
	code := body
	if hp := g.parseSize(g.style.FontSizeCode); hp > 0 {
		code = docxRenderedHalfPoints(hp)
	}
	// Un medio punto son 10 twips, así que un em de N medios puntos mide
	// 10·N twips.
	return docxTextMeter{
		bodyEm:   float64(body) * 10,
		codeEm:   float64(code) * 10,
		bodyMono: docxMonoAdvance(g.style.FontFamily),
		codeMono: docxMonoAdvance(g.style.CodeFontFamily),
	}
}

// advance es el avance de r en twips.
func (m docxTextMeter) advance(r rune, kind docxTextKind) float64 {
	if kind == docxTextCode {
		if m.codeMono > 0 {
			return m.codeMono * m.codeEm
		}
		return docxGlyphEm(r, false) * m.codeEm * m.proportionalFactor()
	}
	if m.bodyMono > 0 {
		return m.bodyMono * m.bodyEm
	}
	return docxGlyphEm(r, kind == docxTextBold) * m.bodyEm * m.proportionalFactor()
}

func (m docxTextMeter) proportionalFactor() float64 {
	switch {
	case m.lower:
		return docxFitLowerBound
	case m.substitute:
		return docxSubstituteFactor
	}
	return 1
}

// docxGlyphEm es el avance de r en em según docxGlyphAdvance. Una letra
// acentuada mide lo que su base (en Segoe UI, "á" y "a" miden lo mismo); una
// marca combinante, un carácter de formato (ZWJ, espacio de ancho cero) o un
// selector de variación no avanzan; un carácter de escritura ancha (chino,
// japonés, coreano) mide un em; lo que no está en la tabla mide como una
// letra ancha.
func docxGlyphEm(r rune, bold bool) float64 {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}
	col := 0
	if bold {
		col = 1
	}
	if r < 0x20 || r > 0x7e {
		if base, _ := utf8.DecodeRuneInString(norm.NFD.String(string(r))); base >= 0x20 && base <= 0x7e {
			r = base
		}
	}
	if r >= 0x20 && r <= 0x7e {
		return float64(docxGlyphAdvance[r-0x20][col]) / 100
	}
	switch {
	case r == ' ' || r == ' ':
		return float64(docxGlyphAdvance[0][col]) / 100
	case r == '–':
		return 0.5
	case r == '—':
		return 1
	case r == '·' || r == '•':
		return 0.4
	case docxWideRune(r):
		return 1
	}
	return 0.62
}

// docxBreakAfter dice si Word puede cortar el renglón después de r dentro
// de una palabra: el guion y las rayas. La diagonal, el guion bajo y el punto
// no cortan, así que una ruta o un identificador es una sola pieza.
func docxBreakAfter(r rune) bool {
	return r == '-' || r == '‐' || r == '–' || r == '—'
}

// docxBreakSpace dice si r es un espacio donde se corta el renglón (no el
// espacio duro).
func docxBreakSpace(r rune) bool {
	return unicode.IsSpace(r) && r != ' ' && r != ' ' && r != ' '
}

// docxWideRune dice si r es de una escritura ancha (chino, japonés,
// coreano), donde Word corta el renglón entre dos caracteres cualesquiera.
func docxWideRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// pieces son los anchos de las piezas que Word no parte de rs: entre
// espacios, después de un guion, en un espacio de ancho cero o un guion
// opcional (U+200B, U+00AD) y entre caracteres de escritura ancha.
func (m docxTextMeter) pieces(rs []docxStyledRune) []float64 {
	var out []float64
	w, n := 0.0, 0
	flush := func() {
		if n > 0 {
			out = append(out, w)
		}
		w, n = 0, 0
	}
	for _, sr := range rs {
		if docxBreakSpace(sr.r) || sr.r == '\u200b' || sr.r == '\u00ad' {
			flush()
			continue
		}
		if docxWideRune(sr.r) {
			flush()
			out = append(out, m.advance(sr.r, sr.kind))
			continue
		}
		w += m.advance(sr.r, sr.kind)
		n++
		if docxBreakAfter(sr.r) && n > 1 {
			flush()
		}
	}
	flush()
	return out
}

// whole es el ancho de rs completo.
func (m docxTextMeter) whole(rs []docxStyledRune) float64 {
	w := 0.0
	for _, sr := range rs {
		w += m.advance(sr.r, sr.kind)
	}
	return w
}

// docxInlineSyntax son los patrones del Markdown en línea, solo para saber
// qué tramos reconoce el DOCX: no se usa su apply.
var docxInlineSyntax = sync.OnceValue(func() []docxInlinePattern {
	return (&DOCXGenerator{}).docxInlinePatterns()
})

// docxHeaderRunes es el texto que se ve de un encabezado, con su estilo: todo
// en negrita menos el código (ver renderTable). Solo los tramos que el DOCX
// reconoce como Markdown se leen sin marcas (docxCellRunes); lo demás sale
// tal cual y así se mide: "__init__", "Costo [USD]" y "2**3" ocupan todos sus
// caracteres.
func docxHeaderRunes(header string) []docxStyledRune {
	return docxMarkedHeaderRunes(docxMarkStrike(header))
}

// docxMarkedHeaderRunes es docxHeaderRunes sobre un texto con los tachados ya
// marcados.
func docxMarkedHeaderRunes(header string) []docxStyledRune {
	var out []docxStyledRune
	for _, seg := range docxInlineSegments(header, docxInlineSyntax()) {
		text := header[seg.start:seg.end]
		if seg.pattern < 0 {
			for _, r := range docxUnescapeDelimiters(text) {
				out = append(out, docxStyledRune{r, docxTextBold})
			}
			continue
		}
		if docxInlineSyntax()[seg.pattern].emphasis {
			out = append(out, docxMarkedHeaderRunes(seg.inner)...)
			continue
		}
		for _, sr := range docxCellRunes(docxStrikeMarkRemover.Replace(text)) {
			if sr.kind == docxTextPlain {
				sr.kind = docxTextBold
			}
			out = append(out, sr)
		}
	}
	return out
}

// docxHeaderText es el texto que se ve de un encabezado, sin las marcas del
// Markdown en línea: el que cuenta para el ancho de su columna.
func docxHeaderText(header string) string {
	var b strings.Builder
	for _, sr := range docxHeaderRunes(header) {
		b.WriteRune(sr.r)
	}
	return b.String()
}

// docxCellAutolink es un autolink de CommonMark (<https://...>): sale el
// destino sin los picos.
var docxCellAutolink = regexp.MustCompile(`<((?:https?|mailto|ftp):[^>\s]*)>`)

// docxCellSpanAttrs son los atributos de un span ([Ctrl]{.kbd}), que no
// salen en el texto.
var docxCellSpanAttrs = regexp.MustCompile(`\]\{[^}]*\}`)

// docxCellImage es una imagen Markdown: en la celda sale la imagen, a lo
// más del ancho de la columna, y no su texto alternativo, así que no cuenta.
var docxCellImage = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)

// docxCellRunes es el texto que se ve de una celda, con su estilo: el
// código en línea en la fuente de código, la negrita como negrita, sin los
// destinos de vínculos ni las marcas. Es una lectura aproximada del Markdown
// en línea, suficiente para medir.
func docxCellRunes(cell string) []docxStyledRune {
	cell = docxDropStrike(cell)
	var out []docxStyledRune
	bold := false
	plain := func(s string) {
		s = docxCellImage.ReplaceAllString(s, " ")
		s = docxCellLinkDest.ReplaceAllString(s, "]")
		s = docxCellSpanAttrs.ReplaceAllString(s, "]")
		s = docxCellAutolink.ReplaceAllString(s, "$1")
		for i := 0; i < len(s); {
			switch {
			case strings.HasPrefix(s[i:], "**") || strings.HasPrefix(s[i:], "__"):
				bold = !bold
				i += 2
				continue
			case s[i] == '\\' && i+1 < len(s) && s[i+1] < utf8.RuneSelf && unicode.IsPunct(rune(s[i+1])):
				i++
			case s[i] == '[' || s[i] == ']' || s[i] == '*' || (s[i] == '!' && i+1 < len(s) && s[i+1] == '['):
				i++
				continue
			case s[i] == '_' && docxEmphasisUnderscore(s, i):
				i++
				continue
			}
			r, size := utf8.DecodeRuneInString(s[i:])
			kind := docxTextPlain
			if bold {
				kind = docxTextBold
			}
			out = append(out, docxStyledRune{r, kind})
			i += size
		}
	}
	from := 0
	for _, span := range markdownCodeSpans(cell) {
		plain(cell[from:span[0]])
		ticks := 0
		for span[0]+ticks < span[1] && cell[span[0]+ticks] == '`' {
			ticks++
		}
		inner := cell[span[0]+ticks : span[1]-ticks]
		if len(inner) >= 2 && inner[0] == ' ' && inner[len(inner)-1] == ' ' && strings.TrimSpace(inner) != "" {
			inner = inner[1 : len(inner)-1]
		}
		for _, r := range inner {
			out = append(out, docxStyledRune{r, docxTextCode})
		}
		from = span[1]
	}
	plain(cell[from:])
	return out
}

// docxEmphasisUnderscore dice si el guion bajo de s[i] abre o cierra un
// énfasis (_cursiva_): está al principio o al final de una palabra. Uno en
// medio (un_identificador) es texto.
func docxEmphasisUnderscore(s string, i int) bool {
	edge := func(j int) bool {
		if j < 0 || j >= len(s) {
			return true
		}
		c := s[j]
		return c == ' ' || c == '\t' || c == '\n' || strings.IndexByte(".,;:!?()", c) >= 0
	}
	start, end := i, i
	for start > 0 && s[start-1] == '_' {
		start--
	}
	for end+1 < len(s) && s[end+1] == '_' {
		end++
	}
	return edge(start-1) || edge(end+1)
}

// widestPieces es, por columna, el ancho de la pieza más ancha de su
// encabezado y sus celdas.
func (m docxTextMeter) widestPieces(elem *ast.TableElement, numCols int) []float64 {
	widest := make([]float64, numCols)
	take := func(j int, rs []docxStyledRune) {
		for _, w := range m.pieces(rs) {
			widest[j] = max(widest[j], w)
		}
	}
	for j, h := range elem.Headers {
		take(j, docxHeaderRunes(h))
	}
	for _, row := range elem.Rows {
		for j := 0; j < numCols && j < len(row); j++ {
			take(j, docxCellRunes(row[j]))
		}
	}
	return widest
}

// tableOverflows dice si la tabla rebasaría room (el ancho del área de
// texto, o el de la caja que la contiene) con autoajuste aun en el caso
// optimista: la pieza más ancha de cada columna medida del lado angosto, más
// el relleno de la celda que de verdad tendrá con widths (los anchos de
// docxTableColumnWidths: la sangría depende de ellos). Basta con que la
// rebase hacia el margen derecho; no hace falta que se salga de la hoja.
func (m docxTextMeter) tableOverflows(elem *ast.TableElement, numCols, room int, widths []int) bool {
	m.lower = true
	need := 0.0
	for j, w := range m.widestPieces(elem, numCols) {
		pad := docxCellTextPadNarrowTwips
		if widths[j] >= docxCellPadMinWidth {
			pad = docxCellTextPadTwips
		}
		need += w + float64(pad)
	}
	return need > float64(room)
}

// fixedColumnWidths reparte available entre las columnas de una tabla de
// ancho fijo. Cada columna pide su need (docxFixedColumnNeeds): el ancho que
// deja entera su pieza protegible más ancha. Si los needs caben, cada
// columna recibe el suyo como mínimo. Si no caben, el mínimo sale de un
// reparto de nivel de agua (docxWaterLevel): las columnas que piden poco
// reciben lo que piden y las demás, el mismo ancho entre ellas. Así dos
// columnas con el mismo contenido reciben lo mismo, y ninguna se queda
// corta mientras otra tenga ancho de sobra.
//
// Antes los mínimos salían de un bucle voraz que siempre daba el escalón
// más barato: una columna que ya había subido seguía subiendo por escalones
// chicos y otra con el mismo contenido se quedaba en el piso (doce meses con
// "1,250" salían unos a 940 twips y otros a 459).
//
// Sobre esos mínimos, lo que sobra se reparte como en docxTableColumnWidths,
// proporcional al texto de cada columna (docxSpreadColumns). La suma es
// siempre available.
func (m docxTextMeter) fixedColumnWidths(elem *ast.TableElement, numCols, available int) []int {
	mins := docxWaterLevel(m.fixedColumnNeeds(elem, numCols, available), available)
	return docxSpreadColumns(docxColumnWeights(elem, numCols), mins, available)
}

// wholeWordWidths corrige los anchos de una tabla con autoajuste (widths, los
// de docxTableColumnWidths) cuando dejan partida una palabra que cabe en otro
// reparto. La tabla sigue en autoajuste.
//
// Word ensancha solo la columna de una palabra que no cabe, pero LibreOffice
// respeta el ancho escrito y la parte. docxTableColumnWidths cuenta
// caracteres, del lado holgado: en una tabla de seis columnas su suma no
// cabía, la última columna perdía toda su protección y salía "Implementad/o:"
// aunque, medidas, las palabras de las seis cabían.
//
// Se comparan los anchos que ya había con los de fixedColumnWidths, medidos
// con la fuente del tema y con una sustituta más ancha (docxSubstituteFactor):
// donde no está Segoe UI, LibreOffice dibuja con otra, y un reparto justo para
// la del tema partía palabras que antes salían enteras. Gana el que parte
// menos palabras contando las dos medidas; si empatan, el que ya había. A una
// columna le puede faltar la holgura que docxCellPaddingTwips tiene sobre el
// relleno del XML sin partir nada.
func (m docxTextMeter) wholeWordWidths(elem *ast.TableElement, numCols, available int, widths []int) []int {
	wide := m
	wide.substitute = true
	meters := []docxTextMeter{wide, m}
	needs := make([][]int, numCols) // de cada palabra protegible, por columna
	for _, meter := range meters {
		meter.protectedNeeds(elem, numCols, available, func(j, need int) {
			needs[j] = append(needs[j], need-(docxCellPaddingTwips-docxCellTextPadTwips))
		})
	}
	broken := func(ws []int) int {
		n := 0
		for j, w := range ws {
			for _, need := range needs[j] {
				if w < need {
					n++
				}
			}
		}
		return n
	}
	best, fewest := widths, broken(widths)
	for _, meter := range meters {
		if fewest == 0 {
			break
		}
		ws := meter.fixedColumnWidths(elem, numCols, available)
		if n := broken(ws); n < fewest {
			best, fewest = ws, n
		}
	}
	return best
}

// fixedColumnNeeds es, por columna, el ancho que deja entera su pieza
// protegible más ancha (docxColumnNeed), y nunca menos que el piso: los
// márgenes de la celda y un em a 12 pt (docxFixedMinColumnTwips), o la parte
// igual (available/numCols) si ni el piso alcanza.
//
// Las piezas son las de m.pieces más cada ID corto entero (ver
// docxIsShortToken). Una pieza no es protegible si su need pasa de media
// hoja (una ruta, una URL, un identificador gigante: se parte en cualquier
// tabla y protegerla dejaría sin ancho a las demás) o del doble de la parte
// igual: en la tabla de 12 columnas de "tablas", proteger
// "Electroencefalografistas" (2861 twips) dejaba "Supercalifragilístico…" y
// "Anticonstitucionalísimamente" en columnas de tres letras por renglón. Una
// columna sin piezas protegibles pide el piso.
func (m docxTextMeter) fixedColumnNeeds(elem *ast.TableElement, numCols, available int) []int {
	floor := min(docxFixedMinColumnTwips, available/numCols)
	needs := make([]int, numCols)
	for j := range needs {
		needs[j] = floor
	}
	m.protectedNeeds(elem, numCols, available, func(j, need int) {
		needs[j] = max(needs[j], need)
	})
	return needs
}

// protectedNeeds llama a visit con la columna y el need de cada pieza
// protegible de la tabla (ver fixedColumnNeeds), una vez por aparición.
func (m docxTextMeter) protectedNeeds(elem *ast.TableElement, numCols, available int, visit func(j, need int)) {
	limit := min(available/2, 2*available/numCols)
	take := func(j int, w float64) {
		if n := docxColumnNeed(w); n <= limit {
			visit(j, n)
		}
	}
	for j, h := range elem.Headers {
		for _, w := range m.pieces(docxHeaderRunes(h)) {
			take(j, w)
		}
	}
	for _, row := range elem.Rows {
		for j := 0; j < numCols && j < len(row); j++ {
			rs := docxCellRunes(row[j])
			for _, w := range m.pieces(rs) {
				take(j, w)
			}
			if docxIsShortToken(row[j]) {
				take(j, m.whole(rs))
			}
		}
	}
}

// docxColumnNeed es el ancho de una columna donde un texto de w twips cabe
// entero: w con docxMeterError más el relleno que tendrá la celda.
//
// El relleno depende del ancho que se busca: una columna de menos de
// docxCellPadMinWidth no lleva sangría y su relleno es
// docxCellPaddingTwips - 2·docxCellPadH (240: los márgenes de Word y la
// misma holgura de 24 twips sobre el XML que tiene docxCellPaddingTwips;
// es el relleno con que renderTable acota las imágenes de una columna así).
// El relleno angosto se usa solo si la columna sigue siendo angosta aun con
// el relleno completo; si no, se pide el completo. Así el need sirve para
// cualquier ancho mayor: una columna angosta que el reparto ensancha hasta
// docxCellPadMinWidth gana la sangría, pero le queda
// docxCellPadMinWidth - docxCellPaddingTwips (696 twips) de texto, más que
// el texto que se protegió. Con el corte en el relleno angosto, un texto de
// 700 a 815 twips pediría un ancho de 940 a 1055 que, ensanchado a 1056 o
// un poco más, ya no le alcanza.
func docxColumnNeed(w float64) int {
	text := int(math.Ceil(w * (1 + docxMeterError)))
	if text+docxCellPaddingTwips < docxCellPadMinWidth {
		return text + docxCellPaddingTwips - 2*docxCellPadH
	}
	return text + docxCellPaddingTwips
}

// docxWaterLevel reparte available como mínimos de columna según needs, con
// equidad max-min. Si los needs caben, cada columna recibe el suyo. Si no,
// se busca el nivel L en que la suma de min(need, L) es available: las
// columnas que piden menos que L reciben lo que piden y las demás reciben L
// (con el residuo de la división repartido de a un twip, así que difieren a
// lo más en 1). Entonces la suma es exactamente available. Como ningún need
// es menor que el piso y el piso no pasa de available/len(needs), L nunca
// queda bajo el piso.
func docxWaterLevel(needs []int, available int) []int {
	out := slices.Clone(needs)
	total := 0
	for _, n := range needs {
		total += n
	}
	if total <= available {
		return out
	}
	order := make([]int, len(needs))
	for j := range order {
		order[j] = j
	}
	slices.SortStableFunc(order, func(a, b int) int { return needs[a] - needs[b] })
	left, rest := available, len(needs)
	for k, j := range order {
		if needs[j]*rest <= left {
			left -= needs[j]
			rest--
			continue
		}
		// De aquí en adelante ninguna columna alcanza su need: todas
		// reciben el nivel.
		level, extra := left/rest, left%rest
		for i, j := range order[k:] {
			out[j] = level
			if i < extra {
				out[j]++
			}
		}
		break
	}
	return out
}
