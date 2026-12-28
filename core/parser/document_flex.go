// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
	"go.ziradocs.com/core/v2/internal/lineend"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer"
	"go.ziradocs.com/core/v2/util"
)

// DocumentFlexParser parsea documentos Markdown puros con jerarquía correcta
// Diferencia clave con FlexParser: `##` y `###` NO crean nuevos slides,
// sino que se convierten en elementos <h2> y <h3> dentro del slide actual
type DocumentFlexParser struct {
	nestedListTypes bool
	listStart       bool
	mathSource      bool
	input           string
	originalInput   string // Input original antes de normalización
	lines           []string
	currentLine     int
	diagnostics     []diagnostics.Diagnostic
	logger          util.Logger
	registry        *elements.Registry
	hasTitleBlock   bool
	normalized      bool // Indica si el contenido fue normalizado
	// mathIndex lo comparten las secciones: dónde cierra cada fórmula
	// (elements.MathIndex).
	mathIndex *elements.MathIndex
	// fenceIndex lo comparten igual: dónde cierra cada cerca de código
	// (internal/fence). Sin él cada elemento armaría el suyo.
	fenceIndex *fence.Index
	// commentIndex, igual: dónde se cierra cada comentario HTML.
	commentIndex *htmlcomment.Index
	// ruleLines, igual (ver elements.ParseContext.RuleLines).
	ruleLines map[int]bool

	// underlined es el título subrayado con === que abre la sección siguiente:
	// ya se leyó, al terminar el cuerpo de la anterior.
	underlined *ast.TextElement

	// lineOffset son las líneas del archivo que preceden a lines[0]. Ver
	// strictBody.lineOffset (strict.go) para la explicación completa (#245).
	lineOffset int
	// lineOffsetExplicit marca que lineOffset vino de un caller explícito
	// (newDocumentFlexParserAt) y no debe pisarse con lo que
	// parseFrontMatter derive de su propio recorte — el explícito, que se
	// computa sobre el contenido ORIGINAL, siempre gana (issue #245, ver
	// TestDocumentParsers_ExplicitOffsetWinsOverOwnStrip).
	lineOffsetExplicit bool

	// positionSource, si no es nil, es el texto de antes de normalizar: al
	// terminar, Parse lleva las posiciones del AST y de los diagnósticos de
	// las líneas que leyó a las de ese texto (ver normalized_lines.go).
	positionSource *string
}

// position traduce un índice 0-based dentro de p.lines a una posición
// 1-based relativa al ARCHIVO completo (#245; ver position_offset_guard_test.go).
func (p *DocumentFlexParser) position(lineIndex int) diagnostics.Position {
	return diagnostics.NewPosition(p.lineOffset+lineIndex+1, 1)
}

// parseContext construye el elements.ParseContext para esta posición del
// cuerpo, hilando lineOffset.
func (p *DocumentFlexParser) parseContext() *elements.ParseContext {
	return &elements.ParseContext{
		Mode:            "flex",
		NestedListTypes: p.nestedListTypes,
		ListStart:       p.listStart,
		MathSource:      p.mathSource,
		CurrentLine:     p.currentLine,
		Logger:          p.logger,
		Lines:           p.lines,
		LineOffset:      p.lineOffset,
		// Un `#`/`##` pegado a un párrafo abre sección/subsección en vez de
		// quedar como texto (CommonMark: un encabezado ATX interrumpe un
		// párrafo).
		DocumentHeadings:    true,
		FootnoteDefinitions: true,
		DocumentMarkdown:    true,
		MathIndex:           p.mathIndex,
		FenceIndex:          p.fenceIndex,
		CommentIndex:        p.commentIndex,
		RuleLines:           p.ruleLines,
	}
}

