// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

// Package doctext recorre los campos de texto de un documento. Lo comparten
// las notas al pie (footnotes) y la lectura del Markdown en línea (inline),
// para que las dos vean los mismos campos.
package doctext

import (
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/footnote"
)

// Kind is how a field splits its text before reading the inline Markdown,
// which decides where a code span or a link can start and end.
type Kind int

const (
	// Lines reads each line on its own: paragraphs, list items, table cells
	// and columns.
	Lines Kind = iota
	// Line reads the text as one line: headings and titles.
	Line
	// Prose is Lines, except that a list item goes on over its continuation
	// lines: quotes and `:::` blocks.
	Prose
)

// Role es el papel de un campo.
type Role int

const (
	// Body: un campo con Markdown en línea.
	Body Role = iota
	// Title: el título de una sección, también con Markdown.
	Title
	// Definition: un párrafo que define una nota.
	Definition
	// Plain: texto plano.
	Plain
	// Copy: otra vista de un campo ya visitado (Headers y Rows de una
	// tabla con Cells, el Content de un ::: con Elements).
	Copy
)

// Field es un campo de texto del documento.
type Field struct {
	Text *string
	Kind Kind
	Role Role
	Pos  diagnostics.Position
	// Heading es el encabezado legado dueño del campo: su HTML también se
	// arma desde el texto.
	Heading *ast.TextElement
	// Item: el texto de un elemento de lista.
	Item bool
}

// Set cambia el texto del campo y, con heading, el HTML de su encabezado.
func (f Field) Set(text string, heading func(level int, text, anchor string) string) {
	*f.Text = text
	if h := f.Heading; h != nil && heading != nil {
		h.Content = heading(h.Level, text, h.HeadingAnchor)
		h.HeadingContent = h.Content
	}
}

// Walk visita los campos de texto de doc en el orden en que se leen.
func Walk(doc *ast.AST, visit func(Field)) {
	if doc == nil {
		return
	}
	for i := range doc.ContentBlocks {
		block := &doc.ContentBlocks[i]
		title := &block.Title
		if *title == "" {
			title = &block.Heading
		}
		visit(Field{Text: title, Kind: Line, Role: Title, Pos: block.Position})
		for _, el := range block.Elements {
			if t, ok := el.(*ast.TextElement); ok && isNote(t) {
				visit(Field{Text: &t.Content, Kind: Lines, Role: Definition, Pos: t.Position})
				continue
			}
			walkElement(el, Lines, visit)
		}
	}
}

// isNote dice si un párrafo de una sección define una nota al pie.
func isNote(t *ast.TextElement) bool {
	if t.IsRawHTML || t.Level > 0 {
		return false
	}
	_, _, ok := footnote.Definition(t.Content)
	return ok
}

// LabelKey es la forma en que se comparan las etiquetas de notas y ligas: sin
// distinguir mayúsculas ni cómo está codificado un acento, y con cada tramo de
// espacios como uno solo.
func LabelKey(label string) string {
	key := norm.NFC.String(cases.Fold().String(norm.NFC.String(label)))
	return strings.Join(strings.Fields(key), " ")
}

// walkElement visita un elemento. text es cómo se lee un párrafo ahí.
func walkElement(el ast.Element, text Kind, visit func(Field)) {
	pos := el.GetPosition()
	plain := func(texts ...*string) {
		for _, t := range texts {
			visit(Field{Text: t, Kind: Line, Role: Plain, Pos: pos})
		}
	}
	switch e := el.(type) {
	case *ast.TextElement:
		switch {
		case !e.IsRawHTML:
			visit(Field{Text: &e.Content, Kind: text, Pos: pos})
		case e.Level > 0 && e.HeadingSource != "" && e.Content == e.HeadingContent:
			// Con otro Content (un --filter lo cambió) se dibuja ese HTML y
			// no la fuente.
			visit(Field{Text: &e.HeadingSource, Kind: Line, Pos: pos, Heading: e})
		}
	case *ast.HeadingElement:
		visit(Field{Text: &e.Text, Kind: Line, Pos: pos})
	case *ast.PointsElement:
		walkPoints(e.Items, visit)
	case *ast.ChecklistElement:
		walkChecks(e.Items, visit)
	case *ast.TableElement:
		walkTable(e, visit)
		plain(&e.Caption)
	case *ast.QuoteElement:
		visit(Field{Text: &e.Content, Kind: Prose, Pos: pos})
		plain(&e.Author, &e.Source)
	case *ast.SpecialBlockElement:
		visit(Field{Text: &e.Title, Kind: Line, Pos: pos})
		content := Field{Text: &e.Content, Kind: Prose, Pos: pos}
		if len(e.Elements) > 0 {
			content.Role = Copy
		}
		visit(content)
		for _, nested := range e.Elements {
			walkElement(nested, Prose, visit)
		}
	case *ast.GridElement:
		visit(Field{Text: &e.Content, Kind: Lines, Pos: pos})
		for i := range e.Columns {
			visit(Field{Text: &e.Columns[i].Content, Kind: Lines, Pos: e.Columns[i].Position})
			for _, nested := range e.Columns[i].Elements {
				walkElement(nested, Lines, visit)
			}
		}
	case *ast.ImageElement:
		plain(&e.Alt, &e.Caption)
	case *ast.MediaElement:
		plain(&e.Caption)
	case *ast.MathElement:
		plain(&e.Caption)
	case *ast.QuizElement:
		plain(&e.Question, &e.Explanation)
		for i := range e.Options {
			plain(&e.Options[i])
		}
	case *ast.PollElement:
		plain(&e.Question)
		for i := range e.Options {
			plain(&e.Options[i])
		}
	case *ast.MetricElement:
		plain(&e.Label, &e.Value, &e.Delta, &e.Caption)
	}
}

