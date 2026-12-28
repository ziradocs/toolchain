// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package formatter

import (
	"fmt"
	"regexp"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
)

// FormatDocumentStrict serializa doc al dialecto strict de DocLang: bloques
// `SECTION` declarados (ver parser.DocumentStrictParser). Es el par de
// FormatDocument, que emite el dialecto flex, y comparte con FormatStrict
// —el serializador de presentaciones— todo el vocabulario de elementos: un
// TEXT, una TABLE o un <<mermaid>> se escriben igual dentro de un SECTION
// que dentro de un SLIDE.
//
// Usarlo sobre un documento flex es una TRANSPILACIÓN, no un formateo: la
// salida es un documento distinto en un dialecto distinto. Es una operación
// legítima y deseada (es como se promueve un borrador a artefacto
// auditable), pero el caller tiene que saber que lo es.
func FormatDocumentStrict(doc *ast.AST) (string, error) {
	if err := validateLiteralRepresentation(doc); err != nil {
		return "", err
	}
	out, err := formatDocumentStrictWithoutIDs(doc)
	if err != nil {
		return "", err
	}
	if err := checkNestedBlockElements(doc, reparseFormatted(out, true)); err != nil {
		return "", err
	}
	out, err = placeImageContexts(doc, out, true)
	if err != nil {
		return "", err
	}
	return formatNodeIDs(doc, out, true)
}

func formatDocumentStrictWithoutIDs(doc *ast.AST) (string, error) {
	var b strings.Builder

	// Un documento sin frontmatter también necesita uno: sin `mode: strict`
	// la salida se reparsea como flex, donde `SECTION` no significa nada y
	// todo el documento cae en la sección inicial sin encabezado como prosa.
	// Markdown común sin frontmatter es justo el caso de `doclang fmt
	// --strict` sobre un .md de proyecto.
	fmNode := extensionFrontMatter(doc, "strict")
	if fmNode == nil {
		fmNode = &ast.FrontMatterNode{Mode: "strict"}
	}
	fm, err := formatFrontMatter(fmNode, frontMatterOverrides(fmNode, "strict"), frontMatterFallbacks(fmNode))
	if err != nil {
		return "", err
	}
	b.WriteString(fm)

	anchorPlan := planDocumentAnchors(doc)
	needsBlankLine := fm != ""
	prevAbsorbs := false // el elemento anterior es un CODE: ver absorbsTrailingBlankLines
	for i := range doc.ContentBlocks {
		block := &doc.ContentBlocks[i]

		// Misma regla posicional que FormatDocument: el bloque "title" lleva
		// su texto en Heading, los "content" en Title.
		title := block.Heading
		if title == "" {
			title = block.Title
		}
		if err := checkSectionTitle("content_block", title); err != nil {
			return "", err
		}

		if needsBlankLine && !prevAbsorbs {
			b.WriteString("\n")
		}
		needsBlankLine = true
		prevAbsorbs = false
		fmt.Fprintf(&b, "SECTION %s\n", quote(title))

		prevNotes := false // el elemento anterior termina en un cuerpo multilínea de @notes
		prevPipeTable := false
		for _, el := range block.Elements {
			heading, isHeading := asDocumentHeading(el)
			if prevNotes && !isHeading {
				// Un SECTION ya abre con su propia línea en blanco.
				b.WriteString("\n")
			}
			prevNotes = endsWithNotesBody(el)
			if isHeading {
				if err := checkSectionTitle("text", heading.text); err != nil {
					return "", err
				}
				if !prevAbsorbs {
					b.WriteString("\n")
				}
				prevAbsorbs = false
				fmt.Fprintf(&b, "SECTION %s\n", quote(heading.text))
				fmt.Fprintf(&b, "  level: %d\n", heading.level)
				// El `id:` solo se re-emite cuando NO es derivable del
				// título en su posición (contando los repetidos, ver
				// planDocumentAnchors). Emitirlo siempre sería ruido en
				// cada subsección, y omitirlo cuando sí importa cambiaría a
				// dónde apunta una referencia.
				if heading.id != "" && anchorPlan.mustDeclare(el) {
					fmt.Fprintf(&b, "  id: %s\n", heading.id)
				}
				prevPipeTable = false
				continue
			}

			elText, err := formatDocumentStrictElement(el)
			if err != nil {
				return "", err
			}
			if prevPipeTable && startsPipeTable(elText) {
				b.WriteString("\n")
			}
			b.WriteString(elText)
			prevPipeTable = isPipeTable(el, elText)
			prevAbsorbs = absorbsTrailingBlankLines(el)
		}
	}

	out := b.String()
	if prevAbsorbs {
		// Ver el mismo recorte en formatStrictWithoutIDs.
		out = strings.TrimSuffix(out, "\n")
	}
	return out, nil
}

// formatDocumentStrictElement es formatStrictElement para lo que un documento
// escribe distinto: las notas y los saltos forzados dentro de un item.
func formatDocumentStrictElement(el ast.Element) (string, error) {
	switch e := el.(type) {
	case *ast.ChecklistElement:
		text, err := formatStrictChecklist(e, true)
		if err != nil || text == "" {
			return "", err
		}
		return indent(text, 2) + "\n", nil
	case *ast.PointsElement:
		if err := checkPointBreaks(e.Items); err != nil {
			return "", err
		}
	}
	return formatStrictElement(footnoteSource(el))
}

