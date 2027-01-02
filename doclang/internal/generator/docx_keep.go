// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
)

// Cortes de hoja: qué va junto.
//
// Word parte una tabla o una lista donde se acaba la hoja, y una figura que
// no cabe se va sola a la siguiente. Así quedaban el encabezado de una tabla
// chica con una sola fila al pie, tres pasos repartidos en dos hojas o una
// gráfica lejos del párrafo que la presenta. La regla es la de los bloques de
// código (codeBlockKeepTogetherMaxLines): lo corto va en una sola hoja y lo
// largo se parte.
//
// Se escribe con keepNext. Cada cadena lleva un tope, porque lo que se pasa
// entero a la hoja siguiente deja ese hueco al pie, y porque una cadena que no
// cabe en una hoja no se puede respetar. Los topes son sobre un alto estimado
// (docxParagraphTwips): no se sabe dónde va a caer cada cosa ni con qué fuente.
//
// Solo cuenta lo que va suelto en la hoja. Dentro de un aviso o una cita, un
// keepNext lo leen Word y LibreOffice como de la fila entera de la caja (ver
// renderCalloutTitle).
const (
	// docxKeepMaxItems: una tabla de hasta este número de filas de datos, o
	// una lista de hasta este número de elementos con los anidados, es corta
	// si además no pasa de docxKeepMaxPage. Son tres pasos con dos
	// subelementos cada uno, y uno más. En una tabla suele mandar el alto: con
	// el tema professional en A4, ocho filas de un renglón.
	docxKeepMaxItems = 10
	// docxKeepMaxPage es lo más que mide una tabla o una lista que se mantiene
	// junta, en partes del alto de texto de la hoja. Es también, con sus
	// encabezados, el hueco más grande que deja si no presenta nada.
	docxKeepMaxPage = 1.0 / 3
	// docxKeepMaxPair: en lo que sí se parte, las dos primeras filas (con el
	// encabezado) o los dos primeros elementos van juntos, y los dos últimos
	// también, si no pasan de esto. Un elemento de varios renglones no se ve
	// perdido aunque quede solo.
	docxKeepMaxPair = 1.0 / 6
	// docxKeepMinSplit: con menos filas o elementos, los dos pares de arriba
	// serían la tabla o la lista completa. Es el mismo número que usa el PDF.
	docxKeepMinSplit = 4
	// docxKeepMaxChain es lo más que mide lo que va amarrado a una figura o a
	// un bloque de código, con ellos, la leyenda y los encabezados de antes.
	// Lo que falta de la hoja es para el error del alto estimado.
	docxKeepMaxChain = 0.9
)

// docxKeep es lo que se anota al escribir el cuerpo para keepBlocksTogether.
type docxKeep struct {
	// prose son los párrafos de texto del autor.
	prose map[domain.Paragraph]bool
	// code es el primer párrafo de cada bloque de código, el del nombre de
	// archivo o la etiqueta si los lleva.
	code map[domain.Paragraph]bool
	// lists es cuántos elementos tiene la lista que empieza en cada párrafo,
	// con los anidados.
	lists map[domain.Paragraph]int
	// items son los de la lista que se está escribiendo.
	items []domain.Paragraph
}

func newDocxKeep() docxKeep {
	return docxKeep{
		prose: map[domain.Paragraph]bool{},
		code:  map[domain.Paragraph]bool{},
		lists: map[domain.Paragraph]int{},
	}
}

// keepList anota como una sola lista lo que escribe render.
func (g *DOCXGenerator) keepList(render func() error) error {
	g.keep.items = nil
	err := render()
	if items := g.keep.items; len(items) > 0 {
		g.keep.lists[items[0]] = len(items)
	}
	return err
}

// pageTwips es una parte del alto de texto de la hoja.
func (g *DOCXGenerator) pageTwips(part float64) int {
	return int(part * g.contentHeightIn * 1440)
}