func walkPoints(items []ast.PointItem, visit func(Field)) {
	for i := range items {
		visit(Field{Text: &items[i].Content, Kind: Lines, Pos: items[i].Position, Item: true})
		walkPoints(items[i].SubPoints, visit)
	}
}

func walkChecks(items []ast.ChecklistItem, visit func(Field)) {
	for i := range items {
		visit(Field{Text: &items[i].Content, Kind: Lines, Pos: items[i].Position, Item: true})
		walkChecks(items[i].SubItems, visit)
	}
}

// walkTable visita las celdas una vez. Cells es la vista que manda si la hay:
// Headers y Rows repiten el contenido de una celda combinada.
func walkTable(t *ast.TableElement, visit func(Field)) {
	flat := Body
	for i := range t.Cells {
		for j := range t.Cells[i] {
			flat = Copy
			visit(Field{Text: &t.Cells[i][j].Content, Kind: Lines, Pos: rowPosition(t, i-len(t.Cells)+len(t.Rows))})
		}
	}
	for i := range t.TableRows {
		for j := range t.TableRows[i].Cells {
			visit(Field{Text: &t.TableRows[i].Cells[j].Content, Kind: Lines, Role: Copy, Pos: t.Position})
		}
	}
	for j := range t.Headers {
		visit(Field{Text: &t.Headers[j], Kind: Lines, Role: flat, Pos: t.Position})
	}
	for i := range t.Rows {
		for j := range t.Rows[i] {
			visit(Field{Text: &t.Rows[i][j], Kind: Lines, Role: flat, Pos: rowPosition(t, i)})
		}
	}
}

// rowPosition es dónde empieza la fila i del cuerpo, si el parser lo sabe.
func rowPosition(t *ast.TableElement, i int) diagnostics.Position {
	if i >= 0 && i < len(t.RowPositions) && t.RowPositions[i].IsValid() {
		return t.RowPositions[i]
	}
	return t.Position
}

// Clone copia un elemento hasta los campos que visita walkElement, para
// cambiarlos sin tocar el original. Lo que no lleva referencias se comparte.
func Clone(el ast.Element) ast.Element {
	switch e := el.(type) {
	case *ast.TextElement:
		c := *e
		return &c
	case *ast.HeadingElement:
		c := *e
		return &c
	case *ast.PointsElement:
		c := *e
		c.Items = clonePoints(e.Items)
		return &c
	case *ast.ChecklistElement:
		c := *e
		c.Items = cloneChecks(e.Items)
		return &c
	case *ast.TableElement:
		c := *e
		c.Headers = slices.Clone(e.Headers)
		c.Rows = slices.Clone(e.Rows)
		for i := range c.Rows {
			c.Rows[i] = slices.Clone(c.Rows[i])
		}
		c.TableRows = slices.Clone(e.TableRows)
		for i := range c.TableRows {
			c.TableRows[i].Cells = slices.Clone(c.TableRows[i].Cells)
		}
		c.Cells = slices.Clone(e.Cells)
		for i := range c.Cells {
			c.Cells[i] = slices.Clone(c.Cells[i])
		}
		return &c
	case *ast.QuoteElement:
		c := *e
		return &c
	case *ast.SpecialBlockElement:
		c := *e
		c.Elements = cloneAll(e.Elements)
		return &c
	case *ast.GridElement:
		c := *e
		c.Columns = slices.Clone(e.Columns)
		for i := range c.Columns {
			c.Columns[i].Elements = cloneAll(c.Columns[i].Elements)
		}
		return &c
	}
	return el
}

func cloneAll(elements []ast.Element) []ast.Element {
	out := slices.Clone(elements)
	for i := range out {
		out[i] = Clone(out[i])
	}
	return out
}

func clonePoints(items []ast.PointItem) []ast.PointItem {
	out := slices.Clone(items)
	for i := range out {
		out[i].SubPoints = clonePoints(out[i].SubPoints)
	}
	return out
}

func cloneChecks(items []ast.ChecklistItem) []ast.ChecklistItem {
	out := slices.Clone(items)
	for i := range out {
		out[i].SubItems = cloneChecks(out[i].SubItems)
	}
	return out
}
