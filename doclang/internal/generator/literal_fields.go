// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"strings"

	"go.ziradocs.com/core/v2/inline"
)

// fieldVariables sustituye `{{nombre}}` en un campo de texto de una línea
// (una leyenda, un título, un texto alternativo) fuera de sus code spans: lo
// que va entre backticks es código y queda literal (issue #487), como en el
// HTML de core con RenderContext.LiteralCode, que empareja los code spans
// sobre el campo entero. El campo se escribe sin Markdown, así que los
// backticks se quedan en el texto, igual que en el HTML.
//
// Un `{{nombre}}` no tiene backticks, así que nunca cruza el borde de un code
// span: sustituir tramo por tramo da lo mismo que sustituir todo fuera de los
// spans.
func fieldVariables(text string, variables map[string]interface{}) string {
	if !strings.Contains(text, "{{") || !strings.Contains(text, "`") {
		return docxSubstitute(text, variables)
	}
	var b strings.Builder
	last := 0
	for _, sp := range markdownCodeSpans(text) {
		b.WriteString(docxSubstitute(text[last:sp[0]], variables))
		b.WriteString(text[sp[0]:sp[1]])
		last = sp[1]
	}
	b.WriteString(docxSubstitute(text[last:], variables))
	return b.String()
}

// plainField es fieldVariables para un campo que el HTML muestra sin sus marcas
// (inline.Plain): una leyenda, un texto alternativo, el título de un aviso, el
// autor de una cita. Sale sin comentarios y con sus entidades y escapes
// resueltos. El título de una figura no es Markdown y va con fieldVariables.
func plainField(text string, variables map[string]interface{}) string {
	return inline.Plain(fieldVariables(inline.StripComments(text, inline.Line), variables))
}
