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
//  1. El `title:` del frontmatter, si no está vacío ni es de puros espacios
//     (uno así cuenta como no declarado). Va tal cual, sin sustituir
//     {{variables}}, como siempre. --title llega por acá: el pipeline lo
//     pone en una copia del frontmatter (ver withTitle).
//  2. El texto del primer `#` del nivel superior del documento: el Heading
//     del bloque "title" que arman los parsers de documentos, si no queda
//     vacío. Puede venir después de texto o de un `@include` (el `#` de un
//     archivo incluido cuenta, porque la expansión corre antes del parser),
//     pero un `#` dentro de un bloque `:::` o de un bloque de código no es
//     una sección y no cuenta. En strict es el primer `SECTION` de nivel 1,
//     o el segundo si el primero es `SECTION ""` seguido de otro de nivel 1
//     (appendTopLevelSection en core). Se le sustituyen las {{variables}}
//     del frontmatter como al encabezado en el cuerpo (titleHeadingText),
//     para que el título diga lo mismo que ese encabezado.
//  3. El nombre del archivo sin extensión, si se construyó desde un archivo
//     (sourcePath no vacío).
//  4. Vacío: una fuente en memoria (la vista previa del MCP) sin `title:` ni
//     `#`. El renderer de core pone entonces "Document" en el <title> y deja
//     vacíos el encabezado y el pie de la vista de página, también con un
//     `title:` de puros espacios (desde el core siguiente a v2.63.0; antes ese
//     dejaba el <title> en blanco).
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
	if declaredTitle(doc.FrontMatter) {
		return doc.FrontMatter.Title
	}
	for _, block := range doc.ContentBlocks {
		if block.BlockType == "title" && block.Heading != "" {
			if title := titleHeadingText(doc, block.Heading); strings.TrimSpace(title) != "" {
				return title
			}
			break
		}
	}
	if sourcePath != "" {
		base := filepath.Base(sourcePath)
		return strings.TrimSuffix(base, filepath.Ext(base))
	}
	return ""
}

// declaredTitle dice si el frontmatter declara un título: un `title:` que no
// está vacío ni es de puros espacios. Uno de puros espacios no se pinta en
// ninguna superficie, igual que un --title "   ", que es un error de uso.
func declaredTitle(fm *ast.FrontMatterNode) bool {
	return fm != nil && strings.TrimSpace(fm.Title) != ""
}

// titleHeadingText es el texto del primer `#` como lo muestra el cuerpo: con
// las {{variables}} del frontmatter sustituidas fuera de los code spans, y
// los saltos de línea de cada valor cambiados por un espacio (el mismo
// fieldVariables con flatVariables que el DOCX usa para el título de una
// sección, y lo que el HTML hace con proseLineVariables). Sin frontmatter
// no hay variables y queda tal cual, como en el cuerpo.
func titleHeadingText(doc *ast.AST, heading string) string {
	if !strings.Contains(heading, "{{") {
		return heading
	}
	return fieldVariables(heading, flatVariables(doc.FrontMatter.BuildVariables()))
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
