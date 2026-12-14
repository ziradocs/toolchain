// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"

	"github.com/mmonterroca/docxgo/v2/domain"
)

// Avisos y citas: un bloque con barra a la izquierda, fondo opcional y
// relleno, como en el HTML y el PDF.
//
// Se dibujan como una tabla de una columna y no como párrafos con borde,
// porque docxgo no deja escribir lo que el bloque necesita con bordes de
// párrafo: su w:pBdr sale sin w:space (el texto queda pegado a la barra y
// no hay forma de darle aire), en el orden top, bottom, left, right (el
// esquema pide top, left, bottom, right, así que una caja completa queda
// fuera de orden) y Word solo junta los bordes de párrafos con la misma
// sangría (una lista dentro del aviso correría la barra). La celda da el
// relleno (sus márgenes), una barra y un fondo continuos aunque adentro haya
// varios párrafos, listas o código, y las listas conservan su sangría.
//
// El costo: Word y un lector de pantalla ven una tabla de una celda.
//
// La tabla de un bloque va con ancho fijo (w:tblLayout fixed): el texto que
// no se puede partir (una URL, un identificador) se parte en la celda en vez
// de ensanchar la caja más allá de la hoja.
//
// El contenido se escribe con los mismos renderers que una sección, sobre
// docxBoxDoc, un domain.Document que manda los párrafos a la celda. Una
// celda de docxgo escribe primero todos sus párrafos y después sus tablas,
// así que una tabla anidada (una tabla dentro del aviso) va en una fila
// propia y lo que sigue abre otra: las filas comparten la barra y el fondo,
// y el orden se conserva.
//
// Un bloque dentro de otro es una tabla anidada, y cada nivel le quita a lo
// de adentro los márgenes y el relleno de la celda. Cuando al siguiente nivel
// ya no le queda docxBoxMinWidth de ancho útil, su contenido se escribe en la
// celda del bloque que lo contiene, con su etiqueta o su título (ver
// renderBox).

const (
	// docxBoxBarSz es el grosor de la barra en octavos de punto (2.25 pt,
	// los 3px del CSS).
	docxBoxBarSz = 18
	// docxBoxPadV es el aire arriba y abajo del contenido, dentro del fondo.
	docxBoxPadV = 100
	// docxBoxPadH se suma a la sangría de cada párrafo que no es de lista,
	// a los dos lados, sobre el margen de la celda (108 twips por omisión).
	docxBoxPadH = 100
	// docxBoxCellMargin es el margen izquierdo y derecho por omisión de una
	// celda de Word.
	docxBoxCellMargin = 108
	// docxBoxMinWidth es el ancho útil mínimo de un bloque, en twips (media
	// pulgada): lo que queda para su contenido entre los márgenes y el
	// relleno de la celda. Cada nivel de anidado le quita a lo de adentro
	// esos márgenes y ese relleno; sin este piso, a los veintitantos niveles
	// el ancho llega a cero y docxgo rechaza la celda. Antes el piso era el
	// ancho de cada bloque: llegado ahí, cada nivel medía 720 aunque su celda
	// dejara menos, se salía un poco a la derecha y, unos niveles más
	// adentro (del 20 en una hoja A4), LibreOffice dejaba de
	// mostrar el contenido. Ahora un bloque que ya no cabe va dentro del que
	// lo contiene (ver renderBox).
	docxBoxMinWidth = 720
	// Un bloque corto no se parte entre hojas (cantSplit en su fila): hasta
	// docxBoxKeepParagraphs párrafos y docxBoxKeepRunes caracteres en
	// total, sin tablas, código ni imágenes adentro. Con 500 caracteres a
	// unos 90 por renglón son 6 o 7 renglones más el aire de 6 párrafos,
	// menos de un cuarto de hoja, así que cabe holgado en media. Cualquier
	// otro bloque sí se parte: una fila que no se parte y es más alta que la
	// hoja se recorta en Word.
	docxBoxKeepParagraphs = 6
	docxBoxKeepRunes      = 500
)

// docxBoxStyle son la barra y el fondo de un bloque ("" es sin fondo).
type docxBoxStyle struct {
	bar string
	bg  string
}

// docxBoxDoc es el domain.Document de un bloque: AddParagraph escribe en la
// celda de la fila abierta, AddTable pone la tabla en una fila propia, y
// Paragraphs y Tables son los del bloque (withLabelAnchor los cuenta). Lo
// demás (secciones, estilos) es del documento de afuera.
type docxBoxDoc struct {
	domain.Document
	g          *DOCXGenerator
	table      domain.Table
	style      docxBoxStyle
	ink        string // el texto del bloque, para uno de adentro que no se lee sobre su fondo
	width      int
	rows       int
	cell       domain.TableCell
	rowParas   map[int][]domain.Paragraph
	paragraphs []domain.Paragraph
	tables     []domain.Table
}

