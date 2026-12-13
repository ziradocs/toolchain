// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mmonterroca/docxgo/v2/pkg/constants"
	"go.ziradocs.com/core/v2/ast"
	"golang.org/x/text/unicode/norm"
)

// Ancho fijo o autoajuste en las tablas de datos.
//
// Con autoajuste (el valor por omisión de Word) los anchos que escribe
// docxTableColumnWidths son una preferencia: una palabra que no se puede
// partir ensancha su columna, y si las palabras más largas de todas las
// columnas juntas no caben, la tabla se sale por la derecha de la hoja. Con
// ancho fijo (w:tblLayout fixed) los anchos escritos son la verdad y Word
// parte lo que no cabe, así que el reparto tiene que medir bien o parte
// palabras que con autoajuste salían enteras ("Telecomunicacion/es").
//
// La regla: una tabla se queda en autoajuste, exactamente como antes, salvo
// que ni la cota inferior quepa (docxTextMeter.tableOverflows): la palabra
// irrompible más larga de cada columna, medida del lado angosto (ver
// docxFitLowerBound) y con el relleno de la celda, sumada en todas las
// columnas. Si eso ya no cabe en el ancho que la tabla tiene de verdad, se
// saldría con seguridad y pasa a ancho fijo con el reparto de
// docxTextMeter.fixedColumnWidths. Una tabla dudosa se queda como estaba.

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
	// docxWordDefaultHalfPoints es el tamaño con que Word dibuja una run
	// sin w:sz. docxgo no escribe w:sz cuando el tamaño es su valor por
	// omisión (constants.DefaultFontSize, 22 medios puntos) y el documento
	// no declara un tamaño por omisión, así que el cuerpo de 11 pt de los
	// temas sale a 12 pt en Word para Mac: en los datos de calibración un em
	// mide 240 twips, no 220.
	docxWordDefaultHalfPoints = 24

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
// una run a la que se le pidió halfPoints (ver docxWordDefaultHalfPoints).
func docxRenderedHalfPoints(halfPoints int) int {
	if halfPoints <= 0 || halfPoints == constants.DefaultFontSize {
		return docxWordDefaultHalfPoints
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
// proporcional se mide con docxFitLowerBound.
type docxTextMeter struct {
	bodyEm, codeEm     float64 // twips por em del cuerpo y del código en línea
	bodyMono, codeMono float64 // avance de la monoespaciada en em, o 0
	lower              bool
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
	if m.lower {
		return docxFitLowerBound
	}
	return 1
}

// docxGlyphEm es el avance de r en em según docxGlyphAdvance. Una letra
// acentuada mide lo que su base (en Segoe UI, "á" y "a" miden lo mismo); un
// carácter de escritura ancha (chino, japonés, coreano) mide un em; lo que no
// está en la tabla mide como una letra ancha.
func docxGlyphEm(r rune, bold bool) float64 {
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

// docxHeaderRunes es el texto de un encabezado tal como sale (todo en
// negrita, sin Markdown en línea; ver renderTable).
func docxHeaderRunes(header string) []docxStyledRune {
	var out []docxStyledRune
	for _, r := range docxUnescapeDelimiters(header) {
		out = append(out, docxStyledRune{r, docxTextBold})
	}
	return out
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

// tableOverflows dice si la tabla se saldría de room con autoajuste aun en
// el caso optimista: la pieza más ancha de cada columna medida del lado
// angosto, más el relleno de la celda que de verdad tendrá con widths (los
// anchos de docxTableColumnWidths: la sangría depende de ellos).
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
// ancho fijo. Primero protege las palabras que sí pueden caber: cada pieza
// de una columna (y cada ID corto entero, ver docxIsShortToken) es un
// escalón de ancho, su medida con docxMeterError más docxCellPaddingTwips;
// mientras alcance, la
// columna a la que le cuesta menos subir al siguiente escalón sube. Así
// entran primero los encabezados cortos ("Método") y los valores cortos
// ("DELETE", "Pendiente"), y todas parten de un piso
// (docxFixedMinColumnTwips). Una pieza de más de media página (una ruta, una
// URL, un identificador gigante) no es escalón: se parte en cualquier tabla
// y protegerla dejaría sin ancho a las demás. Tampoco una de más del doble de
// una parte igual (available/numCols): en la tabla de 12 columnas de
// "tablas", proteger "Electroencefalografistas" (2861 twips) dejaba
// "Supercalifragilístico…" y "Anticonstitucionalísimamente" en columnas de
// 500 a 700 twips, de tres letras por renglón. Lo que sobra se reparte como en
// docxTableColumnWidths, proporcional al texto de cada columna y sin bajar
// ninguna de su escalón. La suma es siempre available.
func (m docxTextMeter) fixedColumnWidths(elem *ast.TableElement, numCols, available int) []int {
	steps := make([][]int, numCols)
	limit := min(available/2, 2*available/numCols)
	add := func(j int, w float64) {
		if s := int(math.Ceil(w*(1+docxMeterError))) + docxCellPaddingTwips; s <= limit {
			steps[j] = append(steps[j], s)
		}
	}
	for j, h := range elem.Headers {
		for _, w := range m.pieces(docxHeaderRunes(h)) {
			add(j, w)
		}
	}
	for _, row := range elem.Rows {
		for j := 0; j < numCols && j < len(row); j++ {
			rs := docxCellRunes(row[j])
			for _, w := range m.pieces(rs) {
				add(j, w)
			}
			if docxIsShortToken(row[j]) {
				add(j, m.whole(rs))
			}
		}
	}
	for j := range steps {
		slices.Sort(steps[j])
		steps[j] = slices.Compact(steps[j])
	}

	// Antes de proteger nada, cada columna recibe un piso: los márgenes de
	// la celda y un carácter ancho, o su parte igual si no alcanza. Sin él,
	// en una tabla de muchas columnas las primeras se llevaban su escalón y
	// a las últimas no les quedaba nada.
	floor := min(docxFixedMinColumnTwips, available/numCols)
	mins := make([]int, numCols)
	for j := range mins {
		mins[j] = floor
	}
	total := floor * numCols
	for {
		best, bestCost, bestStep := -1, 0, 0
		for j, s := range steps {
			k, _ := slices.BinarySearch(s, mins[j]+1)
			if k == len(s) {
				continue
			}
			cost := s[k] - mins[j]
			if total+cost <= available && (best < 0 || cost < bestCost) {
				best, bestCost, bestStep = j, cost, s[k]
			}
		}
		if best < 0 {
			break
		}
		mins[best] = bestStep
		total += bestCost
	}
	return docxSpreadColumns(docxColumnWeights(elem, numCols), mins, available)
}