// NewDocumentFlexParser crea un nuevo parser para documentos. Los finales de
// línea se leen como LF (lineend.ToLF, ver Parser.ParseDocument).
func NewDocumentFlexParser(input string, log util.Logger) *DocumentFlexParser {
	input = lineend.ToLF(input)
	lines := strings.Split(input, "\n")
	return &DocumentFlexParser{
		input:         input,
		originalInput: input,
		lines:         lines,
		currentLine:   0,
		diagnostics:   make([]diagnostics.Diagnostic, 0),
		logger:        log,
		registry:      elements.GetDefaultRegistry(),
		mathIndex:     elements.NewMathIndex(),
		fenceIndex:    fence.NewIndex(),
		commentIndex:  &htmlcomment.Index{},
		hasTitleBlock: false,
		normalized:    false,
	}
}

// newDocumentFlexParserAt construye un DocumentFlexParser cuyo lines[0] es
// la línea lineOffset+1 del archivo — el hermano no exportado que
// Parser.ParseDocument usa para pasarle el cuerpo (frontmatter ya separado
// del contenido ORIGINAL) sin que las posiciones resultantes vuelvan a
// contar desde 1 (#245). NewDocumentFlexParser es el caso lineOffset=0 y
// sigue siendo API pública de core (ver core/doc.go): conserva su firma y
// comportamiento, incluido derivar su propio offset de lo que su
// parseFrontMatter recorte si se lo llama con un documento completo.
func newDocumentFlexParserAt(input string, lineOffset int, log util.Logger) *DocumentFlexParser {
	p := NewDocumentFlexParser(input, log)
	p.lineOffset = lineOffset
	p.lineOffsetExplicit = true
	return p
}

// NewDocumentFlexParserWithNormalization crea un parser y aplica normalización AI
func NewDocumentFlexParserWithNormalization(input string, log util.Logger) *DocumentFlexParser {
	// El offset se lee del input ORIGINAL, antes de normalizar — espejo de
	// Parser.ParseDocument. No hace falta que el offset sobreviva idéntico a
	// la normalización para que esto sea CORRECTO: se pasa como offset
	// EXPLÍCITO (newDocumentFlexParserAt, lineOffsetExplicit=true), que le
	// gana a lo que el parser derivaría de su propio recorte del frontmatter
	// ya normalizado — ver TestDocumentParsers_ExplicitOffsetWinsOverOwnStrip.
	// Leerlo acá en vez de dejar que el parser lo derive es, hoy, además
	// gratis: la normalización de cuerpo (normalize.ProcessWithDetection)
	// filtra toda regla "frontmatter" (ver factory.go), así que el largo del
	// frontmatter es el mismo en los dos lados y evita reparsearlo dos veces
	// (#245).
	input = normalizeDocumentStart(lineend.ToLF(input)) // ver Parser.ParseDocument
	original := input
	_, bodyOffset := peekDocument(input)

	// Detectar si el contenido parece ser generado por IA
	detector := normalizer.NewDetector()
	detectionResult := detector.Detect(input)

	// Logging de detección
	if detectionResult.Detected {
		log.Info("NORMALIZE", "🔍 Detectado contenido AI (score: %.2f, %d patrones)",
			detectionResult.Score, len(detectionResult.Patterns))

		// Detalles de los patrones solo en modo debug
		for i, pattern := range detectionResult.Patterns {
			log.Debug("NORMALIZE", "  [%d] %s (confianza: %.2f, línea: %d): %s",
				i+1, pattern.Type, pattern.Confidence, pattern.Line, pattern.Description)
		}
	}

	// Normalizar el contenido usando la API del factory
	processedContent, report := normalizeDocument(input, bodyOffset, detectionResult, log)

	wasModified := false
	if report.WasModified {
		wasModified = true
		input = processedContent // Usar el contenido normalizado

		// Información de normalización
		rulesApplied := len(report.GetTransformationsApplied())
		changeBytes := len(processedContent) - len(input)
		log.Info("NORMALIZE", "Normalización aplicada → %d reglas, %+d bytes", rulesApplied, changeBytes)

		// Detalles de las reglas aplicadas solo en modo debug
		for i, rule := range report.GetTransformationsApplied() {
			log.Debug("NORMALIZE", "  [%d] %s", i+1, rule)
		}
	}

	// Crear el parser con el contenido normalizado
	parser := newDocumentFlexParserAt(input, bodyOffset, log)
	parser.normalized = wasModified
	if wasModified {
		parser.positionSource = &original
	}

	return parser
}

