// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/labels"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// MarkdownGenerator genera documentos Markdown
type MarkdownGenerator struct {
	logger util.Logger
	lang   string
	// headingOffset se setea al inicio de Generate — ver su doc comment ahí.
	// Cero para un MarkdownGenerator recién construido (fuera de Generate,
	// como en la mayoría de los tests de este archivo, que llaman
	// renderElement directo).
	headingOffset int
	// locate nombra la línea de un aviso (GeneratorOptions.LocateLine).
	locate GeneratorOptions
	// declaredAnchors son los ids que escriben {#id}, decididos por Generate
	// (planMarkdownAnchors) antes de escribir el cuerpo. Un encabezado de
	// nivel 2-6 con id de respaldo (seccion, seccion-N) solo escribe {#id} si
	// está acá (ver renderElement).
	declaredAnchors map[string]bool
	// headings, mientras no es nil, recoge cada encabezado de nivel 2-6 que
	// escribe renderElement, en orden (lo usa la pasada previa de Generate).
	headings *[]markdownHeading
}

// markdownFallbackAnchor es el id que reparte core cuando el texto de un
// encabezado no deja ningún carácter para un id (anchors.DocumentFallback,
// con su sufijo si se repite).
var markdownFallbackAnchor = regexp.MustCompile(`^seccion(-[0-9]+)?$`)

// isMarkdownFallbackAnchor dice si id es el de respaldo de un encabezado
// cuyo texto no dio id (derived es renderer.DeriveAnchor del texto). Antes
// de #267 ese encabezado no tenía id: un `## Цели` salía sin {#id}, y la
// tabla de contenido enlazaba el título en minúsculas, que GFM y Pandoc
// resuelven.
func isMarkdownFallbackAnchor(id, derived string) bool {
	return derived == "" && markdownFallbackAnchor.MatchString(id)
}

// markdownTOCSlug es el destino con que la tabla de contenido enlaza una
// sección que no declara {#id}: el título en minúsculas con guiones, que
// deja al visor destino resolverlo con su propio slug.
func markdownTOCSlug(title string) string {
	return strings.ToLower(strings.ReplaceAll(title, " ", "-"))
}

// markdownItemText es el texto de un item de lista. La línea que sigue a un
// salto forzado va en la columna de contenido del item, después de prefix.
func markdownItemText(text, prefix string, column int) string {
	return strings.ReplaceAll(text, "\n", "\n"+prefix+strings.Repeat(" ", column))
}

// markdownSectionTitle es el título de una sección sin sus comentarios, que no
// son parte de su entrada en la tabla de contenido ni de su id.
func markdownSectionTitle(block ast.ContentBlock) string {
	title, _ := block.SectionTitle()
	return inline.StripComments(title, inline.Line)
}

func markdownTypedPoints(items []ast.PointItem) bool {
	for _, item := range items {
		if item.SubListType != "" || markdownTypedPoints(item.SubPoints) {
			return true
		}
	}
	return false
}

func renderTypedMarkdownPoints(items []ast.PointItem, listType string, indent int) string {
	var b strings.Builder
	for i, item := range items {
		marker := "-"
		if listType == "ordered" {
			marker = fmt.Sprintf("%d.", i+1)
		}
		fmt.Fprintf(&b, "%s%s %s\n", strings.Repeat(" ", indent), marker, markdownItemText(item.Content, "", indent+len(marker)+1))
		if len(item.SubPoints) > 0 {
			// CommonMark nests a child list at the parent's content column.
			// Ordered markers widen at 10, 100, etc.; a fixed step can turn
			// children into siblings when the parent marker is numbered.
			b.WriteString(renderTypedMarkdownPoints(item.SubPoints, item.SubListType, indent+len(marker)+1))
		}
	}
	return b.String()
}

// renderLegacyMarkdownPoints escribe una lista sin nested-list-types-v1 con
// todos sus niveles (antes solo salía el primero y las sublistas se perdían).
// Cada sublista va en la columna de contenido de su item, que es donde
// CommonMark busca a los hijos. Su tipo es el marcador que escribió el autor
// (SubListMarker, Marker, en memoria) o el de su padre si el AST vino de JSON;
// una lista numerada empieza en start (list-start-v1) o en el número que el
// autor escribió primero.
func renderLegacyMarkdownPoints(items []ast.PointItem, listType string, start *int64, indent int) string {
	var b strings.Builder
	number := int64(0)
	prevKind, prevDelim := "", ""
	for i := range items {
		item := &items[i]
		kind := listType
		if item.Marker != "" {
			kind = item.Marker
		}
		marker := "-"
		delim := ""
		if kind == "ordered" {
			delim = markdownDelimiter(item)
			if kind != prevKind || delim != prevDelim {
				number = markdownListStart(start, i, item)
				// Una lista numerada que no empieza en 1 no interrumpe el
				// texto de arriba en CommonMark: va con una línea en blanco.
				if number != 1 && (indent > 0 || i > 0) {
					b.WriteString("\n")
				}
			} else {
				number++
			}
			marker = fmt.Sprintf("%d%s", number, delim)
		}
		prevKind, prevDelim = kind, delim
		fmt.Fprintf(&b, "%s%s %s\n", strings.Repeat(" ", indent), marker, markdownItemText(item.Content, "", indent+len(marker)+1))
		if len(item.SubPoints) > 0 {
			child := item.SubListMarker
			if child == "" {
				child = kind
			}
			b.WriteString(renderLegacyMarkdownPoints(item.SubPoints, child, nil, indent+len(marker)+1))
		}
	}
	return b.String()
}

// markdownListStart es el número del primer item de un tramo numerado.
func markdownListStart(start *int64, i int, item *ast.PointItem) int64 {
	if i == 0 && start != nil {
		return *start
	}
	// PointItem.WrittenOrdinal es nuevo en core; con un core anterior la
	// aserción falla y la lista empieza en 1, como antes.
	if w, ok := any(item).(interface{ WrittenOrdinal() (int64, bool) }); ok {
		if n, has := w.WrittenOrdinal(); has {
			return n
		}
	}
	return 1
}

// markdownDelimiter es el delimitador que escribió el autor ("1)" abre otra
// lista que "1." en CommonMark), o "." si no se conoce.
func markdownDelimiter(item *ast.PointItem) string {
	if w, ok := any(item).(interface{ WrittenDelimiter() string }); ok {
		if d := w.WrittenDelimiter(); d == ")" {
			return d
		}
	}
	return "."
}

