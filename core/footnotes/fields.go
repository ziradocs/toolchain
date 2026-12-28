// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package footnotes

import (
	"slices"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

type role int

const (
	// bodyField: un campo con referencias.
	bodyField role = iota
	// titleField: el título de una sección, también con referencias.
	titleField
	// definitionField: un párrafo que define una nota.
	definitionField
	// plainField: texto plano, donde una marca se queda literal.
	plainField
	// copyField: otra vista de un campo ya visitado (Headers y Rows de una
	// tabla con Cells, el Content de un ::: con Elements). No se cuenta.
	copyField
)

// field es un campo de texto del documento.
type field struct {
	text *string
	kind Kind
	role role
	pos  diagnostics.Position
	// heading es el encabezado legado dueño del campo: su HTML también se
	// arma desde el texto.
	heading *ast.TextElement
	// item: el texto de un elemento de lista.
	item bool
}

// set cambia el texto del campo y, con heading, el HTML de su encabezado.
func (f field) set(text string, heading func(level int, text, anchor string) string) {
	*f.text = text
	if h := f.heading; h != nil && heading != nil {
		h.Content = heading(h.Level, text, h.HeadingAnchor)
		h.HeadingContent = h.Content
	}
}

// walk visita los campos de texto de doc en el orden en que se leen. Es el
// único recorrido del paquete: contar, sustituir y renombrar ven lo mismo.
func walk(doc *ast.AST, visit func(field)) {
	if doc == nil {
		return
	}
	for i := range doc.ContentBlocks {
		block := &doc.ContentBlocks[i]
		title := &block.Title
		if *title == "" {
			title = &block.Heading
		}
		visit(field{text: title, kind: Line, role: titleField, pos: block.Position})
		for _, el := range block.Elements {
			if _, _, ok := definitionOf(el); ok {
				t := el.(*ast.TextElement)
				visit(field{text: &t.Content, kind: Lines, role: definitionField, pos: t.Position})
				continue
			}
			walkElement(el, Lines, visit)
		}
	}
}

// walkElement visita un elemento. text es cómo se lee un párrafo ahí.
func walkElement(el ast.Element, text Kind, visit func(field)) {
	pos := el.GetPosition()
	plain := func(texts ...*string) {
		for _, t := range texts {
			visit(field{text: t, kind: Line, role: plainField, pos: pos})
		}
	}
	switch e := el.(type) {
	case *ast.TextElement:
		switch {
		case !e.IsRawHTML:
			visit(field{text: &e.Content, kind: text, pos: pos})
		case e.Level > 0 && e.HeadingSource != "" && e.Content == e.HeadingContent:
			// Con otro Content (un --filter lo cambió) se dibuja ese HTML y
			// no la fuente.
			visit(field{text: &e.HeadingSource, kind: Line, pos: pos, heading: e})
		}
	case *ast.HeadingElement:
		visit(field{text: &e.Text, kind: Line, pos: pos})
	case *ast.PointsElement:
		walkPoints(e.Items, visit)
	case *ast.ChecklistElement:
		walkChecks(e.Items, visit)
	case *ast.TableElement:
		walkTable(e, visit)
		plain(&e.Caption)
	case *ast.QuoteElement:
		visit(field{text: &e.Content, kind: Prose, pos: pos})
		plain(&e.Author, &e.Source)
	case *ast.SpecialBlockElement:
		visit(field{text: &e.Title, kind: Line, pos: pos})
		content := field{text: &e.Content, kind: Prose, pos: pos}
		if len(e.Elements) > 0 {
			content.role = copyField
		}
		visit(content)
		for _, nested := range e.Elements {
			walkElement(nested, Prose, visit)
		}
	case *ast.GridElement:
		visit(field{text: &e.Content, kind: Lines, pos: pos})
		for i := range e.Columns {
			visit(field{text: &e.Columns[i].Content, kind: Lines, pos: e.Columns[i].Position})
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

func walkPoints(items []ast.PointItem, visit func(field)) {
	for i := range items {
		visit(field{text: &items[i].Content, kind: Lines, pos: items[i].Position, item: true})
		walkPoints(items[i].SubPoints, visit)
	}
}

func walkChecks(items []ast.ChecklistItem, visit func(field)) {
	for i := range items {
		visit(field{text: &items[i].Content, kind: Lines, pos: items[i].Position, item: true})
		walkChecks(items[i].SubItems, visit)
	}
}

// walkTable visita las celdas una vez. Cells es la vista que manda si la hay:
// Headers y Rows repiten el contenido de una celda combinada.
func walkTable(t *ast.TableElement, visit func(field)) {
	flat := bodyField
	for i := range t.Cells {
		for j := range t.Cells[i] {
			flat = copyField
			visit(field{text: &t.Cells[i][j].Content, kind: Lines, pos: rowPosition(t, i-len(t.Cells)+len(t.Rows))})
		}
	}
	for i := range t.TableRows {
		for j := range t.TableRows[i].Cells {
			visit(field{text: &t.TableRows[i].Cells[j].Content, kind: Lines, role: copyField, pos: t.Position})
		}
	}
	for j := range t.Headers {
		visit(field{text: &t.Headers[j], kind: Lines, role: flat, pos: t.Position})
	}
	for i := range t.Rows {
		for j := range t.Rows[i] {
			visit(field{text: &t.Rows[i][j], kind: Lines, role: flat, pos: rowPosition(t, i)})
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

// clone copia un elemento hasta los campos que visita walkElement, para
// cambiarlos sin tocar el original. Lo que no lleva referencias se comparte.
func clone(el ast.Element) ast.Element {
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
		out[i] = clone(out[i])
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