// Parse parsea el input y retorna el AST y diagnósticos
func (p *DocumentFlexParser) Parse() (*ast.AST, []diagnostics.Diagnostic) {
	pos := diagnostics.NewPosition(1, 1)
	astNode := ast.NewAST(pos)

	// Parse front matter if present
	if p.currentLine < len(p.lines) && strings.TrimSpace(p.lines[p.currentLine]) == "---" {
		p.parseFrontMatter(astNode)
		p.nestedListTypes = sourceNestedListTypes(astNode.FrontMatter)
		p.listStart = ast.SourceDeclaresCapability(astNode.FrontMatter, ast.ListStartCapability)
		p.mathSource = ast.SourceDeclaresCapability(astNode.FrontMatter, ast.MathSourceCapability)
	}
	p.takeRules()
	body := p.lines

	// Parse document sections (content blocks in AST terms)
	for p.currentLine < len(p.lines) || p.underlined != nil {
		block := p.parseSection()
		if block != nil {
			astNode.ContentBlocks = append(astNode.ContentBlocks, *block)
		}
	}

	// Sin ningún `#`, la sección inicial sin encabezado es la única y hace
	// de bloque "title" (con Heading vacío). Es la misma regla que el parser
	// strict aplica a un `SECTION ""` (ver appendTopLevelSection): el primer
	// bloque es el "title" salvo que sea una sección sin encabezado seguida
	// de una con título. Así un archivo con solo `##` sobrevive flex→strict→
	// flex sin cambiar de forma.
	if !p.hasTitleBlock && len(astNode.ContentBlocks) == 1 {
		astNode.ContentBlocks[0].BlockType = "title"
	}

	if p.positionSource != nil {
		restoreNormalizedPositions(astNode, p.diagnostics, *p.positionSource, seenLines(*p.positionSource, p.lineOffset, body))
	}

	assignDocumentAnchors(astNode)
	p.diagnostics = append(p.diagnostics, padShortTableRows(astNode)...)
	return astNode, p.diagnostics
}

// takeRules deja en "---" las rayas que el normalizador marcó y guarda cuáles son.
func (p *DocumentFlexParser) takeRules() {
	if p.positionSource == nil {
		return // sin normalizar
	}
	p.ruleLines = map[int]bool{}
	for i, line := range p.lines {
		if line == elements.RuleSeparator {
			p.lines[i], p.ruleLines[i] = "---", true
		}
	}
}

// parseFrontMatter parsea el front matter YAML usando FrontMatterParser
func (p *DocumentFlexParser) parseFrontMatter(astNode *ast.AST) {
	if p.currentLine >= len(p.lines) {
		return
	}

	lines, fmDiagnostics, stripped := parseDocumentFrontMatter(p.input, astNode)
	p.diagnostics = append(p.diagnostics, fmDiagnostics...)
	p.lines = lines
	p.currentLine = 0
	// El offset explícito (construido sobre el contenido ORIGINAL por quien
	// llamó al constructor ...At) le gana a lo que este recorte propio
	// derive — ver el doc de lineOffsetExplicit (#245).
	if !p.lineOffsetExplicit {
		p.lineOffset = stripped
	}
}