// renderMarkdownChecklist escribe las tareas con todos sus niveles.
func renderMarkdownChecklist(items []ast.ChecklistItem, indent int) string {
	var b strings.Builder
	for _, item := range items {
		checked := " "
		if item.Checked {
			checked = "x"
		}
		fmt.Fprintf(&b, "%s- [%s] %s\n", strings.Repeat(" ", indent), checked, markdownItemText(item.Content, "", indent+2))
		b.WriteString(renderMarkdownChecklist(item.SubItems, indent+2))
	}
	return b.String()
}

// markdownQuoteLines antepone "> " a cada línea: antes solo la primera lo
// llevaba y el resto de la cita salía como un párrafo fuera de ella. Una
// línea vacía queda como ">" para no cortar la cita. La sangría que traen los
// items anidados es relativa a su item, así que no abre un bloque de código.
//
// La prosa que sigue a una lista lleva una línea ">" en blanco delante: sin
// ella un lector CommonMark la toma como continuación perezosa del último
// item, mientras que core la dibuja como un párrafo aparte. La misma partición
// en prosa y listas que el DOCX (splitBody) decide dónde termina cada lista.
func markdownQuoteLines(content string) string {
	var b strings.Builder
	afterList := false
	for _, part := range splitBody(content) {
		if part.items != nil {
			afterList = true
		} else if afterList {
			if len(part.lines) > 0 && strings.TrimSpace(part.lines[0]) != "" {
				b.WriteString(">\n")
			}
			afterList = false
		}
		for _, line := range part.lines {
			if strings.TrimSpace(line) == "" {
				b.WriteString(">\n")
				continue
			}
			b.WriteString("> " + line + "\n")
		}
		if part.items != nil {
			b.WriteString(markdownBodyItems(part.items, 0))
		}
	}
	return b.String()
}

// markdownBodyItems escribe una lista de la prosa de una cita o un bloque,
// dentro de la cita, con cada sublista en la columna de contenido de su item.
func markdownBodyItems(items []*bodyItem, indent int) string {
	var b strings.Builder
	for r, run := range bodyRuns(items) {
		number := run[0].ordinal
		if run[0].ordered && number != 1 && (indent > 0 || r > 0) {
			b.WriteString(">\n")
		}
		for _, item := range run {
			marker := "-"
			if item.ordered {
				marker = fmt.Sprintf("%d%c", number, item.delim)
				number++
			}
			fmt.Fprintf(&b, "> %s%s %s\n", strings.Repeat(" ", indent), marker, markdownItemText(item.text, "> ", indent+len(marker)+1))
			b.WriteString(markdownBodyItems(item.children, indent+len(marker)+1))
		}
	}
	return b.String()
}

// NewMarkdownGenerator crea un nuevo generador Markdown
func NewMarkdownGenerator(log util.Logger) *MarkdownGenerator {
	return &MarkdownGenerator{
		logger: log,
	}
}

