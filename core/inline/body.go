// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package inline

import (
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/internal/doctext"
)

// Body returns a copy of doc whose fields with Markdown went through Source,
// without the link reference definitions that are not drawn (DefinitionText) and
// without what only held a comment: a paragraph, a heading, a quote or a list
// item. A table cell stays, empty. doc is not modified.
//
// The titles of the sections stay as they are: pass them to Source when drawing
// them. So do the fields without Markdown (an alt text, a caption, the author of
// a quote): Plain gives their text.
//
// Unless the document declares typed-headings-v1, a `###` heading is a
// TextElement whose Content is already HTML, made from HeadingSource. heading
// makes that HTML again: it is called once for each of those whose source
// changed, with its level, the new source and its id. Pass
// renderer.HeadingHTML. With nil, HeadingSource changes and Content does not,
// which is enough for a reader that only looks at sources, such as a linter.
func (d *Document) Body(doc *ast.AST, heading func(level int, text, anchor string) string) *ast.AST {
	if doc == nil {
		return nil
	}
	out := *doc
	out.ContentBlocks = make([]ast.ContentBlock, len(doc.ContentBlocks))
	for i, block := range doc.ContentBlocks {
		elements := make([]ast.Element, 0, len(block.Elements))
		for _, el := range block.Elements {
			text, definition := d.DefinitionText(el)
			if definition && text == "" {
				continue
			}
			el = doctext.Clone(el)
			if definition {
				el.(*ast.TextElement).Content = text
			}
			elements = append(elements, el)
		}
		block.Elements = elements
		out.ContentBlocks[i] = block
	}
	// emptied son los textos que quedaron vacíos al quitar un comentario.
	emptied := map[*string]bool{}
	doctext.Walk(&out, func(f doctext.Field) {
		if f.Role == doctext.Title || f.Role == doctext.Plain {
			return
		}
		if text := d.Source(*f.Text, Kind(f.Kind)); text != *f.Text {
			f.Set(text, heading)
			emptied[f.Text] = strings.TrimSpace(text) == ""
		}
	})
	if len(emptied) > 0 {
		for i := range out.ContentBlocks {
			out.ContentBlocks[i].Elements = drawn(out.ContentBlocks[i].Elements, emptied)
		}
	}
	return &out
}

// drawn quita de elements, que es de una copia, lo que quedó vacío.
func drawn(elements []ast.Element, emptied map[*string]bool) []ast.Element {
	kept := elements[:0]
	for _, el := range elements {
		empty := false
		switch e := el.(type) {
		case *ast.TextElement:
			empty = emptied[&e.Content] || emptied[&e.HeadingSource]
		case *ast.HeadingElement:
			empty = emptied[&e.Text]
		case *ast.QuoteElement:
			empty = emptied[&e.Content] && e.Author == "" && e.Source == ""
		case *ast.PointsElement:
			if len(e.Items) > 0 {
				e.Items = drawnPoints(e.Items, emptied)
				empty = len(e.Items) == 0
			}
		case *ast.ChecklistElement:
			if len(e.Items) > 0 {
				e.Items = drawnChecks(e.Items, emptied)
				empty = len(e.Items) == 0
			}
		case *ast.SpecialBlockElement:
			e.Elements = drawn(e.Elements, emptied)
		case *ast.GridElement:
			for i := range e.Columns {
				e.Columns[i].Elements = drawn(e.Columns[i].Elements, emptied)
			}
		}
		if !empty {
			kept = append(kept, el)
		}
	}
	return kept
}

func drawnPoints(items []ast.PointItem, emptied map[*string]bool) []ast.PointItem {
	var kept []ast.PointItem
	for i := range items {
		empty := emptied[&items[i].Content]
		items[i].SubPoints = drawnPoints(items[i].SubPoints, emptied)
		if !empty || len(items[i].SubPoints) > 0 {
			kept = append(kept, items[i])
		}
	}
	return kept
}

func drawnChecks(items []ast.ChecklistItem, emptied map[*string]bool) []ast.ChecklistItem {
	var kept []ast.ChecklistItem
	for i := range items {
		empty := emptied[&items[i].Content]
		items[i].SubItems = drawnChecks(items[i].SubItems, emptied)
		if !empty || len(items[i].SubItems) > 0 {
			kept = append(kept, items[i])
		}
	}
	return kept
}