// parseDocumentFrontMatter parsea el frontmatter de input, lo cuelga de
// astNode y devuelve las líneas del CUERPO (ya sin frontmatter), sus
// diagnósticos, y cuántas líneas del archivo ocupaba el frontmatter
// recortado (bodyLineOffset(frontMatter), 0 si no había frontmatter válido).
// Compartida por los dos dialectos documentales para que ambos traten el
// frontmatter idéntico: mismas validaciones (FRONT009, FRONT002…) y, sobre todo,
// mismo re-encuadre de las líneas — el tercer valor es lo que cada parser
// suma al construir cada Position, para que las posiciones del CUERPO
// cuenten desde el ARCHIVO y no desde este recorte (#245).
func parseDocumentFrontMatter(input string, astNode *ast.AST) ([]string, []diagnostics.Diagnostic, int) {
	// Use the proper FrontMatterParser to parse all YAML fields including Theme
	fmParser := &FrontMatterParser{}
	frontMatter, remainingContent, fmDiagnostics := fmParser.Parse(input)

	// Set the parsed frontmatter in the AST
	astNode.FrontMatter = frontMatter

	return strings.Split(remainingContent, "\n"), fmDiagnostics, bodyLineOffset(frontMatter)
}

// parseSection parsea una sección del documento (equivalente a un "slide" en el AST)
// SOLO `#`, o un título subrayado con ===, crea nuevas secciones. `##` y `###`
// son subsecciones dentro de la sección.
func (p *DocumentFlexParser) parseSection() *ast.ContentBlock {
	if title := p.underlined; title != nil {
		p.underlined = nil
		return p.parseTitledSection(title.Position, title.Content)
	}

	// Skip empty lines
	for p.currentLine < len(p.lines) && strings.TrimSpace(p.lines[p.currentLine]) == "" {
		p.currentLine++
	}

	if p.currentLine >= len(p.lines) {
		return nil
	}

	line := strings.TrimSpace(p.lines[p.currentLine])
	pos := p.position(p.currentLine)

	// SOLO `#` crea una nueva sección (content block en el AST). Lo que
	// aparece ANTES del primer `#` —o el archivo entero, si no tiene
	// ninguno— no se descarta: forma una sección inicial SIN encabezado.
	// Antes ese contenido se saltaba línea por línea en silencio (un
	// Markdown común con solo `##`, o con un aviso antes del H1, perdía
	// texto). Esto solo puede pasar al inicio: una vez abierta una sección,
	// parseSectionContent consume todo hasta el siguiente `#`.
	if !strings.HasPrefix(line, "# ") {
		block := ast.NewContentBlock(pos, "content")
		p.parseLeadingContent(block)
		if len(block.Elements) > 0 {
			return block
		}
		return nil
	}

	p.currentLine++
	return p.parseTitledSection(pos, strings.TrimSpace(line[2:]))
}

// parseTitledSection arma la sección que abre un título de nivel 1, `# título`
// o subrayado con ===, con el cuerpo que empieza en la línea actual.
func (p *DocumentFlexParser) parseTitledSection(pos diagnostics.Position, blockTitle string) *ast.ContentBlock {
	// Primer H1 se marca como title, los demás como content
	blockType := "content"
	if !p.hasTitleBlock {
		blockType = "title"
		p.hasTitleBlock = true
	}

	block := ast.NewContentBlock(pos, blockType)

	// Set the title
	if blockTitle != "" {
		if blockType == "title" {
			block.Heading = blockTitle
		} else {
			block.Title = blockTitle
		}
	}

	// Parse section content
	// TODO: `##` y `###` se convierten en elementos dentro del bloque
	p.parseSectionContent(block)

	// Un `#` con texto abre una sección que se conserva aunque no tenga
	// elementos, en cualquier posición: igual que un `SECTION` declarado en
	// strict. Un `#` sin texto nunca llega acá (tras TrimSpace no empieza
	// con "# "), así que sigue siendo lo que era: una línea de texto.
	return block
}

// parseLeadingContent parsea la sección inicial sin encabezado (ver
// parseSection): el mismo cuerpo que parseSectionContent. Si el preámbulo
// solo trae líneas que no producen elementos (p. ej. `---`), el `#` que
// sigue abre su propia sección, no cae dentro de esta.
func (p *DocumentFlexParser) parseLeadingContent(block *ast.ContentBlock) {
	p.parseSectionBody(block)
}

