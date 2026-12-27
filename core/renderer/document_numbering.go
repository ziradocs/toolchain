// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package renderer

import (
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/inline"
)

// NumberedSections dice, por índice de doc.ContentBlocks, qué bloques son
// secciones que llevan número cuando la numeración está activa. Es la única
// regla: el índice, el cuerpo, la barra lateral y la vista de página del
// HTML, el PDF, el DOCX y el Markdown cuentan con ella, así que no pueden
// dar números distintos.
//
// Un bloque con Title es siempre una sección. El primer encabezado del
// documento queda en Heading (ver ast.ContentBlock) y puede ser dos cosas:
//
//   - el título del documento, que no se numera ni corre a los demás
//     (issue #100). Es así si el front matter no declara `title:`, o si
//     declara ese mismo texto;
//   - la primera sección, si el front matter declara un `title:` distinto:
//     el título ya se dibuja aparte y este encabezado se numera como los que
//     siguen. Antes quedaba sin número y la segunda sección salía como "1.".
//
// Si no hay otra sección que numerar, el primer encabezado queda sin
// número: es el único `#` de un documento hecho de `##`, y un "1." solo no
// ordena nada.
//
// Los títulos se comparan con TitleKey, con sus {{variables}} sustituidas y
// con el título de la fuente, no el de `doclang build --title` (ver
// ast.FrontMatterNode.SourceTitle): esa bandera no cambia la numeración.
func NumberedSections(doc *ast.AST) []bool {
	if doc == nil {
		return nil
	}
	out := make([]bool, len(doc.ContentBlocks))
	sections := 0
	for i, block := range doc.ContentBlocks {
		title, numbered := block.SectionTitle()
		title = inline.StripComments(title, inline.Line)
		out[i] = title != "" && (numbered || headingIsSection(doc, title))
		if out[i] {
			sections++
		}
	}
	if sections == 1 {
		for i, block := range doc.ContentBlocks {
			_, out[i] = block.SectionTitle()
		}
	}
	return out
}

// headingIsSection dice si heading, el texto del primer encabezado de doc,
// es una sección y no el título del documento (ver NumberedSections).
func headingIsSection(doc *ast.AST, heading string) bool {
	if doc.FrontMatter == nil {
		return false
	}
	fm := *doc.FrontMatter
	if fm.SourceTitle != nil {
		fm.Title = *fm.SourceTitle
	}
	if strings.TrimSpace(fm.Title) == "" {
		return false
	}
	variables := fm.BuildVariables()
	if variables == nil {
		variables = make(map[string]interface{})
	}
	variables = headingVariables(withLiteralCode(withDocument(variables, nil)))
	return TitleKey(proseLineVariables(heading, variables)) != TitleKey(proseLineVariables(fm.Title, variables))
}

// TitleKey es s para comparar dos títulos: sin distinguir mayúsculas,
// espacios repetidos ni marcas de énfasis Markdown (**, _, `).
func TitleKey(s string) string {
	s = strings.NewReplacer("*", "", "_", "", "`", "").Replace(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
