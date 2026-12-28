// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"fmt"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/footnotes"
)

// FootnoteRule avisa de lo que un documento escribe como nota al pie y se
// queda como texto. Son avisos: el documento compila igual.
//
//   - FOOTNOTE001: una referencia sin definición.
//   - FOOTNOTE002: una definición sin referencia.
//   - FOOTNOTE003: una definición con la etiqueta de otra anterior.
//   - FOOTNOTE004: una referencia en el texto de una nota.
//   - FOOTNOTE005: una referencia en un campo de texto plano.
//   - FOOTNOTE006: una definición fuera de los párrafos de una sección.
//
// FOOTNOTE007, un bloque sangrado bajo una definición, lo avisa el parser,
// que es el que ve la sangría. SlideLang no tiene notas al pie y no avisa
// nada.
type FootnoteRule struct {
	dialect Dialect
}

func (r *FootnoteRule) setDialect(d Dialect) {
	r.dialect = d
}

func (r *FootnoteRule) Check(node ast.Node) []diagnostics.Diagnostic {
	doc, ok := node.(*ast.AST)
	if !ok || r.dialect != DialectDocuments {
		return nil
	}
	var out []diagnostics.Diagnostic
	for _, p := range footnotes.Resolve(doc).Problems() {
		id, msg := "", ""
		switch p.Kind {
		case footnotes.UndefinedReference:
			id, msg = "FOOTNOTE001", "footnote reference [^%[1]s] has no definition and stays as text; add a paragraph that starts with [^%[1]s]:"
		case footnotes.UnusedDefinition:
			id, msg = "FOOTNOTE002", "footnote [^%[1]s] is defined but nothing in the text refers to it, so it stays in the body"
		case footnotes.DuplicateDefinition:
			id, msg = "FOOTNOTE003", "footnote [^%[1]s] is already defined; the first definition is used and this one stays as text"
		case footnotes.ReferenceInNote:
			id, msg = "FOOTNOTE004", "footnote reference [^%[1]s] is inside another footnote and stays as text"
		case footnotes.UnsupportedReference:
			id, msg = "FOOTNOTE005", "footnote reference [^%[1]s] is in a plain text field, such as an alt text, a caption or the author of a quote, and stays as text"
		case footnotes.MisplacedDefinition:
			id, msg = "FOOTNOTE006", "footnote [^%[1]s] is defined inside a list item or another block and stays as text; move the definition out of it, to its own paragraph"
		default:
			continue
		}
		out = append(out, diagnostics.NewWarning(fmt.Sprintf(msg, p.Label), p.Position, "linter").WithRuleID(id))
	}
	return out
}