// keepBlocksTogether amarra las listas cortas y el párrafo que presenta una
// figura. Va de atrás hacia adelante: así, al llegar a una lista ya se sabe si
// su último elemento va con lo que sigue.
func (g *DOCXGenerator) keepBlocksTogether(doc domain.Document) error {
	blocks := doc.Blocks()
	for i := len(blocks) - 1; i >= 0; i-- {
		p := blocks[i].Paragraph
		if p == nil {
			continue
		}
		var err error
		if n := g.keep.lists[p]; n > 0 && i+n <= len(blocks) {
			err = g.keepListItems(blocks, i, n)
		}
		if err == nil && i > 0 && blocks[i-1].Paragraph != nil {
			err = g.keepLead(blocks, i)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// keepLead deja el párrafo blocks[i-1] con blocks[i], si es el que lo
// presenta: un párrafo de texto o un elemento de lista antes de una figura, o
// un elemento que termina en dos puntos antes de un bloque de código. Una
// leyenda no presenta la figura que sigue.
func (g *DOCXGenerator) keepLead(blocks []domain.Block, i int) error {
	p, lead := blocks[i].Paragraph, blocks[i-1].Paragraph
	_, item := lead.Numbering()
	switch {
	case docxFigure(p):
		if (!item && !g.keep.prose[lead]) || docxFigure(lead) {
			return nil
		}
	case g.keep.code[p]:
		if !item || !strings.HasSuffix(strings.TrimSpace(lead.Text()), ":") {
			return nil
		}
	default:
		return nil
	}
	moved := g.headingsTwips(blocks, i-1) + g.docxParagraphTwips(lead, g.textTwips())
	if moved > g.pageTwips(docxKeepMaxPage) || !g.chainFits(blocks, i-1) {
		return nil
	}
	return docxKeepWithNext(lead)
}

// keepListItems mantiene en una hoja una lista corta, la de los n párrafos
// desde blocks[i], y en una que se parte no deja solo al primero ni al último.
//
// La lista corta va además con la figura o el código que presenta su último
// elemento. Si no caben juntos, ese elemento se queda con su lista: amarrado a
// lo que sigue, la lista se partía casi en cualquier lugar de la hoja.
func (g *DOCXGenerator) keepListItems(blocks []domain.Block, i, n int) error {
	heights := make([]int, n)
	for k := range heights {
		heights[k] = g.docxParagraphTwips(blocks[i+k].Paragraph, g.textTwips())
	}
	kept := g.keepTogether(heights, 0)
	whole := len(kept) == n-1
	for _, k := range slices.Backward(kept) {
		if !whole && !g.chainFits(blocks, i+k) {
			continue
		}
		if err := docxKeepWithNext(blocks[i+k].Paragraph); err != nil {
			return err
		}
	}
	if last := blocks[i+n-1].Paragraph; whole && last.KeepNext() && !g.chainFits(blocks, i+n-1) {
		if err := last.SetKeepNext(false); err != nil {
			return fmt.Errorf("invalid keepNext: %w", err)
		}
	}
	return nil
}

// keepTableRows es keepListItems para las filas de datos de una tabla. El
// encabezado ya va con la primera (ver renderTable).
//
// LibreOffice no dibuja las filas que siguen de un encabezado que queda al pie
// de la hoja amarrado a una fila con cantSplit. Por eso la primera fila no lo
// lleva y, en una tabla que se parte, tampoco la segunda si va con la primera.
// No se nota: por docxKeepMaxPair esa fila es de unos tres renglones, y Word y
// LibreOffice no dejan un renglón solo.
func (g *DOCXGenerator) keepTableRows(table domain.Table, headerRows int, widths []int) error {
	rows, head := table.Rows(), 0
	heights := make([]int, 0, len(rows))
	for i, row := range rows {
		height := 0
		for j, cell := range row.Cells() {
			h := 0
			for _, p := range cell.Paragraphs() {
				h += g.docxParagraphTwips(p, widths[j]-2*docxBoxCellMargin)
			}
			height = max(height, h)
		}
		if i < headerRows {
			head += height
			continue
		}
		heights = append(heights, height)
	}
	kept := g.keepTogether(heights, head)
	if len(kept) > 0 && kept[0] == 0 && len(kept) < len(heights)-1 {
		if err := rows[headerRows+1].SetCantSplit(false); err != nil {
			return fmt.Errorf("invalid cantSplit: %w", err)
		}
	}
	for _, k := range kept {
		for _, cell := range rows[headerRows+k].Cells() {
			for _, p := range cell.Paragraphs() {
				if err := docxKeepWithNext(p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// keepTogether dice cuáles de las filas o elementos de alto heights van con el
// que sigue: todos menos el último si es corta. head es el alto del encabezado,
// que va con el primero.
func (g *DOCXGenerator) keepTogether(heights []int, head int) []int {
	n, total := len(heights), head
	for _, h := range heights {
		total += h
	}
	if n <= docxKeepMaxItems && total <= g.pageTwips(docxKeepMaxPage) {
		all := make([]int, max(n-1, 0))
		for k := range all {
			all[k] = k
		}
		return all
	}
	if n < docxKeepMinSplit {
		return nil
	}
	var pairs []int
	if head+heights[0]+heights[1] <= g.pageTwips(docxKeepMaxPair) {
		pairs = append(pairs, 0)
	}
	if heights[n-2]+heights[n-1] <= g.pageTwips(docxKeepMaxPair) {
		pairs = append(pairs, n-2)
	}
	return pairs
}

func docxKeepWithNext(p domain.Paragraph) error {
	if err := p.SetKeepNext(true); err != nil {
		return fmt.Errorf("invalid keepNext: %w", err)
	}
	return nil
}

// docxFigure dice si p es una figura: una imagen sin texto, que no es un
// encabezado.
func docxFigure(p domain.Paragraph) bool {
	return len(p.Images()) > 0 && !docxHeading(p) && strings.TrimSpace(p.Text()) == ""
}

// docxHeading dice si p es un encabezado, que por su estilo va con lo que
// sigue.
func docxHeading(p domain.Paragraph) bool {
	s, ok := p.(interface{ StyleName() string })
	return ok && strings.HasPrefix(s.StyleName(), "Heading")
}

// headingsTwips es el alto de los encabezados que van justo antes de
// blocks[i].
func (g *DOCXGenerator) headingsTwips(blocks []domain.Block, i int) int {
	total := 0
	for i--; i >= 0 && blocks[i].Paragraph != nil && docxHeading(blocks[i].Paragraph); i-- {
		total += g.docxParagraphTwips(blocks[i].Paragraph, g.textTwips())
	}
	return total
}

// chainTwips es el alto de blocks[i] con lo que va amarrado después.
func (g *DOCXGenerator) chainTwips(blocks []domain.Block, i int) int {
	total := 0
	for ; i < len(blocks) && blocks[i].Paragraph != nil; i++ {
		total += g.docxParagraphTwips(blocks[i].Paragraph, g.textTwips())
		if !blocks[i].Paragraph.KeepNext() {
			break
		}
	}
	return total
}

// chainFits dice si cabe en una hoja lo que queda junto al amarrar blocks[i] con
// el que sigue, contando lo que ya va amarrado antes y después.
func (g *DOCXGenerator) chainFits(blocks []domain.Block, i int) bool {
	total := g.docxParagraphTwips(blocks[i].Paragraph, g.textTwips()) + g.chainTwips(blocks, i+1)
	for i--; i >= 0 && blocks[i].Paragraph != nil && (blocks[i].Paragraph.KeepNext() || docxHeading(blocks[i].Paragraph)); i-- {
		total += g.docxParagraphTwips(blocks[i].Paragraph, g.textTwips())
	}
	return total <= g.pageTwips(docxKeepMaxChain)
}

func (g *DOCXGenerator) textTwips() int { return int(g.contentWidthIn * 1440) }

// docxParagraphTwips estima el alto de p en un ancho de width twips: sus
// renglones, sus imágenes y su espacio antes y después. El texto se mide con
// los avances de docxGlyphAdvance.
func (g *DOCXGenerator) docxParagraphTwips(p domain.Paragraph, width int) int {
	ind := p.Indent()
	width -= ind.Left + ind.Right
	if num, ok := p.Numbering(); ok {
		width -= docxListIndent(g.listStep(), num.Level)
	}

	line, exact := g.style.BodyLineTwips, false
	if s, ok := p.(interface{ LineSpacingSet() bool }); ok && s.LineSpacingSet() {
		if ls := p.LineSpacing(); ls.Rule != domain.LineSpacingAuto {
			line, exact = ls.Value, ls.Rule == domain.LineSpacingExact
		}
	}
	lines, x, word := 1, 0.0, 0.0
	flush := func() {
		if x > 0 && x+word > float64(width) {
			lines, x = lines+1, 0
		}
		x, word = x+word, 0
		for width > 0 && x > float64(width) { // una palabra más ancha que el renglón
			lines, x = lines+1, x-float64(width)
		}
	}
	for _, r := range p.Runs() {
		half := docxRenderedHalfPoints(r.Size())
		if !exact {
			line = max(line, half*12) // 1.2 veces la letra
		}
		mono := docxMonoAdvance(r.Font().Name)
		for _, c := range r.Text() {
			if c == '\n' {
				flush()
				lines, x = lines+1, 0
				continue
			}
			em := mono
			if em == 0 {
				em = docxGlyphEm(c, r.Bold())
			}
			if docxBreakSpace(c) {
				flush()
				x += em * float64(half) * 10
				continue
			}
			if docxWideRune(c) {
				flush()
			}
			word += em * float64(half) * 10
			if docxBreakAfter(c) {
				flush()
			}
		}
		for _, b := range r.Breaks() {
			if b == domain.BreakTypeLine {
				flush()
				lines, x = lines+1, 0
			}
		}
	}
	flush()

	const emuPerTwip = 635
	images, rowWidth, rowHeight := 0, 0, 0
	for _, img := range p.Images() {
		w, h := img.Size().WidthEMU/emuPerTwip, max(img.Size().HeightEMU/emuPerTwip, line)
		if rowWidth > 0 && rowWidth+w > width { // no cabe junto a la anterior
			images, rowWidth, rowHeight = images+rowHeight, 0, 0
		}
		rowWidth, rowHeight = rowWidth+w, max(rowHeight, h)
	}
	images += rowHeight
	if images > 0 {
		lines-- // la imagen hace el alto de su renglón
	}
	return p.SpacingBefore() + p.SpacingAfter() + lines*line + images
}