// Generate genera un documento Markdown
func (m *MarkdownGenerator) Generate(doc *ast.AST, outputFile string, opts GeneratorOptions) error {
	m.logger.Info("MARKDOWN", "Building Markdown document...")

	var md strings.Builder

	// headingOffset (issue #52): 1 cuando el título del documento se emite
	// como "#" más abajo, 0 en caso contrario — así una sección (y el
	// encabezado del índice) siempre renderiza exactamente un
	// nivel por debajo del título del documento, y cada heading anidado
	// (renderElement, más abajo) exactamente un nivel por debajo de SU
	// propia sección, en vez de colisionar con ella al mismo "##" (el
	// defecto original de este issue). Campo del receiver, no parámetro de
	// renderElement: renderElement se llama directo desde ~15 tests que no
	// esperan ese offset (siempre 0, el default de un MarkdownGenerator
	// creado a mano fuera de Generate).
	m.locate = opts
	m.headingOffset = 0
	m.lang = documentLang(doc, opts.DefaultLang)
	tocTitle := labels.ForLanguage(m.lang).ContentsTitle
	if declaredTitle(doc.FrontMatter) {
		m.headingOffset = 1
	}
	sectionLevel := 1 + m.headingOffset

	// Add frontmatter if present
	if doc.FrontMatter != nil {
		md.WriteString("---\n")
		// Un title: de puros espacios no se escribe: no declara título (ver
		// declaredTitle), y sin comillas se releería vacío.
		if declaredTitle(doc.FrontMatter) {
			fmt.Fprintf(&md, "title: %s\n", doc.FrontMatter.Title)
		}
		if doc.FrontMatter.Author != "" {
			fmt.Fprintf(&md, "author: %s\n", doc.FrontMatter.Author)
		}
		if doc.FrontMatter.Date != "" {
			fmt.Fprintf(&md, "date: %s\n", doc.FrontMatter.Date)
		}
		// Solo el lang: que el autor declaró. --default-lang
		// (GeneratorOptions.DefaultLang) es un valor por defecto del entorno
		// (la extensión y la plataforma siempre mandan uno, aunque sea "es"),
		// no un cambio del documento: el Markdown regenerado no gana una
		// línea lang: que nadie escribió.
		if doc.FrontMatter.Lang != "" {
			fmt.Fprintf(&md, "lang: %s\n", yamlQuotedScalar(doc.FrontMatter.Lang))
		}
		// header:/footer:/layout_defaults: (issue #117): antes se perdían en
		// silencio en el round-trip a Markdown — un .doclang con `header:`
		// producía un .md sin rastro de esa config. Markdown no tiene
		// noción de página, así que esto es passthrough puro (no hay nada
		// que renderizar, a diferencia de HTML/PDF/DOCX).
		if doc.FrontMatter.HeaderFooter != nil {
			writeHeaderFooterYAML(&md, doc.FrontMatter.HeaderFooter)
		}
		// watermark: (issue #179): mismo passthrough puro que header/footer
		// arriba — Markdown no tiene concepto de página, así que no hay
		// nada que renderizar de esto, solo preservarlo en el round-trip.
		if doc.FrontMatter.Watermark != nil {
			writeWatermarkYAML(&md, doc.FrontMatter.Watermark)
		}
		md.WriteString("---\n\n")
	}

	// Add main title
	if declaredTitle(doc.FrontMatter) {
		fmt.Fprintf(&md, "# %s\n\n", doc.FrontMatter.Title)
	}

	sectionHashes := strings.Repeat("#", sectionLevel)

	// El id de cada encabezado de sección es el del HTML
	// (renderer.DocumentSectionAnchors, issue #267, con el código literal de
	// doclang). El Markdown lo declara con {#id}, sintaxis de Pandoc y
	// kramdown, solo cuando algo del documento lo necesita
	// (planMarkdownAnchors): un vínculo o una entrada de la tabla de
	// contenido que sin él no llegaría a ese encabezado en Pandoc.
	//
	// Si nada lo necesita, la sección sale como antes de #267, sin {#id}:
	// GFM no lee esa sintaxis y la mostraría en el título, y doclang tampoco
	// la lee al volver a compilar el Markdown. Así, una sección sin letras
	// latinas (id seccion o seccion-N) a la que ningún vínculo apunta y cuyo
	// título no se repite sale igual que antes: `# Введение` deja en la tabla
	// de contenido #введение, que GFM y Pandoc resuelven. `# 🚀` deja #🚀,
	// que no resuelve en ninguno de los dos, igual que antes; declarar
	// {#seccion} lo arreglaría en Pandoc a cambio de llaves visibles en GFM,
	// y en un documento sin ids repetidos se prefiere la salida de antes.
	sectionAnchors := renderer.DocumentSectionAnchors(doc, true)

	// Pasada previa: el cuerpo se arma una vez con un logger mudo
	// (renderElement solo avisa, no cambia estado) para recoger, en orden, los
	// encabezados que escribe el Markdown y los ids a los que apunta algún
	// vínculo, antes de decidir qué encabezados declaran {#id}.
	linked := map[string]bool{}
	var headings []markdownHeading
	if declaredTitle(doc.FrontMatter) {
		headings = append(headings, markdownHeading{text: doc.FrontMatter.Title, section: -1})
	}
	if opts.TOC {
		headings = append(headings, markdownHeading{text: tocTitle, section: -1})
	}
	logger := m.logger
	m.logger = util.NewNoop()
	m.declaredAnchors = nil
	m.headings = &headings
	numberedSections := renderer.NumberedSections(doc)
	prepassNum := 1
	for i, block := range doc.ContentBlocks {
		if title := markdownSectionTitle(block); title != "" {
			numbered := numberedSections[i]
			collectMarkdownLinkTargets(title, linked)
			text := title
			if opts.Numbering && numbered {
				text = fmt.Sprintf("%d. %s", prepassNum, title)
			}
			if numbered {
				prepassNum++
			}
			headings = append(headings, markdownHeading{
				text: text, id: sectionAnchors[i], section: i,
				key: markdownTOCSlug(title), derived: renderer.DeriveAnchor(title),
			})
		}
		for _, element := range block.Elements {
			out := markdownElementImages(element, m.renderElement(element))
			collectMarkdownLinkTargets(out, linked)
			// Un # que el Markdown escribe como texto (en una cita, un `##`
			// vacío) también es un encabezado para Pandoc, sin id en el HTML.
			for _, text := range markdownTextHeadings(element, out) {
				headings = append(headings, markdownHeading{text: text, section: -1})
			}
		}
	}
	m.headings = nil
	m.logger = logger
	m.declaredAnchors = planMarkdownAnchors(headings, linked, opts.TOC)

	declaredAnchor := make([]string, len(doc.ContentBlocks))
	for i, anchor := range sectionAnchors {
		if anchor != "" && m.declaredAnchors[anchor] {
			declaredAnchor[i] = anchor
		}
	}

	// Table of contents
	if opts.TOC {
		fmt.Fprintf(&md, "%s %s\n\n", sectionHashes, tocTitle)
		sectionNum := 1
		for i, block := range doc.ContentBlocks {
			title := markdownSectionTitle(block)
			numbered := numberedSections[i]
			if title != "" {
				anchor := markdownTOCSlug(title)
				if declaredAnchor[i] != "" {
					anchor = declaredAnchor[i]
				}
				if opts.Numbering && numbered {
					fmt.Fprintf(&md, "- [%d. %s](#%s)\n", sectionNum, title, anchor)
				} else {
					fmt.Fprintf(&md, "- [%s](#%s)\n", title, anchor)
				}
				if numbered {
					sectionNum++
				}
			}
		}
		md.WriteString("\n")
	}

	// Document body
	sectionNum := 1
	for i, block := range doc.ContentBlocks {
		title := markdownSectionTitle(block)
		numbered := numberedSections[i]
		if title != "" {
			idAttr := ""
			if declaredAnchor[i] != "" {
				idAttr = fmt.Sprintf(" {#%s}", declaredAnchor[i])
			}
			if opts.Numbering && numbered {
				fmt.Fprintf(&md, "%s %d. %s%s\n\n", sectionHashes, sectionNum, title, idAttr)
			} else {
				fmt.Fprintf(&md, "%s %s%s\n\n", sectionHashes, title, idAttr)
			}
			if numbered {
				sectionNum++
			}
		}

		// Generate content for each element
		for _, element := range block.Elements {
			md.WriteString(markdownElementImages(element, m.renderElement(element)))
			md.WriteString("\n")
		}

		// Page break marker (HTML comment)
		if opts.PageBreaks && i < len(doc.ContentBlocks)-1 {
			md.WriteString("\n---\n\n")
		}
	}

	// Write to file
	if err := os.WriteFile(outputFile, []byte(md.String()), 0644); err != nil {
		return fmt.Errorf("failed to write Markdown file: %w", err)
	}

	m.logger.Info("MARKDOWN", "Markdown document generated successfully")
	return nil
}

