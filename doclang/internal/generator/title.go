// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"path/filepath"
	"strings"

	"go.ziradocs.com/core/v2/ast"
)

// DocumentTitle resuelve el título de un documento para los metadatos de
// salida y los encabezados corridos: el <title> y el encabezado y el pie de
// vista de página del HTML, el /Title y el encabezado corrido del PDF y el
// dc:title del DOCX. Es la misma regla con o sin frontmatter (issue #553):
//
//  1. El `title:` del frontmatter, si no está vacío. --title llega por acá:
//     el pipeline lo pone en una copia del frontmatter (ver withTitle).
//  2. El texto del primer `#` del documento, aunque no esté en la primera
//     línea: el Heading del bloque "title" que arman los parsers de
//     documentos (el primer `SECTION` de nivel 1 en strict). Se lee del AST
//     y no de las líneas crudas, para no confundir un `# comentario` dentro
//     de un bloque de código con un encabezado. Va tal cual está en la
//     fuente, sin sustituir {{variables}}, igual que el `title:`.
//  3. El nombre del archivo sin extensión, si se construyó desde un archivo
//     (sourcePath no vacío).
//  4. Vacío: una fuente en memoria (la vista previa del MCP) sin `title:` ni
//     `#`. El renderer de core pone entonces "Document" en el <title>.
//
// Antes, un frontmatter sin `title:` cortaba en el paso 1 con un título
// vacío: el <title> y el /Title decían "Document" mientras el dc:title
// seguía al primer `#`.
//
// Lo que se pinta en el cuerpo no sale de acá: el párrafo de título del
// DOCX, `{{title}}` y la salida Markdown solo leen el `title:` declarado (o
// --title). Un título que sale del primer `#` ya está en el cuerpo como ese
// encabezado. Por eso tampoco se sintetiza un FrontMatterNode: prendería el
// TOC y la numeración de `doclang build` (que solo se activan con
// frontmatter), resolvería `{{title}}` y con eso podría mover ids de
// encabezados, agregaría un bloque `---` y un `# título` a la salida
// Markdown, y cambiaría el AST que devuelve get_ast y que lee `doclang fmt`.
func DocumentTitle(doc *ast.AST, sourcePath string) string {
	if doc == nil {
		return ""
	}
	if doc.FrontMatter != nil && doc.FrontMatter.Title != "" {
		return doc.FrontMatter.Title
	}
	for _, block := range doc.ContentBlocks {
		if block.BlockType == "title" && block.Heading != "" {
			return block.Heading
		}
	}
	if sourcePath != "" {
		base := filepath.Base(sourcePath)
		return strings.TrimSuffix(base, filepath.Ext(base))
	}
	return ""
}

// outputTitle es el título que usan el HTML, el PDF y el DOCX para sus
// metadatos y encabezados corridos: DocumentTitle sin ruta (el `title:` o
// el primer `#`) y, sin ninguno, fallback (GeneratorOptions.Title, que el
// pipeline resuelve con DocumentTitle y la ruta del archivo). Con el
// fallback que pasa el pipeline da lo mismo que DocumentTitle(doc, ruta).
//
// Antes el DOCX tenía su propia regla: con frontmatter sin `title:` no caía
// al nombre del archivo, y antes del primer `#` tomaba el Title de cualquier
// sección (en strict, un `SECTION "X"` después de dos `SECTION ""`).
func outputTitle(doc *ast.AST, fallback string) string {
	if title := DocumentTitle(doc, ""); title != "" {
		return title
	}
	return fallback
}