// parseSectionContent parsea el contenido de una sección
// Aquí `##` y `###` se convierten en TextElements con HTML
func (p *DocumentFlexParser) parseSectionContent(block *ast.ContentBlock) {
	p.parseSectionBody(block)
}

// parseSectionBody es el cuerpo compartido de parseSectionContent y
// parseLeadingContent: corta en el siguiente `#`, tenga o no elementos la
// sección. Antes, si la sección seguía vacía, el `#` siguiente no la cerraba
// y caía al registro como párrafo (`# A` + `# B` dejaba "# B" como texto de
// A). Qué pasa después con una sección que se queda vacía lo decide
// parseSection, no este bucle.
func (p *DocumentFlexParser) parseSectionBody(block *ast.ContentBlock) {
	ctx := p.parseContext()

	for p.currentLine < len(p.lines) {
		if p.currentLine >= len(p.lines) {
			break
		}

		line := p.lines[p.currentLine]
		trimmed := strings.TrimSpace(line)

		// Stop at next section (only `#`, not `##` or `###`)
		// Check: starts with "# " but NOT with "## " (to exclude ##, ###, etc.)
		if strings.HasPrefix(trimmed, "# ") && !strings.HasPrefix(trimmed, "## ") {
			break
		}

		// Handle horizontal rules (---)
		// In documents, --- should be IGNORED (they're section separators)
		// They don't need to be rendered as <hr> elements
		if trimmed == "---" {
			p.currentLine++
			continue
		}

		// Skip empty lines
		if trimmed == "" {
			p.currentLine++
			continue
		}

		// Update context
		ctx.CurrentLine = p.currentLine

		// Check for subsection headers FIRST (before registry). Una cerca de
		// código no llega acá: CodeParser la consume entera, de la apertura
		// al cierre. Las líneas que consume un elemento son suyas: antes se
		// contaban las que empiezan con ``` en todo lo consumido, y una
		// fórmula con un número impar de esas líneas ($$, <<math>>, ~~~math)
		// dejaba la cuenta abierta: el ## siguiente se descartaba (FLEX001) y
		// el ### salía como texto.
		if p.isSubsectionHeader(trimmed) {
			element := p.parseSubsectionHeader(trimmed)
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
			p.currentLine++
			continue
		}

		// Try to parse element using registry
		// This handles code blocks, text, tables, etc.
		// El error de un elemento se ancla en la línea donde abre, no en la que
		// queda después de consumirlo.
		startLine := p.currentLine
		result := p.registry.Parse(ctx, p.currentLine)
		if result.Element != nil && result.ConsumedLines <= 0 {
			// Mismo guard que en FlexParser: un elemento sin líneas
			// consumidas no avanza el bucle y la CLI se cuelga. El error y los
			// diagnósticos del parser salen igual, como en FlexParser: el
			// guard descarta el elemento, no lo que el parser dijo de él.
			p.addError(zeroConsumptionMessage(result.Element, trimmed))
			p.addElementResultDiagnostics(ctx, result, startLine)
			p.currentLine++
			continue
		}
		if result.HeadingLevel > 0 {
			title := result.Element.(*ast.TextElement)
			p.currentLine += result.ConsumedLines
			if result.HeadingLevel == 1 {
				p.underlined = title
				break
			}
			block.Elements = append(block.Elements, elements.BuildHeadingElement(title.Content, 2, title.Position, ""))
			continue
		}
		if result.Element != nil {
			block.Elements = append(block.Elements, result.Elements()...)
			p.currentLine += result.ConsumedLines
			p.addElementResultDiagnostics(ctx, result, startLine)
			continue
		} else if result.ConsumedLines > 0 {
			p.currentLine += result.ConsumedLines
			p.addElementResultDiagnostics(ctx, result, startLine)
			continue
		}

		// Failsafe: advance at least one line if nothing was parsed.
		// issue #192: antes esto avanzaba sin emitir nada — a diferencia de
		// flex.go, acá las dos ramas exitosas hacen `continue`, así que este
		// camino ni siquiera miraba result.Error/result.Diagnostics: era el
		// más silencioso de los dos failsafes. p.currentLine todavía apunta
		// a la línea culpable en este punto (el warning se ancla ANTES del
		// ++, a diferencia de flex.go donde había que capturar el índice).
		if !isFlexFailsafeExempt(trimmed) {
			p.addWarningWithRuleID(
				fmt.Sprintf("Unrecognized line, content was discarded: %q. %s", trimmed, flexFailsafeHint(trimmed)),
				"FLEX001")
		}
		// Un parser que no produjo nada ni consumió líneas pero sí reportó
		// algo (un error, un aviso) no se calla: hoy ninguno llega acá así,
		// pero uno nuevo que lo hiciera fallaría en silencio. FlexParser ya
		// los conserva en este mismo camino.
		p.addElementResultDiagnostics(ctx, result, startLine)
		p.currentLine++
	}
}