// renderElement convierte un elemento AST a Markdown
func (m *MarkdownGenerator) renderElement(element ast.Element) string {
	switch elem := element.(type) {
	case *ast.HeadingElement:
		// Generator.Generate ya baja los encabezados tipados; este case cubre
		// a un caller que llame renderElement directo con el AST sin bajar.
		return m.renderElement(renderer.LegacyHeadingElement(elem))
	case *ast.TextElement:
		// Level (issue #22) es la fuente de verdad cuando está poblado —
		// mismo criterio que docx.go's renderText: evita el acoplamiento
		// frágil de adivinar si Content es un heading mirando su forma.
		// Sin Level (Level == 0, un AST sin ese campo o un párrafo real),
		// Content se vuelca tal cual, comportamiento histórico preservado.
		if elem.Level > 0 {
			text := elem.Content
			anchor := ""
			id, always := "", false
			declared := m.declaredAnchors
			if m := headingHTMLPattern.FindStringSubmatch(elem.Content); m != nil {
				text = m[1]
				// issue #63 code review finding #1: text es HTML ya
				// renderizado (parser.parseSubsectionHeader corrió el
				// pipeline inline completo en tiempo de parseo) — antes de
				// este fix, un [texto]{lang=xx} en un heading salía como
				// <span lang="xx"> literal en el Markdown en vez de la
				// sintaxis fuente. renderer.LangSpanHTMLToSource
				// reconstruye [texto]{lang=xx} (mismo inverso que usa
				// core/formatter/document.go para el mismo problema);
				// docxStripHeadingMarkup (docx.go, mismo paquete) colapsa
				// cualquier otro tag que quede (<strong>, <em>, <code>, un
				// span de idioma inválido que LangSpanHTMLToSource dejó
				// intacto) a texto plano — misma pérdida de fidelidad ya
				// documentada y aceptada en core/formatter/document.go's
				// stripTags para bold/italic.
				// Los delimitadores que el HTML muestra como texto (`\*` en la
				// fuente) vuelven escapados: el énfasis se aplana a texto, y un
				// `*` suelto en el Markdown lo mostraría en cursiva cualquier
				// visor.
				lines := strings.Split(text, "<br>")
				for i, line := range lines {
					lines[i] = docxStripHeadingMarkup(headingImagesToMarkdown(renderer.LangSpanHTMLToSource(markdownEscapeLiteralDelimiters(line))))
				}
				text = strings.Join(lines, "<br>")
				// Preservar el id="..." del <hN> ya renderizado como un
				// anchor explícito (sintaxis {#id}, soportada por
				// Pandoc/kramdown): sin esto, un link en el mismo
				// documento como [ver](#mi-seccion) deja de resolver en
				// cuanto el auto-slug del renderer de Markdown destino
				// difiere del sanitizeAnchor que usó el parser (acentos,
				// emoji, puntuación se limpian distinto) o el auto-slug
				// está deshabilitado.
				//
				// La excepción es el id de respaldo (seccion, seccion-N) que
				// core le da desde #267 a un encabezado sin letras latinas,
				// que antes no tenía id: sale sin {#id}, como antes, salvo
				// que algo del documento lo necesite (planMarkdownAnchors). GFM
				// no lee {#id} y lo mostraría en el título.
				if idm := headingIDPattern.FindStringSubmatch(elem.Content); idm != nil && idm[1] != "" {
					id = idm[1]
					always = elem.HeadingSource == "" || elem.HeadingAnchorDeclared ||
						!isMarkdownFallbackAnchor(id, renderer.DeriveAnchor(elem.HeadingSource))
					if always || declared[id] {
						anchor = fmt.Sprintf(" {#%s}", id)
					}
				}
			} else if m := markdownHeadingPattern.FindStringSubmatch(elem.Content); m != nil {
				text = m[1]
			}
			if m.headings != nil {
				*m.headings = append(*m.headings, markdownHeading{text: text, id: id, section: -1, key: markdownTOCSlug(text), always: always})
			}
			// level (issue #52): elem.Level + m.headingOffset hace que un
			// heading anidado siempre renderice un nivel por debajo de SU
			// propia sección, en vez de al mismo "##" que ella (el defecto
			// original de este issue). Re-clampear a 6 después de sumar:
			// buildHeadingElement (core/parser) ya clampeó elem.Level a 1..6
			// en tiempo de parseo, así que un Level 6 + offset 1 daría 7 "#"
			// sin este segundo clamp.
			level := elem.Level + m.headingOffset
			if level > 6 {
				level = 6
			}
			return fmt.Sprintf("%s %s%s\n\n", strings.Repeat("#", level), text, anchor)
		}
		return elem.Content + "\n"

	case *ast.PointsElement:
		if markdownTypedPoints(elem.Items) {
			return renderTypedMarkdownPoints(elem.Items, elem.ListType, 0)
		}
		return renderLegacyMarkdownPoints(elem.Items, elem.ListType, elem.Start, 0)

	case *ast.CodeElement:
		if elem.Filename != "" {
			// Nombre de archivo (code-filename-v1) visible en cualquier
			// visor de Markdown, como etiqueta sobre la fence.
			f := markdownCodeFence(elem.Content)
			return fmt.Sprintf("`%s`\n\n%s%s\n%s\n%s\n", elem.Filename, f, elem.Language, elem.Content, f)
		}
		f := markdownCodeFence(elem.Content)
		return fmt.Sprintf("%s%s\n%s\n%s\n", f, elem.Language, elem.Content, f)

	case *ast.ImageElement:
		dest := markdownBlockImageDestination(elem)
		if elem.Caption != "" {
			return fmt.Sprintf("![%s](%s)\n*%s*\n", elem.Alt, dest, elem.Caption)
		}
		return fmt.Sprintf("![%s](%s)\n", elem.Alt, dest)

	case *ast.MediaElement:
		return renderMediaElementMarkdown(elem, labels.ForLanguage(m.lang).Media)

	case *ast.TableElement:
		var md strings.Builder

		// Headers. escapeMarkdownInline (hallazgo de code-review sobre PR
		// #55, la misma clase de bug que renderMapElementMarkdown más abajo
		// en este archivo): un header/cell con "|" sin escapar desalinea la
		// tabla (columna de más, discrepancia con la fila "| --- |"), y un
		// salto de línea la parte en filas nuevas e inesperadas.
		if len(elem.Headers) > 0 {
			md.WriteString("|")
			for _, header := range elem.Headers {
				fmt.Fprintf(&md, " %s |", escapeMarkdownInline(header))
			}
			md.WriteString("\n|")
			for i := range elem.Headers {
				md.WriteString(" " + markdownDelimiterCell(elem.ColumnAlign, i) + " |")
			}
			md.WriteString("\n")
		}

		// Rows
		for _, row := range elem.Rows {
			md.WriteString("|")
			for _, cell := range row {
				fmt.Fprintf(&md, " %s |", escapeMarkdownInline(cell))
			}
			md.WriteString("\n")
		}

		if elem.Caption != "" {
			fmt.Fprintf(&md, "\n*%s*\n", escapeMarkdownInline(elem.Caption))
		}

		return md.String()

	case *ast.QuoteElement:
		return markdownQuoteLines(elem.Content)

	case *ast.ChecklistElement:
		return renderMarkdownChecklist(elem.Items, 0)

	case *ast.QuizElement:
		// Markdown no tiene interacción, así que el quiz sale RESUELTO: la
		// opción correcta marcada y la explicación visible. Un quiz que no se
		// puede responder tiene que al menos enseñar la respuesta — mismo
		// criterio que el HTML estático de core y que PPTX.
		//
		// El énfasis va en una ETIQUETA fija y nunca envolviendo el texto del
		// autor. `**%s**` sobre la pregunta rompía el markdown en cuanto la
		// pregunta traía el suyo: `¿Cuál usa **negrita**?` salía como
		// `**¿Cuál usa **negrita**?**`, que cualquier renderer lee como tres
		// tramos de énfasis mal cerrados. Lo mismo hacía `*%s*` con la
		// explicación. Una etiqueta es contenido nuestro, así que envolverla es
		// seguro; el texto del autor se copia tal cual.
		var md strings.Builder
		text := labels.ForLanguage(m.lang)
		if elem.Question != "" {
			fmt.Fprintf(&md, "**%s:** %s\n\n", text.Question, elem.Question)
		}
		for i, option := range elem.Options {
			marker := ""
			if i == elem.Answer {
				marker = " ✅"
			}
			fmt.Fprintf(&md, "%d. %s%s%s\n", i+1, option, quizPollResultSuffix(elem.Results, i), marker)
		}
		if label := text.ResponseCount(elem.Responses); label != "" {
			fmt.Fprintf(&md, "\n*%s*\n", label)
		}
		if elem.Answer >= 0 && elem.Answer < len(elem.Options) {
			fmt.Fprintf(&md, "\n**%s:** %s\n", text.Answer, elem.Options[elem.Answer])
		}
		if elem.Explanation != "" {
			fmt.Fprintf(&md, "\n**%s:** %s\n", text.Explanation, elem.Explanation)
		}
		return md.String()

	case *ast.PollElement:
		var md strings.Builder
		text := labels.ForLanguage(m.lang)
		if elem.Question != "" {
			fmt.Fprintf(&md, "**%s:** %s\n\n", text.Question, elem.Question)
		}
		for i, option := range elem.Options {
			fmt.Fprintf(&md, "%d. %s%s\n", i+1, option, quizPollResultSuffix(elem.Results, i))
		}
		if label := text.ResponseCount(elem.Responses); label != "" {
			fmt.Fprintf(&md, "\n*%s*\n", label)
		}
		return md.String()

	case *ast.MetricElement:
		var md strings.Builder
		if elem.Label != "" {
			fmt.Fprintf(&md, "**%s:** ", elem.Label)
		}
		md.WriteString(elem.Value)
		if elem.Delta != "" {
			fmt.Fprintf(&md, " (%s)", elem.Delta)
		}
		if elem.Caption != "" {
			fmt.Fprintf(&md, "\n\n%s", elem.Caption)
		}
		return md.String()

	case *ast.MermaidElement:
		f := markdownCodeFence(elem.Content)
		return fmt.Sprintf("%smermaid\n%s\n%s\n", f, elem.Content, f)

	case *ast.PlantUMLElement:
		// Same treatment as MermaidElement above: a ```plantuml fence.
		// GitLab and Kroki-backed renderers turn it into the real diagram;
		// renderers that don't still show the source, which beats losing it
		// (issue de cobertura descubierto en #38/#51 — antes caía al
		// default y desaparecía sin rastro).
		var md strings.Builder
		if elem.Title != "" {
			fmt.Fprintf(&md, "**%s**\n\n", elem.Title)
		}
		f := markdownCodeFence(elem.Content)
		fmt.Fprintf(&md, "%splantuml\n%s\n%s\n", f, elem.Content, f)
		return md.String()

	case *ast.MathElement:
		// Content ya es LaTeX crudo (core/ast/nodes.go). $$...$$ es la
		// convención de display math que GitHub, Pandoc y KaTeX/MathJax
		// entienden. Label/Number son el mecanismo de xref — si están
		// poblados, anteponen "Ecuación N" al caption igual que
		// ImageElement antepone "Figura N" (ver ese case arriba).
		var md strings.Builder
		fmt.Fprintf(&md, "$$\n%s\n$$\n", elem.Content)
		equation := labels.ForLanguage(m.lang).Equation
		switch {
		case elem.Label != "" && elem.Number > 0 && elem.Caption != "":
			fmt.Fprintf(&md, "*%s %d: %s*\n", equation, elem.Number, elem.Caption)
		case elem.Label != "" && elem.Number > 0:
			fmt.Fprintf(&md, "*%s %d*\n", equation, elem.Number)
		case elem.Caption != "":
			fmt.Fprintf(&md, "*%s*\n", elem.Caption)
		}
		return md.String()

	case *ast.CodeGroupElement:
		// Markdown no tiene tabs: emitir los N bloques secuencialmente
		// conserva todo el contenido (hoy se pierden los N, cae al
		// default). Mismo fallback de label que docx.go's renderCodeGroup:
		// Etiqueta declarada, lenguaje del código o etiqueta localizada.
		var md strings.Builder
		code := labels.ForLanguage(m.lang).Code
		for i, block := range elem.CodeBlocks {
			label := block.Label
			if label == "" {
				label = block.Language
			}
			if label == "" {
				label = fmt.Sprintf("%s %d", code, i+1)
			}
			fmt.Fprintf(&md, "**%s**\n\n", label)
			f := markdownCodeFence(block.Content)
			fmt.Fprintf(&md, "%s%s\n%s\n%s\n\n", f, block.Language, block.Content, f)
		}
		return md.String()

	case *ast.MapElement:
		return renderMapElementMarkdown(elem, labels.ForLanguage(m.lang))

	case *ast.ChartElement:
		// Represent chart as code block
		return fmt.Sprintf("```chart:%s\n[%s]\n```\n", elem.ChartType, labels.ForLanguage(m.lang).ChartPlaceholder)

	case *ast.DirectiveNode:
		// Una @directiva (@notes, @timer, …) es metadata de autoría de
		// slidelang: en un documento no hay vista de presentador donde
		// mostrarla, así que no se renderiza. Pero SÍ se avisa —y con el
		// nombre real y la línea—, a diferencia del default genérico que
		// decía "Unknown element type" (falso: el tipo se conoce
		// perfectamente) y no le daba al autor ninguna pista de qué pasó
		// con su contenido.
		m.logger.Warn("MARKDOWN: la directiva @%s (%s) no tiene efecto en un documento y se omite; usá un blockquote si querés que su contenido se vea",
			elem.Name, m.locate.where("línea", elem.GetPosition().Line))
		return ""

	case *ast.SpecialBlockElement:
		var md strings.Builder
		label := calloutTitle(m.lang, elem.BlockType)
		if label == "" {
			label = elem.BlockType
		}
		fmt.Fprintf(&md, "> **%s: %s**\n", strings.ToUpper(label), elem.Title)
		md.WriteString(markdownQuoteLines(elem.Content))
		return md.String()

	case *ast.GridElement:
		// No native grid equivalent in Markdown: each column is rendered as
		// its own section, separated by a divider (issue #56).
		var md strings.Builder
		if elem.Content != "" {
			md.WriteString(elem.Content + "\n\n")
		}
		for i, column := range elem.Columns {
			if i > 0 {
				md.WriteString("\n---\n\n")
			}
			// Columna cruda: su Content, sin cambios respecto a antes de
			// este bloque.
			md.WriteString(column.Content + "\n")
			// Columna tipada (issue #373, docs/portable-typed-columns.md):
			// Content viene vacío y el cuerpo real está en Elements. Se
			// renderiza cada elemento anidado con el MISMO dispatcher
			// (m.renderElement) que un elemento de sección, en orden,
			// después del Content (que no aporta nada para una columna
			// tipada, pero se deja primero por si algún día un AST
			// construido a mano mezcla ambos).
			for _, nested := range column.Elements {
				md.WriteString(m.renderElement(nested))
			}
		}
		return md.String()

	default:
		m.logger.Warn("MARKDOWN: Unknown element type: %T", element)
		return ""
	}
}