// checkSectionTitle valida el título de un SECTION, que NO usa la guarda
// genérica checkQuotable.
//
// checkQuotable prohíbe la comilla doble porque los lectores de campos
// entrecomillados del dialecto (las properties de un SLIDE, IMAGE, TABLE…)
// cierran el valor en la PRÓXIMA comilla y truncarían el resto. El título de
// un SECTION no se lee así: parseSectionHeader corta en la ÚLTIMA comilla de
// la línea, precisamente para que un título con comillas adentro sobreviva
// sin necesitar escapes. Aplicarle la guarda genérica rechazaba al formatear
// títulos que el parser acepta y conserva —`SECTION "El informe "final""`—,
// es decir, rompía el round-trip en un caso que el propio parser tiene
// testeado.
//
// Lo que sí es irrepresentable es un salto de línea: un SECTION vive en una
// sola línea, así que un título multilínea produciría texto que no
// re-parsea. Es inalcanzable desde cualquier parser (ambos dialectos leen el
// título de una línea), pero un AST construido a mano o modificado por un
// filtro externo sí puede traerlo.
func checkSectionTitle(nodeType, title string) error {
	if strings.ContainsAny(title, "\n\r") {
		return newUnsupported(nodeType, fmt.Sprintf(
			"the title of a %s cannot contain line breaks (%q): the syntax declares it on a single line",
			"SECTION", title))
	}
	return nil
}

// authoredHeadingText devuelve el texto que el autor escribió para un
// encabezado legado, cuando el elemento todavía lo trae. El parser lo guarda
// en HeadingSource (en memoria, no se serializa) junto con el HTML que armó a
// partir de él, y solo es de fiar mientras Content siga siendo ese HTML: la
// misma condición con la que renderer.HeadingContentHTML decide reconstruir el
// encabezado desde la fuente. Si Content cambió por otro camino, el HTML
// manda y la fuente ya no lo describe.
func authoredHeadingText(t *ast.TextElement) (string, bool) {
	if t.Level == 0 || t.HeadingSource == "" {
		return "", false
	}
	if t.Content != t.HeadingContent && t.Content != renderer.HeadingHTML(t.Level, t.HeadingSource, t.HeadingAnchor) {
		return "", false
	}
	return t.HeadingSource, true
}

// documentHeadingRe extrae nivel, id y texto interno de un
// `<h2 id="...">…</h2>` — la forma exacta que produce
// parser.buildHeadingElement para cada subsección, en los dos dialectos.
//
// A diferencia de subsectionHeadingRe (el de FormatDocument, que emite
// `## texto` y por eso descarta el id), acá el id se CAPTURA: en strict es
// declarable con `id:` y perderlo cambiaría el anchor al que apunta una
// referencia.
var documentHeadingRe = regexp.MustCompile(`(?s)^<h([1-6])(?: id="([^"]*)")?>(.*)</h[1-6]>$`)

type documentHeading struct {
	level int
	id    string
	text  string
}

// asDocumentHeading reconoce un TextElement RawHTML que es un encabezado de
// subsección y recupera su texto.
//
// Mientras el elemento conserve la fuente autoral en memoria (HeadingSource,
// ver authoredHeadingText) el texto vuelve exacto, con su énfasis. Sin ella
// —un AST que llegó por JSON o por un filtro externo— la reconstrucción es
// best-effort por la razón documentada en formatSubsectionHeading:
// buildHeadingElement corrió el original por ProcessInlineMarkdownSecureLine,
// que convierte `**bold**` en <strong>, una transformación no invertible (un
// <strong> tecleado a mano produce el mismo elemento). Entonces se recupera
// el texto sin el énfasis, que re-parsea a la misma estructura.
func asDocumentHeading(el ast.Element) (documentHeading, bool) {
	if h, ok := el.(*ast.HeadingElement); ok {
		// El tipado trae la fuente autoral: nada que des-renderizar.
		return documentHeading{level: h.Level, id: h.Anchor, text: h.Text}, true
	}
	t, ok := el.(*ast.TextElement)
	if !ok || !t.IsRawHTML {
		return documentHeading{}, false
	}
	m := documentHeadingRe.FindStringSubmatch(t.Content)
	if m == nil {
		return documentHeading{}, false
	}

	if source, ok := authoredHeadingText(t); ok {
		return documentHeading{level: int(m[1][0] - '0'), id: m[2], text: source}, true
	}

	// LangSpanHTMLToSource antes de stripTags por el mismo motivo que en
	// formatSubsectionHeading (issue #63): un <span lang="xx"> marca un
	// pasaje en otro idioma y colapsarlo a texto liso es un defecto de
	// accesibilidad silencioso; a diferencia del énfasis, sí es invertible
	// sin ambigüedad.
	return documentHeading{
		level: int(m[1][0] - '0'),
		id:    m[2],
		text:  stripTags(renderer.LangSpanHTMLToSource(escapeLiteralDelimiters(m[3]))),
	}, true
}