// addElementResultDiagnostics registra el error y los diagnósticos de un
// ElementParser: el error en la línea interna a la que apunta, si trae una
// (elements.LineError), o en startLine, la que abre el elemento; los
// diagnósticos tal cual, con la severidad que el parser les dio.
func (p *DocumentFlexParser) addElementResultDiagnostics(ctx *elements.ParseContext, result *elements.ParseResult, startLine int) {
	if result.Error != nil {
		p.diagnostics = append(p.diagnostics, ctx.ErrorDiagnostic(result.Error, startLine, "document-flex-parser"))
	}
	p.diagnostics = append(p.diagnostics, result.Diagnostics...)
}

// isSubsectionHeader detecta si una línea es un header de subsección (##, ###, etc.)
func (p *DocumentFlexParser) isSubsectionHeader(line string) bool {
	// Detectar ##, ###, ####, etc. pero NO #
	if len(line) < 3 {
		return false
	}
	if line[0] != '#' || line[1] != '#' {
		return false
	}
	// Verificar que después de los # hay un espacio
	for i := 2; i < len(line); i++ {
		if line[i] == ' ' {
			return true
		}
		if line[i] != '#' {
			return false
		}
	}
	return false
}

// parseSubsectionHeader convierte ##, ###, etc. en TextElement con HTML.
// El armado del elemento vive en elements.BuildHeadingElement, compartido
// con el dialecto strict; acá solo se cuenta el nivel a partir de los `#`.
func (p *DocumentFlexParser) parseSubsectionHeader(line string) ast.Element {
	// Contar cuántos # tiene
	level := 0
	for i := 0; i < len(line) && line[i] == '#'; i++ {
		level++
	}

	// Extraer el texto del header
	text := strings.TrimSpace(line[level:])

	// En flex el anchor siempre se deriva del texto: no hay sintaxis para
	// declarar un id (a diferencia de `SECTION … / id:` en strict).
	return elements.BuildHeadingElement(text, level, p.position(p.currentLine), "")
}

// addError añade un error diagnóstico
func (p *DocumentFlexParser) addError(msg string) {
	p.addErrorAt(p.currentLine, msg)
}

// addErrorAt añade un error diagnóstico anclado a lineIndex (0-based), para
// los errores que se reportan cuando p.currentLine ya avanzó más allá de la
// línea donde abre el elemento.
func (p *DocumentFlexParser) addErrorAt(lineIndex int, msg string) {
	pos := p.position(lineIndex)
	diag := diagnostics.NewError(msg, pos, "document-flex-parser")
	p.diagnostics = append(p.diagnostics, diag)
}

// addWarningWithRuleID añade un warning diagnóstico anclado a p.currentLine
// con un RuleID adjunto — mismo patrón que strictBody.addWarningWithRuleID
// (strict.go:602-606).
func (p *DocumentFlexParser) addWarningWithRuleID(msg, ruleID string) {
	pos := p.position(p.currentLine)
	p.diagnostics = append(p.diagnostics,
		diagnostics.NewWarning(msg, pos, "document-flex-parser").WithRuleID(ruleID))
}