func (b *docxBoxDoc) openRow() (domain.TableCell, error) {
	var row domain.TableRow
	var err error
	if b.rows == 0 {
		row, err = b.table.Row(0)
	} else {
		row, err = b.table.AddRow()
	}
	if err != nil {
		return nil, err
	}
	b.rows++
	cell, err := row.Cell(0)
	if err != nil {
		return nil, err
	}
	if err := cell.SetWidth(b.width); err != nil {
		return nil, fmt.Errorf("invalid box width: %w", err)
	}
	if b.style.bg != "" {
		if err := cell.SetShading(b.g.parseColor(b.style.bg)); err != nil {
			return nil, fmt.Errorf("invalid box shading: %w", err)
		}
	}
	return cell, nil
}

func (b *docxBoxDoc) AddParagraph() (domain.Paragraph, error) {
	if b.cell == nil {
		cell, err := b.openRow()
		if err != nil {
			return nil, err
		}
		b.cell = cell
	}
	p, err := b.cell.AddParagraph()
	if err != nil {
		return nil, err
	}
	b.paragraphs = append(b.paragraphs, p)
	b.rowParas[b.rows-1] = append(b.rowParas[b.rows-1], p)
	return p, nil
}

func (b *docxBoxDoc) AddTable(rows, cols int) (domain.Table, error) {
	cell, err := b.openRow()
	if err != nil {
		return nil, err
	}
	// Sin un párrafo propio, docxgo pone uno vacío de altura normal antes
	// de la tabla (una celda tiene que abrir con un párrafo). Este mide un
	// punto.
	anchor, err := cell.AddParagraph()
	if err != nil {
		return nil, err
	}
	if err := anchor.SetLineSpacing(domain.LineSpacing{Rule: domain.LineSpacingExact, Value: 20}); err != nil {
		return nil, fmt.Errorf("invalid line spacing: %w", err)
	}
	t, err := cell.AddTable(rows, cols)
	if err != nil {
		return nil, err
	}
	b.tables = append(b.tables, t)
	b.cell = nil // lo que sigue abre otra fila
	return t, nil
}

func (b *docxBoxDoc) Paragraphs() []domain.Paragraph {
	return append([]domain.Paragraph(nil), b.paragraphs...)
}

func (b *docxBoxDoc) Tables() []domain.Table {
	return append([]domain.Table(nil), b.tables...)
}

// paper es el fondo del bloque, o el papel si no tiene.
func (b *docxBoxDoc) paper() string {
	if b.style.bg == "" {
		return docxPaperColor
	}
	return "#" + b.style.bg
}

// docxBoxInline es el documento de un bloque que ya no cabe como tabla dentro
// de otro (ver renderBox): su contenido va en la celda de host, el bloque de
// tabla que lo contiene, y finish de host le da el relleno y le quita el aire
// sobrante como a lo demás de su celda. Paragraphs y Tables son solo los
// suyos, como los de un bloque propio: la cursiva de una cita así no alcanza
// al texto del bloque de afuera, y withLabelAnchor cuenta bien.
type docxBoxInline struct {
	domain.Document
	host       *docxBoxDoc
	ink        string // el texto con que se escribe, legible sobre el fondo de host
	paragraphs []domain.Paragraph
	tables     []domain.Table
}

func (b *docxBoxInline) AddParagraph() (domain.Paragraph, error) {
	p, err := b.host.AddParagraph()
	if err != nil {
		return nil, err
	}
	b.paragraphs = append(b.paragraphs, p)
	return p, nil
}

func (b *docxBoxInline) AddTable(rows, cols int) (domain.Table, error) {
	t, err := b.host.AddTable(rows, cols)
	if err != nil {
		return nil, err
	}
	b.tables = append(b.tables, t)
	return t, nil
}

func (b *docxBoxInline) Paragraphs() []domain.Paragraph {
	return append([]domain.Paragraph(nil), b.paragraphs...)
}

func (b *docxBoxInline) Tables() []domain.Table {
	return append([]domain.Table(nil), b.tables...)
}

// readable es color si se lee sobre el fondo de host y, si no, el texto del
// bloque: la etiqueta de un aviso se eligió para su propio fondo, y aquí va
// sobre el de afuera.
func (b *docxBoxInline) readable(color string) string {
	if contrastAtLeast(color, b.host.paper(), docxMinBodyRatio) {
		return color
	}
	return b.ink
}

// docxBoxHost es el bloque de tabla donde escribe doc, si doc es el cuerpo de
// un bloque (propio o metido en otro), o nil.
func docxBoxHost(doc domain.Document) *docxBoxDoc {
	switch b := doc.(type) {
	case *docxBoxDoc:
		return b
	case *docxBoxInline:
		return b.host
	}
	return nil
}

