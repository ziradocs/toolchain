// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"path/filepath"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/renderer"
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
	if title := titleHeadingText(doc, firstHeading(doc)); strings.TrimSpace(title) != "" {
		return title
	}
	if sourcePath != "" {
		base := filepath.Base(sourcePath)
		return strings.TrimSuffix(base, filepath.Ext(base))
	}
	return ""
}

// firstHeading es el primer `#` del nivel superior de doc, como se escribió, o
// "" si no hay (ver DocumentTitle).
func firstHeading(doc *ast.AST) string {
	for _, block := range doc.ContentBlocks {
		if block.BlockType == "title" && block.Heading != "" {
			return block.Heading
		}
	}
	return ""
}

// declaredTitle dice si el frontmatter declara un título: un `title:` que no
// está vacío ni es de puros espacios. Uno de puros espacios no se pinta en
// ninguna superficie, igual que un --title "   ", que es un error de uso.
func declaredTitle(fm *ast.FrontMatterNode) bool {
	return fm != nil && strings.TrimSpace(fm.Title) != ""
}

// titleHeadingText es el texto del primer `#` como lo escribe el cuerpo
// (titleSource). Sin frontmatter no hay variables.
func titleHeadingText(doc *ast.AST, heading string) string {
	var variables map[string]interface{}
	if doc.FrontMatter != nil {
		variables = doc.FrontMatter.BuildVariables()
	}
	return docxUnmark(titleSource(heading, inline.Read(doc), variables), "\\`", " ")
}

// titleSource es el Markdown de un título de documento o de sección: sin
// comentarios, con las ligas por referencia de links y con las {{variables}}
// sustituidas (headingVariables).
func titleSource(title string, links *inline.Document, variables map[string]interface{}) string {
	return headingVariables(links.Source(title, inline.Line), variables)
}

// titleText es el texto de un título sin sus marcas ni sus ligas, para los
// lugares que lo repiten fuera del cuerpo: el índice y los metadatos. Es la
// regla de core (documentTitleText).
func titleText(source string) string {
	text := docxInlineText(source, docxParseInline(source), 0, len(source), true)
	return strings.Join(strings.Fields(text), " ")
}

// documentTitleBlock es el bloque de título del HTML sin viewer y del PDF:
// lo mismo que el DOCX pinta antes del índice (renderFrontMatter), con la
// misma regla para no repetir el título cuando el primer encabezado dice lo
// mismo (planDocumentTitle):
//
//   - el encabezado se eleva al lugar del título, con su ancla y su número,
//     si no hay contenido antes de él;
//   - si hay contenido antes, el título no se pinta y el encabezado se queda
//     en su lugar;
//   - si no, el `title:` declarado, leído como en el cuerpo (Markdown en
//     línea y {{variables}}).
//
// Debajo van el autor y la fecha, los mismos campos que el DOCX. Devuelve
// nil, sin bloque, si opts no lo pide (ver GeneratorOptions.TitleBlock),
// si no hay front matter o si no queda nada que dibujar.
//
// Un título que no viene del front matter (el del primer `#` o el del nombre
// del archivo, ver DocumentTitle) nunca se pinta: ya está en el cuerpo, o
// no es del documento. Tampoco el de --title sobre una fuente sin front
// matter: el pipeline no pide el bloque ahí (withTitle no prende nada más
// que el título).
func documentTitleBlock(doc *ast.AST, opts GeneratorOptions) *renderer.DocumentTitleBlock {
	if !opts.TitleBlock || doc == nil || doc.FrontMatter == nil {
		return nil
	}
	fm := doc.FrontMatter
	sectionAnchors := renderer.DocumentSectionAnchors(doc, true)
	plan := planDocumentTitle(doc, opts.Numbering, sectionAnchors, fm.BuildVariables())
	block := &renderer.DocumentTitleBlock{Meta: []string{fm.Author, fm.Date}}
	switch {
	case plan.hoistedBlock >= 0:
		block.HoistFirstSection = true
	case plan.omitTitle:
		// El mismo texto sale más abajo como encabezado de su sección.
	case declaredTitle(fm):
		block.Title = fm.Title
	}
	if !block.HoistFirstSection && block.Title == "" && strings.TrimSpace(fm.Author) == "" && strings.TrimSpace(fm.Date) == "" {
		return nil
	}
	return block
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