// renderMediaElementMarkdown degrades a MediaElement to a link (issue #36) —
// Markdown has no native <video>/<audio> equivalent, unlike doclang's HTML
// output (core/renderer's renderMediaElement, which this mirrors). Same
// security rule as core, with one difference: Source goes through
// renderer.ValidateURLScheme, NOT SanitizeURL. SanitizeURL layers
// EscapeHTMLAttribute on top of the scheme allowlist — correct for an HTML
// attribute, wrong here, since both the Markdown link target and its
// visible text are not HTML; that escaping only leaves literal `&amp;`
// entities in any URL with a query string. An empty source is reported
// distinctly from a source ValidateURLScheme blocked — an empty src is
// missing data, not a rejected dangerous scheme, and conflating the two
// would mislead the author into thinking something was blocked when
// nothing was ever provided.
func renderMediaElementMarkdown(elem *ast.MediaElement, text labels.MediaLabels) string {
	label := text.Type(elem.MediaType)
	icon := "🎬"
	if elem.MediaType == "audio" {
		icon = "🎵"
	}

	source := strings.TrimSpace(elem.Source)
	if source == "" {
		return fmt.Sprintf("*[%s]*\n", fmt.Sprintf(text.MissingSource, label))
	}
	safeSource := renderer.ValidateURLScheme(source)
	if safeSource == "" {
		return fmt.Sprintf("*[%s]*\n", fmt.Sprintf(text.BlockedSource, label))
	}
	out := fmt.Sprintf("[%s %s: %s](%s)\n", icon, label, safeSource, safeSource)
	if elem.Caption != "" {
		// Pie de la figura (media-figure-v1), igual que el de una imagen.
		out += fmt.Sprintf("*%s*\n", escapeMarkdownInline(elem.Caption))
	}
	return out
}