// renderBox escribe un bloque con barra en doc: body recibe el documento del
// bloque y escribe ahí su contenido con los renderers de siempre. Las
// figuras y las tablas de adentro se ajustan al ancho de la celda. body puede
// retocar los párrafos que escribió (la cursiva de la cita) con
// box.Paragraphs().
//
// Dentro de otro bloque, si a este ya no le quedaría docxBoxMinWidth de ancho
// útil, no abre otra tabla: body escribe en la celda del bloque de afuera
// (docxBoxInline), al mismo ancho y con su texto, y el bloque conserva su
// etiqueta o su título, que body escribe como siempre. Antes se abría con el
// ancho del piso aunque la celda dejara menos, y unos niveles más adentro
// LibreOffice ya no mostraba el contenido. Afuera de un bloque (la página) no
// hay dónde meterlo y queda el piso.
func (g *DOCXGenerator) renderBox(doc domain.Document, style docxBoxStyle, body func(box domain.Document) error) error {
	inner := g.contentWidthIn - float64(2*(docxBoxCellMargin+docxBoxPadH))/1440
	if host := docxBoxHost(doc); host != nil && inner < float64(docxBoxMinWidth)/1440 {
		return g.renderBoxInline(host, body)
	}
	width := max(int(g.contentWidthIn*1440), docxBoxMinWidth)
	table, err := doc.AddTable(1, 1)
	if err != nil {
		return err
	}
	if err := table.SetWidth(domain.TableWidth{Type: domain.WidthDXA, Value: width}); err != nil {
		return fmt.Errorf("invalid box width: %w", err)
	}
	if err := table.SetBorders(domain.TableLevelBorders{
		Left: domain.BorderStyle{Style: domain.BorderSingle, Width: docxBoxBarSz, Color: g.parseColor(style.bar)},
	}); err != nil {
		return fmt.Errorf("invalid box border: %w", err)
	}
	// Ancho fijo siempre: con autoajuste, una URL o un identificador largo
	// adentro ensanchaba la caja y Word la recortaba en el borde de la
	// hoja, y una tabla de ancho fijo dentro de la caja tampoco se contenía
	// si la caja de afuera no lo era. Donde el contenido ya cabía, la caja
	// sale igual.
	if err := table.SetLayout(domain.TableLayoutFixed); err != nil {
		return fmt.Errorf("invalid box layout: %w", err)
	}
	box := &docxBoxDoc{Document: doc, g: g, table: table, style: style, ink: g.style.TextColor, width: width, rowParas: map[int][]domain.Paragraph{}}

	// Lo de adentro (una tabla, una imagen) mide lo que queda entre los
	// márgenes de la celda y el relleno.
	prevWidth := g.contentWidthIn
	g.contentWidthIn = max(inner, float64(docxBoxMinWidth)/1440)
	targets := len(g.anchorTargets)
	err = body(box)
	g.contentWidthIn = prevWidth
	if err != nil {
		return err
	}
	// Un encabezado dentro del bloque no es un párrafo del cuerpo: docxgo no
	// le da marcador, así que el vínculo a él lo recibe como un objeto
	// etiquetado (ver resolveAnchorLinks).
	for i := targets; i < len(g.anchorTargets); i++ {
		g.anchorTargets[i].nested = true
	}
	return box.finish()
}

// renderBoxInline escribe el cuerpo de un bloque que no cabe como tabla en la
// celda de host (ver renderBox). El texto va sobre el fondo de host, no sobre
// el suyo: conserva su tinta si ahí se lee y, si no, toma la de host; los
// encabezados, los vínculos y el código en línea se vuelven a medir contra
// ese fondo (boxInks).
func (g *DOCXGenerator) renderBoxInline(host *docxBoxDoc, body func(box domain.Document) error) error {
	ink := g.style.TextColor
	if !contrastAtLeast(ink, host.paper(), docxMinBodyRatio) {
		ink = host.ink
	}
	restore := g.boxInks(host.style.bg, ink)
	defer restore()
	return body(&docxBoxInline{Document: host, host: host, ink: ink})
}

