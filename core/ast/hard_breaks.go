// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import "go.ziradocs.com/core/v2/internal/hardbreak"

// UsesHardBreaks reporta si doc declara hard-breaks-v1 (en la fuente o en el
// JSON de entrada) y tiene al menos un párrafo o un punto con un `<br>` que la
// extensión lee: un salto, o un `<br>` escapado con barra. Nunca se infiere del
// contenido: sin la declaración un `<br>` es texto, como siempre.
func UsesHardBreaks(doc *AST) bool {
	return declaresHardBreaks(doc) && HasHardBreakSyntax(doc)
}

func declaresHardBreaks(doc *AST) bool {
	if doc == nil {
		return false
	}
	if SourceDeclaresCapability(doc.FrontMatter, HardBreaksCapability) {
		return true
	}
	for _, c := range doc.Capabilities {
		if c == HardBreaksCapability {
			return true
		}
	}
	return false
}

// HasHardBreakSyntax reporta si algún párrafo (TextElement que no es HTML
// crudo) o algún punto, a cualquier profundidad y también dentro de una columna
// tipada, tiene un `<br>` que hard-breaks-v1 leería, esté declarada o no. Lo que
// un bloque ::: lleva adentro no cuenta: una lámina dibuja su Content, que no
// lee saltos.
func HasHardBreakSyntax(doc *AST) bool {
	if doc == nil {
		return false
	}
	for i := range doc.ContentBlocks {
		if elementsHaveHardBreaks(doc.ContentBlocks[i].Elements) {
			return true
		}
	}
	return false
}

func elementsHaveHardBreaks(elements []Element) bool {
	for _, el := range elements {
		switch e := el.(type) {
		case *TextElement:
			if !e.IsRawHTML && hardbreak.Present(e.Content) {
				return true
			}
		case *PointsElement:
			if pointsHaveHardBreaks(e.Items) {
				return true
			}
		case *GridElement:
			for i := range e.Columns {
				if elementsHaveHardBreaks(e.Columns[i].Elements) {
					return true
				}
			}
		}
	}
	return false
}

func pointsHaveHardBreaks(items []PointItem) bool {
	for i := range items {
		if hardbreak.Present(items[i].Content) || pointsHaveHardBreaks(items[i].SubPoints) {
			return true
		}
	}
	return false
}