// newlineRun matches one or more consecutive line-break characters. Usado
// SOLO por normalizeMarkdownLine — a diferencia de un strings.Fields/Join
// (que colapsa CUALQUIER corrida de whitespace, incluyendo espacios
// consecutivos deliberados o un NBSP U+00A0), esto toca únicamente saltos de
// línea, dejando el resto del contenido de autor intacto (hallazgo de
// code-review sobre PR #55: strings.Fields mutaba más de lo que el nombre
// de la función prometía).
var newlineRun = regexp.MustCompile(`[\r\n]+`)

// normalizeMarkdownLine colapsa cualquier corrida de saltos de línea a un
// solo espacio, para valores de autor que van interpolados en una sola
// línea de Markdown (no en una tabla) — sin esto, un Title/MapType con un
// "\n\n# Heading" incrustado podría partir la línea e inyectar estructura
// Markdown inesperada.
func normalizeMarkdownLine(s string) string {
	return newlineRun.ReplaceAllString(s, " ")
}

// mdInlineEscaper escapa los metacaracteres de Markdown que romperían la
// sintaxis alrededor de donde se interpola un valor de autor: \, *, _, `,
// [, ] (emphasis/link/code-span) y | (estructura de tabla). Un solo
// strings.Replacer —sustitución SIMULTÁNEA de una sola pasada sobre el
// string original, no llamadas encadenadas a ReplaceAll— para que un "\"
// del contenido de entrada nunca vuelva a matchear la regla de "\" que la
// sustitución de OTRO carácter (p. ej. "|" → "\|") acaba de introducir; ese
// es justo el riesgo de doble-escapado que un orden manual de ReplaceAll
// tendría que evitar a mano.
var mdInlineEscaper = strings.NewReplacer(
	`\`, `\\`,
	"*", `\*`,
	"_", `\_`,
	"`", "\\`",
	"[", `\[`,
	"]", `\]`,
	"|", `\|`,
)

// escapeMarkdownInline escapa metacaracteres de Markdown Y normaliza saltos
// de línea, para valores de autor interpolados dentro de sintaxis Markdown
// que ya existe alrededor (una celda de tabla, o el wrapper *[...]* de
// renderMapElementMarkdown) — hallazgo de code-review sobre PR #55: sin
// esto, "|" desalinea una tabla (columna de más o menos), "]"/"*" cierran el
// wrapper de énfasis/corchetes antes de tiempo, y un salto de línea parte la
// fila/línea donde se interpola el valor.
func escapeMarkdownInline(s string) string {
	return normalizeMarkdownLine(mdInlineEscaper.Replace(s))
}

// yamlScalarEscaper escapa backslash, comilla doble, y salto de línea/
// retorno de carro dentro de una cadena YAML entre comillas dobles.
// Backslash y comilla son la pareja obligatoria de ese estilo (a
// diferencia del estilo sin comillas, donde ":", "#", "[", "]", etc. son
// significativos); \n/\r hacen falta aparte porque una cadena entre
// comillas dobles SÍ tolera un salto de línea literal sin escapar — pero
// el plegado de YAML (folding) lo convierte en un espacio al re-parsear,
// no lo preserva. Sin este par, `text.center: "línea uno\nlínea dos"`
// (con un salto de línea real, no las dos letras "\n") volvía como
// "línea uno línea dos" en el round-trip de Markdown (hallazgo de code
// review sobre issue #117 — cubre cualquier valor multilínea de
// header:/footer:, no solo text.center).
var yamlScalarEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)

// yamlQuotedScalar envuelve s en comillas dobles YAML, para interpolarlo
// como valor de un campo de frontmatter sin depender de que el valor no
// contenga metacaracteres YAML (":", "#", "[", "]", ...). Usado para `lang:`
// (issue #62/#63 code review): a diferencia de title/author/date, `lang`
// puede llegar aquí sin haber pasado por a11y.IsValidLangTag —
// FrontMatterParser solo emite un diagnóstico de advertencia en un tag mal
// formado, no lo descarta — así que un valor como `es: mx` habría partido
// la línea de frontmatter en dos claves YAML en vez de una.
func yamlQuotedScalar(s string) string {
	return `"` + yamlScalarEscaper.Replace(s) + `"`
}

// writeHeaderFooterYAML re-serializa header:/footer:/layout_defaults:
// (issue #117) de vuelta a YAML para el round-trip de Markdown. Las llaves
// emitidas espejan exactamente las que core/parser/frontmatter.go espera
// leer de vuelta (rawHeaderConfig/rawFooterConfig/rawPageNumbersConfig/
// rawLogoConfig/rawBorderConfig), para que un `doclang build --format
// markdown` seguido de un re-parseo del .md resultante reproduzca la misma
// config — no una degradación con pérdida como el resto de esta función
// (ver renderMapElementMarkdown más abajo, que si degrada a propósito
// porque Markdown no tiene equivalente real de un mapa interactivo; acá sí
// lo tiene, así que no hay razón para perder nada).
func writeHeaderFooterYAML(md *strings.Builder, hf *ast.HeaderFooterConfig) {
	if hf.Header != nil {
		md.WriteString("header:\n")
		writeHeaderConfigYAML(md, hf.Header, "  ")
	}
	if hf.Footer != nil {
		md.WriteString("footer:\n")
		writeFooterConfigYAML(md, hf.Footer, "  ")
	}
	if len(hf.LayoutDefaults) > 0 {
		md.WriteString("layout_defaults:\n")
		names := make([]string, 0, len(hf.LayoutDefaults))
		for name := range hf.LayoutDefaults {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			layout := hf.LayoutDefaults[name]
			fmt.Fprintf(md, "  %s:\n", yamlQuotedScalar(name))
			if layout.Header != nil {
				md.WriteString("    header:\n")
				writeHeaderConfigYAML(md, layout.Header, "      ")
			}
			if layout.Footer != nil {
				md.WriteString("    footer:\n")
				writeFooterConfigYAML(md, layout.Footer, "      ")
			}
		}
	}
}

// writeWatermarkYAML re-serializa watermark: (issue #179) de vuelta a
// YAML para el round-trip de Markdown, mismo criterio de fidelidad que
// writeHeaderFooterYAML: las llaves emitidas espejan exactamente las que
// core/parser/frontmatter.go's rawWatermark espera leer de vuelta.
func writeWatermarkYAML(md *strings.Builder, w *ast.WatermarkConfig) {
	md.WriteString("watermark:\n")
	fmt.Fprintf(md, "  enabled: %t\n", w.Enabled)
	if w.Text != "" {
		fmt.Fprintf(md, "  text: %s\n", yamlQuotedScalar(w.Text))
	}
	if w.Color != "" {
		fmt.Fprintf(md, "  color: %s\n", yamlQuotedScalar(w.Color))
	}
	if w.Opacity != nil {
		fmt.Fprintf(md, "  opacity: %v\n", *w.Opacity)
	}
	if w.Rotation != nil {
		fmt.Fprintf(md, "  rotation: %v\n", *w.Rotation)
	}
	if w.FontSize != "" {
		fmt.Fprintf(md, "  font_size: %s\n", yamlQuotedScalar(w.FontSize))
	}
	if w.Repeat != nil {
		fmt.Fprintf(md, "  repeat: %t\n", *w.Repeat)
	}
}

func writeHeaderConfigYAML(md *strings.Builder, h *ast.HeaderConfig, indent string) {
	fmt.Fprintf(md, "%senabled: %t\n", indent, h.Enabled)
	if h.Height != "" {
		fmt.Fprintf(md, "%sheight: %s\n", indent, yamlQuotedScalar(h.Height))
	}
	if h.Background != "" {
		fmt.Fprintf(md, "%sbackground: %s\n", indent, yamlQuotedScalar(h.Background))
	}
	writeHeaderFooterTextYAML(md, h.Text, indent)
	if h.Logo != nil {
		fmt.Fprintf(md, "%slogo:\n", indent)
		inner := indent + "  "
		if h.Logo.Source != "" {
			fmt.Fprintf(md, "%ssource: %s\n", inner, yamlQuotedScalar(h.Logo.Source))
		}
		if h.Logo.Alt != "" {
			fmt.Fprintf(md, "%salt: %s\n", inner, yamlQuotedScalar(h.Logo.Alt))
		}
		if h.Logo.Height != "" {
			fmt.Fprintf(md, "%sheight: %s\n", inner, yamlQuotedScalar(h.Logo.Height))
		}
		if h.Logo.Position != "" {
			fmt.Fprintf(md, "%sposition: %s\n", inner, yamlQuotedScalar(h.Logo.Position))
		}
	}
	writeBorderConfigYAML(md, h.Border, indent)
}

func writeFooterConfigYAML(md *strings.Builder, f *ast.FooterConfig, indent string) {
	fmt.Fprintf(md, "%senabled: %t\n", indent, f.Enabled)
	if f.Height != "" {
		fmt.Fprintf(md, "%sheight: %s\n", indent, yamlQuotedScalar(f.Height))
	}
	if f.Background != "" {
		fmt.Fprintf(md, "%sbackground: %s\n", indent, yamlQuotedScalar(f.Background))
	}
	writeHeaderFooterTextYAML(md, f.Text, indent)
	if f.PageNumbers != nil {
		fmt.Fprintf(md, "%spage_numbers:\n", indent)
		inner := indent + "  "
		fmt.Fprintf(md, "%senabled: %t\n", inner, f.PageNumbers.Enabled)
		if f.PageNumbers.Format != "" {
			fmt.Fprintf(md, "%sformat: %s\n", inner, yamlQuotedScalar(f.PageNumbers.Format))
		}
		if f.PageNumbers.Position != "" {
			fmt.Fprintf(md, "%sposition: %s\n", inner, yamlQuotedScalar(f.PageNumbers.Position))
		}
		if f.PageNumbers.ExcludeTitleSlides {
			fmt.Fprintf(md, "%sexclude_title_slides: true\n", inner)
		}
		if f.PageNumbers.ExcludeClosingSlides {
			fmt.Fprintf(md, "%sexclude_closing_slides: true\n", inner)
		}
		if f.PageNumbers.StartFrom != 0 {
			fmt.Fprintf(md, "%sstart_from: %d\n", inner, f.PageNumbers.StartFrom)
		}
		if f.PageNumbers.Style != "" {
			fmt.Fprintf(md, "%sstyle: %s\n", inner, yamlQuotedScalar(f.PageNumbers.Style))
		}
	}
	writeBorderConfigYAML(md, f.Border, indent)
}

func writeHeaderFooterTextYAML(md *strings.Builder, text *ast.HeaderFooterText, indent string) {
	if text == nil {
		return
	}
	fmt.Fprintf(md, "%stext:\n", indent)
	inner := indent + "  "
	if text.Left != "" {
		fmt.Fprintf(md, "%sleft: %s\n", inner, yamlQuotedScalar(text.Left))
	}
	if text.Center != "" {
		fmt.Fprintf(md, "%scenter: %s\n", inner, yamlQuotedScalar(text.Center))
	}
	if text.Right != "" {
		fmt.Fprintf(md, "%sright: %s\n", inner, yamlQuotedScalar(text.Right))
	}
}

func writeBorderConfigYAML(md *strings.Builder, border *ast.BorderConfig, indent string) {
	if border == nil {
		return
	}
	fmt.Fprintf(md, "%sborder:\n", indent)
	inner := indent + "  "
	fmt.Fprintf(md, "%senabled: %t\n", inner, border.Enabled)
	if border.Color != "" {
		fmt.Fprintf(md, "%scolor: %s\n", inner, yamlQuotedScalar(border.Color))
	}
	if border.Width != "" {
		fmt.Fprintf(md, "%swidth: %s\n", inner, yamlQuotedScalar(border.Width))
	}
	if border.Style != "" {
		fmt.Fprintf(md, "%sstyle: %s\n", inner, yamlQuotedScalar(border.Style))
	}
	if border.Position != "" {
		fmt.Fprintf(md, "%sposition: %s\n", inner, yamlQuotedScalar(border.Position))
	}
}

// renderMapElementMarkdown degrades a MapElement to its data (issue #38/#51
// coverage gap) — an interactive map has no Markdown equivalent, but its
// markers ARE expressable and are what the author actually wrote; losing
// them entirely (the previous default: behavior) is worse than degrading to
// a table, same rationale as renderMediaElementMarkdown above.
func renderMapElementMarkdown(elem *ast.MapElement, text labels.Labels) string {
	var md strings.Builder
	// escapeMarkdownInline (no solo normalizeMarkdownLine): Title/MapType
	// se interpolan dentro del wrapper *[mapa: ... — ...]* — sin escapar
	// "]"/"*" un valor como `Zona ]* **PRECIO OCULTO**` cerraría ese
	// wrapper antes de tiempo e inyectaría texto en negrita fuera de él
	// (hallazgo de code-review sobre PR #55).
	mapType := escapeMarkdownInline(elem.MapType)
	if elem.Title != "" {
		fmt.Fprintf(&md, "*[%s: %s — %s]*\n", text.Map, mapType, escapeMarkdownInline(elem.Title))
	} else {
		fmt.Fprintf(&md, "*[%s: %s]*\n", text.Map, mapType)
	}

	if len(elem.Markers) == 0 {
		return md.String()
	}

	fmt.Fprintf(&md, "\n| %s | Lat | Lng | %s |\n", text.MapMarker, text.MapValue)
	md.WriteString("| --- | --- | --- | --- |\n")
	for _, marker := range elem.Markers {
		fmt.Fprintf(&md, "| %s | %g | %g | %g |\n", escapeMarkdownInline(marker.Label), marker.Lat, marker.Lng, marker.Value)
	}
	return md.String()
}

// markdownDelimiterCell escribe la celda de la fila delimitadora con la
// alineación que declaró la tabla de origen (ColumnAlign), para que un
// round trip Markdown → Markdown no la pierda.
func markdownDelimiterCell(align []string, i int) string {
	if i >= len(align) {
		return "---"
	}
	switch align[i] {
	case "left":
		return ":---"
	case "center":
		return ":---:"
	case "right":
		return "---:"
	default:
		return "---"
	}
}

// markdownElementImages aplica MarkdownImageDestinations a la salida de un
// elemento que lleva prosa; un bloque de código, diagrama o ecuación se
// escribe tal cual.
func markdownElementImages(element ast.Element, out string) string {
	switch element.(type) {
	case *ast.CodeElement, *ast.CodeGroupElement, *ast.MermaidElement, *ast.PlantUMLElement, *ast.MathElement:
		return out
	}
	return MarkdownImageDestinations(out)
}

// markdownEscapeLiteralDelimiters escribe con barra los delimitadores que el
// HTML de un encabezado muestra como texto, para que el Markdown diga lo
// mismo: un `*` siempre (uno solo puede abrir una cursiva), y un `=` o un `~`
// solo pegado a otro igual (`==` y `~~` son los delimitadores; uno suelto
// nunca abre). No toca el interior de una etiqueta. A diferencia del PPTX,
// también escapa dentro de un <code>: el encabezado de este Markdown aplana
// el código a texto, sin backticks. Es la regla de escapes de core
// (escapeInlineDelimiters en core/renderer/sanitizer.go) al revés.
func markdownEscapeLiteralDelimiters(html string) string {
	if !strings.ContainsAny(html, "*=~") {
		return html
	}
	var b strings.Builder
	inTag := false
	for i := 0; i < len(html); i++ {
		c := html[i]
		switch {
		case inTag:
			if c == '>' {
				inTag = false
			}
		case c == '<':
			inTag = true
		case c == '*' || (c == '=' || c == '~') && (i > 0 && html[i-1] == c || i+1 < len(html) && html[i+1] == c):
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

// markdownCodeFence es la cerca con la que el Markdown escribe content como
// bloque de código: tres backticks, o uno más que la línea de solo backticks
// más larga de content, para que ninguna la cierre (CommonMark, y la regla de
// cercas de core). Antes era siempre ```, y un bloque que guardaba una línea
// ``` (el contenido de una cerca ````markdown) cerraba ahí en cualquier visor.
// Si doclang, al releerlo, cerraría esa cerca antes (el cierre corto de una
// ``` suelta del contenido, ver columnFenceEnd), va de tildes con la misma
// regla, como fence.For en el fmt de core; si las dos se releen mal, de
// backticks, que es lo correcto para CommonMark.
func markdownCodeFence(content string) string {
	lines := strings.Split(content, "\n")
	try := func(c byte) (string, bool) {
		n := 3
		for _, line := range lines {
			if t := strings.TrimSpace(line); len(t) >= n && strings.Trim(t, string(c)) == "" {
				n = len(t) + 1
			}
		}
		f := strings.Repeat(string(c), n)
		all := append(append([]string{f}, lines...), f)
		return f, columnFenceEnd(all, 0, c, n) == len(all)-1
	}
	// Como fence.For: con una ``` exacta y después una línea que corta una
	// lámina o abre una sección, de tildes si se puede (columnOpenCut).
	risky, exact := false, false
	for _, line := range lines {
		t := strings.TrimSpace(line)
		h := len(t) - len(strings.TrimLeft(t, "#"))
		exact = exact || t == "```"
		risky = risky || exact && (t == "---" || h > 0 && h <= 6 && h < len(t) && t[h] == ' ')
	}
	f, ok := try('`')
	if !ok || risky {
		if t, ok := try('~'); ok {
			return t
		}
	}
	return f
}