// finish quita los párrafos vacíos del final de cada fila de párrafos (el
// aire que dejan los renderers después de un bloque de código o una lista),
// da el relleno y deja sin partir las filas cortas.
func (b *docxBoxDoc) finish() error {
	if b.rows == 0 {
		// Un bloque vacío: la celda lleva su párrafo (Word lo exige).
		if _, err := b.AddParagraph(); err != nil {
			return err
		}
	}
	// Una fila de párrafos que quedó solo con aire (el que deja una tabla
	// anidada antes de lo que sigue) se quita entera, si no es la única.
	for r := b.rows - 1; r >= 0 && b.rows > 1; r-- {
		paras, ok := b.rowParas[r]
		if !ok || !docxAllEmpty(paras) {
			continue
		}
		if err := b.table.DeleteRow(r); err != nil {
			return err
		}
		for _, p := range paras {
			b.dropParagraph(p)
		}
		for k := r; k < b.rows-1; k++ {
			if next, ok := b.rowParas[k+1]; ok {
				b.rowParas[k] = next
			} else {
				delete(b.rowParas, k)
			}
		}
		delete(b.rowParas, b.rows-1)
		b.rows--
	}
	for r := 0; r < b.rows; r++ {
		paras := b.rowParas[r]
		row, err := b.table.Row(r)
		if err != nil {
			return err
		}
		cell, err := row.Cell(0)
		if err != nil {
			return err
		}
		for len(paras) > 1 && docxParagraphEmpty(paras[len(paras)-1]) {
			if err := cell.RemoveParagraph(len(cell.Paragraphs()) - 1); err != nil {
				return err
			}
			b.dropParagraph(paras[len(paras)-1])
			paras = paras[:len(paras)-1]
		}
		if len(paras) > 0 {
			b.rowParas[r] = paras
		}
	}
	if b.short() {
		row, err := b.table.Row(0)
		if err != nil {
			return err
		}
		if err := row.SetCantSplit(true); err != nil {
			return err
		}
	}
	for _, p := range b.paragraphs {
		if _, numbered := p.Numbering(); numbered {
			continue
		}
		ind := p.Indent()
		ind.Left += docxBoxPadH
		ind.Right += docxBoxPadH
		if err := p.SetIndent(ind); err != nil {
			return fmt.Errorf("invalid indent: %w", err)
		}
	}
	if first := b.rowParas[0]; len(first) > 0 && first[0].SpacingBefore() < docxBoxPadV {
		if err := first[0].SetSpacingBefore(docxBoxPadV); err != nil {
			return fmt.Errorf("invalid spacing before: %w", err)
		}
	}
	if last := b.rowParas[b.rows-1]; len(last) > 0 && last[len(last)-1].SpacingAfter() < docxBoxPadV {
		if err := last[len(last)-1].SetSpacingAfter(docxBoxPadV); err != nil {
			return fmt.Errorf("invalid spacing after: %w", err)
		}
	}
	return nil
}

// boxInks pone la tinta de un bloque mientras se dibuja su cuerpo: ink (si
// no es "") en el texto, y en los encabezados, los vínculos y el código en
// línea que no lleguen a 4.5:1 sobre el fondo bg ("" es el papel). Así todo
// lo que el bloque lleva adentro se lee sobre su fondo, también el H3 azul
// de page-view sobre el verde de un aviso de éxito. Devuelve la función que
// deja los colores como estaban.
func (g *DOCXGenerator) boxInks(bg, ink string) (restore func()) {
	prev := g.style
	if ink != "" {
		g.style.TextColor = ink
	}
	paper := docxPaperColor
	if bg != "" {
		paper = "#" + bg
	}
	for _, c := range []*string{&g.style.H1Color, &g.style.H2Color, &g.style.H3Color, &g.style.H4Color, &g.style.LinkColor, &g.style.CodeInlineColor} {
		if *c != "" && !contrastAtLeast(*c, paper, docxMinBodyRatio) {
			*c = g.style.TextColor
		}
	}
	return func() { g.style = prev }
}

// short dice si el bloque es corto (ver docxBoxKeepParagraphs): una sola
// fila, sin tablas, sin código (párrafos con fondo) ni imágenes, con pocos
// párrafos y poco texto.
func (b *docxBoxDoc) short() bool {
	if b.rows != 1 || len(b.tables) > 0 || len(b.paragraphs) > docxBoxKeepParagraphs {
		return false
	}
	runes := 0
	for _, p := range b.paragraphs {
		if _, shaded := p.Shading(); shaded || len(p.Images()) > 0 {
			return false
		}
		runes += len([]rune(p.Text()))
	}
	return runes <= docxBoxKeepRunes
}

func (b *docxBoxDoc) dropParagraph(p domain.Paragraph) {
	for i, q := range b.paragraphs {
		if q == p {
			b.paragraphs = append(b.paragraphs[:i], b.paragraphs[i+1:]...)
			return
		}
	}
}

// docxAllEmpty dice si todos los párrafos de ps están vacíos.
func docxAllEmpty(ps []domain.Paragraph) bool {
	for _, p := range ps {
		if !docxParagraphEmpty(p) {
			return false
		}
	}
	return true
}

// docxParagraphEmpty dice si p no tiene texto, imágenes ni campos.
func docxParagraphEmpty(p domain.Paragraph) bool {
	if len(p.Images()) > 0 || len(p.Fields()) > 0 {
		return false
	}
	for _, r := range p.Runs() {
		if r.Text() != "" {
			return false
		}
	}
	return true
}
