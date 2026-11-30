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
	"go.ziradocs.com/core/v2/internal/lineend"
	"go.ziradocs.com/core/v2/layouts"
	"go.ziradocs.com/core/v2/util"
)

// FlexParser parsea archivos SlideLang en modo flexible
type FlexParser struct {
	nestedListTypes bool
	listStart       bool
	mathSource      bool
	input           string
	lines           []string
	currentLine     int
	diagnostics     []diagnostics.Diagnostic
	logger          util.Logger
	registry        *elements.Registry
	hasTitleBlock   bool // Rastrea si ya hemos encontrado un bloque de título
	// pendingLayout guarda el `layout:` de un bloque de metadata por slide
	// hasta que aparezca el bloque al que le toca (issue #239). Vive en el
	// parser y no en una variable local porque el bloque de metadata y el
	// slide son DOS llamadas distintas a parseContentBlock: la primera
	// consume la metadata y devuelve nil, la segunda arma el slide.
	pendingLayout string
	// pendingKicker guarda el antetítulo del mismo bloque de metadata para el
	// slide siguiente. A diferencia de las opciones, no depende del layout.
	pendingKicker string
	// headingAnchors cuenta cuántas veces se emitió cada anchor de
	// encabezado en ESTE documento, para desduplicarlos (ver
	// uniqueHeadingAnchor y elements.HeadingAnchors).
	headingAnchors elements.HeadingAnchors
	// pendingLayoutConfig son las opciones leídas del mismo bloque de
	// metadata que pendingLayout, para el bloque que sigue (issue #255).
	pendingLayoutConfig layouts.Config
	// reportedInertKeys recuerda por qué llaves inertes ya se avisó, para
	// avisar UNA vez por documento y no una por slide. Sin esto, un deck que
	// repite `header:`/`footer:` en cada bloque sacaba una decena de avisos
	// idénticos — el corpus escribe esas dos en 17 ejemplos cada una.
	reportedInertKeys map[string]bool
	// frontMatterConsumed marca que quien construyó este parser YA sacó el
	// front matter global y le está pasando solo el cuerpo. Ver
	// newFlexBodyParser.
	frontMatterConsumed bool
	// lineOffset son las líneas del archivo que preceden a lines[0]: el
	// frontmatter que el caller ya separó. 0 cuando lines es el archivo
	// entero (#245).
	lineOffset int
	// mathIndex lo comparten las láminas: dónde cierra cada fórmula
	// (elements.MathIndex).
	mathIndex *elements.MathIndex
	// fenceIndex lo comparten igual: dónde cierra cada cerca de código
	// (internal/fence). Sin él cada elemento armaría el suyo.
	fenceIndex *fence.Index
}

// position traduce un índice 0-based dentro de p.lines a una posición
// 1-based relativa al ARCHIVO completo (#245; ver position_offset_guard_test.go).
func (p *FlexParser) position(lineIndex int) diagnostics.Position {
	return diagnostics.NewPosition(p.lineOffset+lineIndex+1, 1)
}

// parseContext construye el elements.ParseContext para esta posición del
// cuerpo, hilando lineOffset.
func (p *FlexParser) parseContext() *elements.ParseContext {
	return &elements.ParseContext{
		Mode:            "flex",
		NestedListTypes: p.nestedListTypes,
		ListStart:       p.listStart,
		MathSource:      p.mathSource,
		CurrentLine:     p.currentLine,
		Logger:          p.logger,
		Lines:           p.lines,
		LineOffset:      p.lineOffset,
		// Un encabezado anidado (dentro de un ":::bloque") comparte el
		// mismo pool de anchors por deck que uno de nivel top — dos
		// "### Details" en el mismo deck, uno anidado y otro no, deben
		// desambiguarse entre sí, no solo dentro de su propio nivel (C31).
		HeadingAnchor: p.uniqueHeadingAnchor,
		MathIndex:     p.mathIndex,
		FenceIndex:    p.fenceIndex,
	}
}

// NewFlexParser crea un nuevo parser flexible. log==nil degrada a un Noop
// — ver el comentario en NewStrictParser (issue #134/G1c). Los finales de
// línea se leen como LF (lineend.ToLF, ver Parser.Parse).
func NewFlexParser(input string, log util.Logger) *FlexParser {
	if log == nil {
		log = util.NewNoop()
	}
	input = lineend.ToLF(input)
	lines := strings.Split(input, "\n")
	return &FlexParser{
		input:         input,
		lines:         lines,
		currentLine:   0,
		diagnostics:   make([]diagnostics.Diagnostic, 0),
		logger:        log,
		registry:      elements.GetDefaultRegistry(),
		mathIndex:     elements.NewMathIndex(),
		fenceIndex:    fence.NewIndex(),
		hasTitleBlock: false,
	}
}

// newFlexBodyParser construye un FlexParser para un cuerpo al que YA se le
// sacó el front matter global — el caso de Parser.Parse, que lo separa con
// FrontMatterParser antes de elegir dialecto.
//
// La distinción importa desde el issue #239. Un bloque de metadata por slide
// (`---\nlayout: stats\n---`) es idéntico, carácter por carácter, a un front
// matter global: los dos son "---", líneas `clave: valor`, "---". Lo único
// que los separa es la posición, y eso solo lo sabe quien llama. Sin esta
// marca, un `layout:` puesto pegado al front matter global caía en el
// parseo de front matter de Parse, se consumía como tal, y el layout se
// perdía — con una línea en blanco de por medio funcionaba y sin ella no,
// una diferencia que la gramática no declara en ningún lado.
//
// Es un constructor aparte y no un parámetro de NewFlexParser porque ese es
// API pública de core (ver core/doc.go): quien lo use con el documento
// completo sigue teniendo el mismo comportamiento de siempre.
//
// lineOffset son las líneas del archivo que preceden a body (el frontmatter
// que el caller ya separó); se suma al construir cada Position para que el
// AST resultante cuente desde el ARCHIVO, no desde el cuerpo (#245).
func newFlexBodyParser(body string, lineOffset int, log util.Logger) *FlexParser {
	p := NewFlexParser(body, log)
	p.frontMatterConsumed = true
	p.lineOffset = lineOffset
	return p
}

// Parse parsea el input y retorna el AST y diagnósticos
func (p *FlexParser) Parse() (*ast.AST, []diagnostics.Diagnostic) {
	pos := diagnostics.NewPosition(1, 1)
	astNode := ast.NewAST(pos)

	// Parse front matter if present. Si quien llamó ya lo sacó, el "---"
	// que abre el cuerpo NO es front matter: es el bloque de metadata del
	// primer slide, y lo resuelve parseContentBlock.
	if !p.frontMatterConsumed &&
		p.currentLine < len(p.lines) && strings.TrimSpace(p.lines[p.currentLine]) == "---" {
		p.parseFrontMatter(astNode)
	}

	// Parse content blocks (bloques de contenido para presentaciones y documentos)
	for p.currentLine < len(p.lines) {
		block := p.parseContentBlock()
		if block != nil {
			astNode.ContentBlocks = append(astNode.ContentBlocks, *block)
		}
	}

	p.diagnostics = append(p.diagnostics, padShortTableRows(astNode)...)
	return astNode, p.diagnostics
}

// parseFrontMatter parsea el front matter YAML
func (p *FlexParser) parseFrontMatter(astNode *ast.AST) {
	if p.currentLine >= len(p.lines) {
		return
	}

	// Esta rama solo corre cuando frontMatterConsumed es false, es decir
	// cuando lineOffset es siempre 0 — newFlexBodyParser (el único caller
	// que pasa lineOffset != 0) fija frontMatterConsumed=true y por lo tanto
	// nunca llega acá (#245).
	pos := p.position(p.currentLine)
	frontMatter := ast.NewFrontMatterNode(pos)
	p.currentLine++ // skip opening ---

	var content strings.Builder
	for p.currentLine < len(p.lines) {
		line := p.lines[p.currentLine]
		if strings.TrimSpace(line) == "---" {
			p.currentLine++ // skip closing ---
			break
		}
		content.WriteString(line)
		content.WriteString("\n")
		p.currentLine++
	}

	frontMatter.Raw = strings.TrimSuffix(content.String(), "\n")
	astNode.FrontMatter = frontMatter
	parsed, _, _ := (&FrontMatterParser{}).Parse("---\n" + frontMatter.Raw + "\n---\n")
	p.nestedListTypes = sourceNestedListTypes(parsed)
	p.listStart = ast.SourceDeclaresCapability(parsed, ast.ListStartCapability)
	p.mathSource = ast.SourceDeclaresCapability(parsed, ast.MathSourceCapability)
}

// parseContentBlock parsea un bloque de contenido (slide en presentaciones, sección en documentos)
func (p *FlexParser) parseContentBlock() *ast.ContentBlock {
	// Skip empty lines
	for p.currentLine < len(p.lines) && strings.TrimSpace(p.lines[p.currentLine]) == "" {
		p.currentLine++
	}

	if p.currentLine >= len(p.lines) {
		return nil
	}
	// Check for explicit slide markers
	line := strings.TrimSpace(p.lines[p.currentLine])

	// A bare "---" closed by ANOTHER bare "---" before any heading, with
	// ONLY simple "key: value" metadata lines in between (e.g.
	// "---\nlayout: title\n---"), is a per-slide metadata/layout-override
	// block — not a real slide separator. A real separator is a lone
	// "---" immediately followed by a new "# "/"## " heading (or EOF).
	//
	// Hasta el issue #239 el bloque se consumía entero y se tiraba, así que
	// `layout:` no hacía nada y el modo flex solo podía producir slides
	// `title`/`content` — aunque el linter trae 19 schemas por layout y las
	// plantillas los estilan. Ahora se LEE: `layout` queda pendiente para el
	// bloque siguiente y el resto de las llaves se reportan como inertes.
	if line == "---" {
		if closeIdx := metadataBlockCloseIndex(p.lines, p.currentLine); closeIdx != -1 {
			p.readMetadataBlock(p.currentLine, closeIdx)
			p.currentLine = closeIdx + 1
			return nil
		}
	}

	pos := p.position(p.currentLine)

	blockType := "content" // Default block type for flex mode
	blockTitle := ""
	blockSubtitle := ""

	// Un `layout:` explícito le gana a la heurística posicional de abajo
	// ("solo el primer # es title"). Es lo que lo hace útil: sin esto no
	// habría forma de que el segundo slide de un deck fuera `stats`, ni de
	// que el primero NO fuera `title`.
	layout := p.pendingLayout
	layoutConfig := p.pendingLayoutConfig
	kicker := p.pendingKicker
	p.pendingLayout = ""
	p.pendingLayoutConfig = layouts.Config{}
	p.pendingKicker = ""
	if layout != "" {
		blockType = layout
		if isTitleLayout(layout) {
			p.hasTitleBlock = true
		}
	}

	// Check for block type indicators and extract titles
	if strings.HasPrefix(line, "# ") {
		// Solo el primer bloque con # se marca como title, los demás como
		// content — salvo que un `layout:` ya haya decidido el tipo.
		if layout == "" {
			if !p.hasTitleBlock {
				blockType = "title"
				p.hasTitleBlock = true
			} else {
				blockType = "content"
			}
		}
		blockTitle = strings.TrimSpace(line[2:]) // Extract title text
		p.currentLine++                          // consume the title line

		// Check if the next line is a subtitle (## immediately after #,
		// zero blank lines — same strict adjacency as before). A more
		// lenient, blank-line-tolerant rescue for "content" blocks that
		// would otherwise end up with zero elements is applied below,
		// after the element loop, instead of here: doing it here as a
		// blanket rule also misfires on a deck's opening "title" block
		// (which legitimately has zero elements by design), silently
		// swallowing what was meant to be that deck's separate first
		// content slide.
		if p.currentLine < len(p.lines) {
			nextLine := strings.TrimSpace(p.lines[p.currentLine])
			if strings.HasPrefix(nextLine, "## ") {
				blockSubtitle = strings.TrimSpace(nextLine[3:]) // Extract subtitle text
				p.currentLine++                                 // consume the subtitle line
			}
		}
	} else if strings.HasPrefix(line, "## ") {
		if layout == "" {
			blockType = "content" // Map ## to content type for template compatibility
		}
		blockTitle = strings.TrimSpace(line[3:]) // Extract section title text
		p.currentLine++                          // consume the section line
	}

	block := ast.NewContentBlock(pos, blockType)
	block.LayoutDeclared = layout != ""
	if !layoutConfig.IsZero() {
		block.LayoutConfig = &ast.LayoutConfig{Columns: layoutConfig.Columns, Align: layoutConfig.Align}
	}

	// Set the title if we extracted one.
	//
	// A qué campo va depende del TIPO ya resuelto, no de la forma del
	// heading: un slide de título se titula con Heading (es lo que la
	// plantilla y el schema `title` esperan) y cualquier otro con Title. Con
	// `layout: title` sobre un "## Foo", eso manda el texto a Heading —
	// antes habría ido a Title y el slide habría quedado sin heading.
	if blockTitle != "" {
		if isTitleLayout(blockType) {
			block.Heading = blockTitle
		} else {
			block.Title = blockTitle
		}
	}

	// Set the subtitle if we extracted one
	if blockSubtitle != "" {
		block.Subtitle = blockSubtitle
	}
	block.Kicker = kicker

	// Parse block elements using the registry
	ctx := p.parseContext()
	for p.currentLine < len(p.lines) {
		// Check for next slide boundary
		nextLine := strings.TrimSpace(p.lines[p.currentLine])

		// Always break on a new "# " heading — that always starts a new
		// deck-level slide, unambiguously.
		if strings.HasPrefix(nextLine, "# ") {
			break
		}

		// A "## " normally starts a new content block too. But if THIS
		// block would otherwise be invalid — a "content" block with a
		// title and zero elements so far (the linter's "Content slides
		// must have at least one element" rule) — absorb it as this
		// block's subtitle instead, so "# Title\n\n## Subtitle\n\ncontent"
		// (blank lines in between are already skipped above, tolerating
		// that common formatting choice) still produces one valid slide.
		// Once this block already has elements or a subtitle, "## " goes
		// back to unambiguously starting a new block — this only rescues
		// the specific otherwise-broken shape, not "# "/"## " pairs in
		// general (which would also misfire on the deck's own opening
		// "title" block, since that legitimately has zero elements by
		// design and its "## " is meant to start a separate first slide).
		if strings.HasPrefix(nextLine, "## ") {
			if blockType == "content" && block.Title != "" && len(block.Elements) == 0 && block.Subtitle == "" {
				block.Subtitle = strings.TrimSpace(nextLine[3:])
				p.currentLine++
				continue
			}
			break
		}

		// Stop at slide separators (always skip ---, don't include as
		// content) — UNLESS this "---" actually opens a per-slide
		// metadata block (see metadataBlockCloseIndex): in that case,
		// leave it unconsumed so the next parseContentBlock call sees it
		// starting fresh and its own metadata-block check (above) can
		// recognize and skip the whole block, instead of this loop
		// eating the opening "---" and leaving "key: value" behind to be
		// misparsed as a stray body text element on the next call.
		if nextLine == "---" {
			if metadataBlockCloseIndex(p.lines, p.currentLine) != -1 {
				break
			}
			p.currentLine++
			break
		}

		// Skip empty lines
		if nextLine == "" {
			p.currentLine++
			continue
		}

		// `###`..`######` es un encabezado de SUBSECCIÓN dentro del slide
		// (issue #194). `# ` y `## ` no llegan acá: los intercepta el
		// bloque de arriba, donde son frontera de slide y subtítulo
		// respectivamente — por eso el predicado empieza en 3 y no copia
		// tal cual el isSubsectionHeader de DocumentFlexParser, que sí
		// cuenta `##` (en un documento no hay slides que delimitar).
		//
		// Va DESPUÉS del salto de líneas en blanco y ANTES de
		// registry.Parse: si el registry corre primero, TextParser reclama
		// la línea como párrafo y el heading se pierde. Un `###` dentro de
		// un fence o de un `:::` no pasa por acá — CodeParser y
		// SpecialBlockParser consumen el bloque entero de una sola vez.
		if level := flexSubsectionLevel(nextLine); level > 0 {
			text := strings.TrimSpace(nextLine[level:])
			block.Elements = append(block.Elements,
				elements.BuildHeadingElement(text, level, p.position(p.currentLine), p.uniqueHeadingAnchor(text)))
			p.currentLine++
			continue
		}

		// Update context
		ctx.CurrentLine = p.currentLine

		// Try to parse element using registry
		// El error de un elemento se ancla en la línea donde abre, no en la que
		// queda después de consumirlo.
		startLine := p.currentLine
		result := p.registry.Parse(ctx, p.currentLine)
		if result.Element != nil && result.ConsumedLines <= 0 {
			// Un parser que devuelve un elemento sin consumir líneas dejaría
			// este bucle en la misma línea para siempre (el cuelgue de "1)"
			// con nested-list-types-v1). Se descarta el elemento, se reporta
			// y se avanza una línea, para que un bug de parser futuro dé un
			// error y no un cuelgue.
			p.addError(zeroConsumptionMessage(result.Element, nextLine))
			p.currentLine++
		} else if result.Element != nil {
			block.Elements = append(block.Elements, result.Elements()...)
			p.currentLine += result.ConsumedLines
		} else if result.ConsumedLines > 0 {
			// Even if no element was created, advance if lines were consumed
			p.currentLine += result.ConsumedLines
		} else {
			// Failsafe: advance at least one line to prevent infinite loops.
			// issue #192: antes esto avanzaba sin emitir nada — la línea
			// desaparecía en silencio, --lint-only reportaba éxito. Capturar
			// el índice ANTES de p.currentLine++ (el warning debe apuntar a
			// la línea descartada, no a la siguiente).
			droppedLine := p.currentLine
			p.currentLine++
			if !isFlexFailsafeExempt(nextLine) {
				p.addWarningAtWithRuleID(droppedLine,
					fmt.Sprintf("Unrecognized line, content was discarded: %q. %s", nextLine, flexFailsafeHint(nextLine)),
					"FLEX001")
			}
		}

		// Handle errors: en la línea interna a la que apunta el error, si
		// trae una (elements.LineError); si no, en la que abre el elemento.
		if result.Error != nil {
			p.diagnostics = append(p.diagnostics, ctx.ErrorDiagnostic(result.Error, startLine, "flex-parser"))
		}

		// Propagar diagnósticos no-fatales del ElementParser (p. ej. CHART002)
		// tal cual, sin pasar por addError (que siempre fuerza severidad Error).
		p.diagnostics = append(p.diagnostics, result.Diagnostics...)
	}

	// Un bloque se emite si tiene ALGO: elementos, o un título con el que
	// presentarse.
	//
	// Antes la condición era un allowlist de tipos —"title", "section", o
	// "content" con título— y eso alcanzaba mientras flex solo sabía
	// producir "title" y "content". Con `layout:` (issue #239) cualquier
	// nombre de layout llega hasta acá, así que un slide `layout: stats` con
	// su heading y sin elementos todavía —el estado normal de un deck a
	// medio escribir— caía al `return nil` y DESAPARECÍA sin diagnóstico. Es
	// la misma clase de pérdida silenciosa que el resto de este lote cierra,
	// destapada por la función nueva.
	//
	// Las dos condiciones de tipo se conservan por compatibilidad: un bloque
	// "title"/"section" sin título ni elementos seguía emitiéndose antes, y
	// el linter ya lo reporta con SLIDE002/PARSE001. Quitarlas sería un
	// cambio aparte, sin relación con este.
	if len(block.Elements) > 0 || block.Title != "" || block.Heading != "" ||
		blockType == "title" || blockType == "section" {
		return block
	}

	return nil
}

// zeroConsumptionMessage es el error que emiten los bucles flex cuando un
// parser de elemento devuelve un elemento sin consumir ninguna línea.
func zeroConsumptionMessage(element ast.Element, line string) string {
	return fmt.Sprintf("internal error: the %T parser consumed no lines at %q; the line was skipped. This is a parser bug, please report it with a minimal repro", element, line)
}

// addError añade un error diagnóstico
func (p *FlexParser) addError(msg string) {
	p.addErrorAt(p.currentLine, msg)
}

// addErrorAt añade un error diagnóstico anclado a lineIndex (0-based), para
// los errores que se reportan cuando p.currentLine ya avanzó más allá de la
// línea donde abre el elemento.
func (p *FlexParser) addErrorAt(lineIndex int, msg string) {
	pos := p.position(lineIndex)
	diag := diagnostics.NewError(msg, pos, "flex-parser")
	p.diagnostics = append(p.diagnostics, diag)
}

// addWarningAtWithRuleID añade un warning diagnóstico anclado a lineIndex
// (0-based) con un RuleID adjunto — mismo patrón que strictBody.addWarningWithRuleID
// (strict.go), adaptado para recibir el índice explícito: a diferencia de
// strict, el failsafe de este parser llama a esto DESPUÉS de p.currentLine++
// (issue #192), así que no puede apoyarse en p.currentLine como strict sí
// hace.
func (p *FlexParser) addWarningAtWithRuleID(lineIndex int, msg, ruleID string) {
	pos := p.position(lineIndex)
	p.diagnostics = append(p.diagnostics,
		diagnostics.NewWarning(msg, pos, "flex-parser").WithRuleID(ruleID))
}

// readMetadataBlock lee el bloque de metadata por slide que abre en openIdx
// y cierra en closeIdx (los dos "---"), y guarda su `layout:` para el bloque
// que sigue (issue #239).
//
// El nombre del layout NO se valida contra la lista de schemas: eso vive en
// el linter, y el parser no puede importarlo sin invertir la dirección de
// dependencias. Acá solo se exige la forma de un identificador; de un nombre
// desconocido se encarga LAYOUT_UNKNOWN, que es donde está la lista.
//
// Las demás llaves se reportan como inertes con severidad Info, no Warning:
// el corpus las escribe a montones (`header:`/`footer:` en 17 ejemplos cada
// una, `rating`/`position`/`avatar` en 8) y subirlas a Warning llenaría de
// ruido decks que hoy compilan limpios. Que sean visibles alcanza para que
// alguien note que no hacen nada.
func (p *FlexParser) readMetadataBlock(openIdx, closeIdx int) {
	// Dos pasadas: el layout tiene que conocerse ANTES de decidir si una llave
	// es una opción suya, y nada obliga a que `layout:` venga primero en el
	// bloque.
	//
	// El layout efectivo arranca en el pendiente, no en "": dos bloques de
	// metadata seguidos son legales, y un bloque que solo trae opciones las
	// declara sobre el layout que el anterior fijó. Sin esto, `layouts.Accepts`
	// se preguntaba por el layout "" —que no acepta nada—, la opción se perdía y
	// el FLEX002 que salía en su lugar decía que la llave no hace nada, cuando
	// escrita en el bloque de arriba sí la hace. p.pendingLayout se limpia en
	// cuanto un bloque real lo consume, así que la herencia no cruza un slide.
	layout := p.pendingLayout
	declaredLayout := false
	for i := openIdx + 1; i < closeIdx; i++ {
		key, value, ok := splitMetadataLine(p.lines[i])
		if !ok || key != "layout" {
			continue
		}
		value = strings.ToLower(value)
		if !isLayoutName(value) {
			p.addWarningAtWithRuleID(i,
				fmt.Sprintf("Invalid layout name %q; expected an identifier like 'stats' or 'comparison' — ignored.", value),
				"FLEX003")
			continue
		}
		layout = value
		declaredLayout = true
		p.pendingLayout = value
	}

	// Las opciones se acumulan sobre las que ya venían, salvo que ESTE bloque
	// declare un layout: entonces estrena, porque las pendientes eran del
	// layout anterior y aplicarlas al nuevo sería inventar una declaración que
	// nadie escribió.
	config := p.pendingLayoutConfig
	if declaredLayout {
		config = layouts.Config{}
	}
	appliedHere := false
	for i := openIdx + 1; i < closeIdx; i++ {
		key, value, ok := splitMetadataLine(p.lines[i])
		if !ok || key == "layout" {
			continue
		}
		if key == "kicker" {
			p.pendingKicker = value
			continue
		}

		// Una opción declarada para ESTE layout se aplica.
		if layouts.Accepts(layout, key) {
			if err := layouts.Apply(&config, layout, key, value); err != nil {
				p.addWarningAtWithRuleID(i,
					fmt.Sprintf("Invalid value for layout option: %v — ignored.", err), "FLEX004")
				continue
			}
			appliedHere = true
			continue
		}

		// Una llave que ES opción de otro layout se nombra como tal: es el
		// caso de copiar un bloque de un slide a otro, y decir solo "no tiene
		// efecto" no ayudaría a encontrarlo.
		//
		// La deduplicación NO alcanza a las opciones de layout, y es a
		// propósito: existe para que `header:`/`footer:`/`rating:` —llaves
		// inertes que el corpus escribe a montones, iguales en todos los
		// slides— no llenen el reporte de ruido. Una opción mal puesta es lo
		// contrario: el mensaje nombra el layout de ESE slide, así que
		// deduplicar por nombre de llave silenciaba el segundo slide por
		// completo, que es justo el caso que #255 existe para atrapar.
		if !layouts.IsKnownOption(key) {
			if p.reportedInertKeys == nil {
				p.reportedInertKeys = make(map[string]bool)
			}
			if p.reportedInertKeys[key] {
				continue
			}
			p.reportedInertKeys[key] = true
		}

		message := fmt.Sprintf("Per-slide metadata key %q has no effect; only 'layout', its options, and 'kicker' are read here.", key)
		if layouts.IsKnownOption(key) {
			if accepted := layouts.OptionNames(layout); len(accepted) > 0 {
				message = fmt.Sprintf("%q is not an option of layout %q; it accepts: %s — ignored.",
					key, layout, strings.Join(accepted, ", "))
			} else if layout != "" {
				message = fmt.Sprintf("%q is a layout option, but layout %q accepts none — ignored.", key, layout)
			}
		}
		p.diagnostics = append(p.diagnostics,
			diagnostics.NewInfo(message, p.position(i), "flex-parser").WithRuleID("FLEX002"))
	}

	// Solo se pisa lo pendiente si ESTE bloque tiene algo que decir: o declara
	// un layout —y entonces las opciones son las suyas, aunque no traiga
	// ninguna—, o aporta opciones. Con una asignación incondicional, un bloque
	// que no dice nada borraba en silencio las opciones del anterior: bien
	// escritas, en el bloque correcto, sobre un layout que las acepta, y
	// desaparecían sin una sola línea de diagnóstico.
	//
	// La condición mira appliedHere y no config.IsZero(): config ya trae lo
	// heredado, así que preguntar si está vacío respondería "no" por lo que
	// escribió otro bloque, no por lo que escribió este.
	if declaredLayout || appliedHere {
		p.pendingLayoutConfig = config
	}
}

// splitMetadataLine parte una línea "clave: valor" del bloque de metadata.
// Devuelve ok=false para una línea vacía o sin ":".
func splitMetadataLine(line string) (key, value string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", "", false
	}
	sep := strings.Index(trimmed, ":")
	if sep <= 0 {
		return "", "", false
	}
	return strings.TrimSpace(trimmed[:sep]),
		strings.Trim(strings.TrimSpace(trimmed[sep+1:]), `"'`),
		true
}

// isLayoutName exige la forma de un identificador de layout: minúscula
// inicial, después letras, dígitos, "_" o "-". No dice nada sobre si el
// nombre existe — de eso se ocupa el linter, que es quien tiene la lista.
func isLayoutName(value string) bool {
	if value == "" {
		return false
	}
	if value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// isTitleLayout reporta si un layout se titula con `heading` en vez de con
// `title`. Son los dos únicos que el linter declara con `heading` en
// RequiredProperties (linter.GetSlideLayoutSchemas: "title" y "title_slide"),
// y core no puede consultar esa lista sin importar el linter desde el
// parser, así que se repite acá — corta, y con el puntero para que se
// mantengan sincronizadas.
//
// uniqueHeadingAnchor devuelve el anchor de un encabezado garantizando que
// no se repita dentro del documento: el segundo `### Details` de un deck ya
// no produce un `id="details"` duplicado, sino `details-2`.
//
// Dos ids iguales en una página son un error de html-validate (`no-dup-id`),
// y en la práctica rompen la navegación: `#details` resuelve siempre al
// primero, así que el segundo es inalcanzable.
//
// La desduplicación vive en el parser —y no en el renderer— porque acá el
// `id` queda dentro del AST, así que lo que emite el HTML y lo que reporta
// `--format json` no pueden divergir. DocLang hace lo mismo desde #267
// (assignDocumentAnchors), con la misma cuenta y sin el prefijo; ahí el TOC,
// la barra lateral, el DOCX y el Markdown leen el id del AST en vez de
// volver a derivarlo, y el de las secciones sale de
// renderer.DocumentSectionAnchors.
//
// El prefijo "heading-" es DELIBERADO y no cosmético — hace tres cosas a la
// vez, y las tres importan (hallazgo de code review, ronda 2):
//
//   - Garantiza que el id empiece por letra sin tocar deriveAnchor/
//     SanitizeAnchor, que son compartidas con DocLang. La primera versión de
//     este fix agregaba esa garantía ahí, y con eso migraba en silencio TODO
//     anchor de DocLang que empezara por dígito (`#1-intro` → `#h-1-intro`),
//     rompiendo enlaces externos a documentos ya publicados — un cambio real
//     pero que nadie pidió. Un id que empieza por dígito es válido en
//     HTML5 (a diferencia de HTML4) y funciona con `getElementById` y como
//     fragmento de URL; lo único que no puede es usarse tal cual como
//     selector CSS, y este toolchain no lo hace. No había necesidad de
//     tocar DocLang para arreglar esto en SlideLang.
//   - Evita la colisión con los ids ESTRUCTURALES que el generador de
//     SlideLang ya emite: `slidelang-slide-{N}`, `slidelang-element-*-{N}-
//     {M}`, `slidelang-metadata`, `slidelang-current-slide` (ver
//     slidelang/internal/generator/template/base.go). Sin este prefijo,
//     "### slidelang slide 0" deriva exactamente `id="slidelang-slide-0"` —
//     que YA existe como el contenedor del primer slide — y html-validate
//     lo reporta como `no-dup-id` (hallazgo de code review, ronda 2,
//     reproducido tal cual). Como el prefijo es fijo y nunca empieza por
//     "slidelang-", ningún encabezado puede producir ese string completo:
//     "heading-slidelang-slide-0" ≠ "slidelang-slide-0".
//   - Cubre el caso vacío (un encabezado que es solo un emoji) sin un
//     fallback aparte: "heading-" + "" es simplemente "heading", ya no vacío
//     y ya con letra inicial, y participa igual del conteo de abajo.
//
// El anchor final se pasa como `explicitID` a elements.BuildHeadingElement,
// que lo vuelve a correr por elements.DeriveAnchor. Es seguro porque la
// función es idempotente sobre su propia salida: "heading-details-2" ya
// está saneado, así que vuelve igual.
func (p *FlexParser) uniqueHeadingAnchor(text string) string {
	return p.headingAnchors.Unique(text)
}

// flexSubsectionLevel devuelve el nivel (3 a 6) si line es un encabezado de
// subsección Markdown, y 0 si no lo es (issue #194).
//
// Empieza en 3 a propósito: en un slide, `# ` abre un slide nuevo y `## ` es
// frontera o subtítulo, y las dos las resuelve el loop de parseContentBlock
// antes de llegar acá. Termina en 6 porque Markdown tampoco reconoce más:
// `####### x` (siete) es un párrafo, y como tal cae al registry igual que
// hoy.
//
// Exige espacio o tab después de los `#` y algo de texto después: `###` a
// secas, o `###foo`, no son encabezados — el primero es una línea suelta y
// el segundo bien podría ser un hashtag o un ancla escrita a mano. En los
// dos casos la línea sigue su curso hacia el registry.
func flexSubsectionLevel(line string) int {
	level := 0
	for level < len(line) && line[level] == '#' {
		level++
	}
	if level < 3 || level > 6 || level >= len(line) {
		return 0
	}
	if line[level] != ' ' && line[level] != '\t' {
		return 0
	}
	if strings.TrimSpace(line[level:]) == "" {
		return 0
	}
	return level
}

// slidelang tiene su propia versión más ancha (config.IsSlideTitle, que suma
// "cover" e "intro" para elegir plantilla). No se comparte porque core no
// puede importar slidelang; la diferencia es deliberada: acá la pregunta es
// "¿qué campo del AST se llena?" y allá "¿qué plantilla se usa?".
func isTitleLayout(layout string) bool {
	return layout == "title" || layout == "title_slide"
}

// metadataBlockCloseIndex checks whether lines[openIdx] == "---" opens a
// per-slide metadata/layout-override block (e.g. "---\nlayout: title\n---")
// — every line up to the next bare "---" must look like simple "key:
// value" metadata (isMetadataLine), and no "# "/"## " heading may appear
// first. Returns the closing "---" line's index, or -1 if this isn't a
// metadata block (e.g. a real separator, or ordinary prose in between —
// requiring every line to look like metadata, not just "no heading
// before the next ---", matters: without it, two ordinary "---"
// separators with a real paragraph in between would be misread as a
// metadata block and that paragraph would be silently discarded).
func metadataBlockCloseIndex(lines []string, openIdx int) int {
	for i := openIdx + 1; i < len(lines); i++ {
		probe := strings.TrimSpace(lines[i])
		if strings.HasPrefix(probe, "# ") || strings.HasPrefix(probe, "## ") {
			return -1
		}
		if probe == "---" {
			return i
		}
		if !isMetadataLine(probe) {
			return -1
		}
	}
	return -1
}

// isMetadataLine indica si una línea (ya trimmed) tiene forma de "key:
// value" simple — un identificador (letras/números/_/-) inmediatamente
// seguido de ":", sin espacios antes del ":". Prosa normal casi nunca
// calza este patrón exacto (tiene espacios/puntuación antes del primer
// ":", o no tiene ":" en absoluto), lo cual es la señal que se usa para
// distinguir un bloque de metadata real de contenido de slide legítimo.
func isMetadataLine(line string) bool {
	if line == "" {
		return true // blank lines are fine within a metadata block
	}
	idx := strings.Index(line, ":")
	if idx <= 0 {
		return false
	}
	key := line[:idx]
	for _, r := range key {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlnum && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// isFlexFailsafeExempt reporta si trimmed es un residuo de cierre
// arquitectónico conocido que el failsafe de FLEX001 no debe advertir —
// compartido entre FlexParser (flex.go) y DocumentFlexParser
// (document_flex.go), issue #192, paso (c): la lista se derivó corriendo
// el registro completo sobre examples/ y tabulando cada FLEX001 por forma
// de línea, no adivinando.
//
//   - "<<end>>": el cierre genérico de bloques GRID/COLUMN/chart/map
//     (formatChart/formatMap en core/formatter/strict.go lo emiten así).
//     TestTextParser_Parse_OrphanEndTagStillDropped y
//     TestFormatDocument_RoundTrip_Corpus fijan este descarte como
//     contrato — NO se puede tocar.
//   - ":::" (bare, sin tipo): el cierre de un sub-bloque anidado (columna
//     dentro de grid, tab dentro de tabs) comparte la misma sintaxis ":::"
//     que el cierre del bloque padre (ver el comentario de
//     IsJustASeparator en internal/elements/common.go, issue #57). Cuando
//     un bloque padre se corta temprano porque un hijo abre su propio
//     ":::tipo" (SpecialBlockParser: "Don't consume this line, let the
//     next parser handle it"), el ":::" que en verdad cerraba al padre
//     queda huérfano una vez que el hijo consume el suyo — confirmado
//     recorriendo examples/: SIEMPRE es el segundo de dos ":::" bare
//     consecutivos, nunca uno aislado sin un bloque anidado por delante.
func isFlexFailsafeExempt(trimmed string) bool {
	return trimmed == "<<end>>" || trimmed == ":::"
}

// flexFailsafeHint es la frase final del FLEX001 de la línea trimmed: cómo se
// escribe lo que la línea parece querer ser, si se sabe (un `<<chart>>` sin
// el ":" del tipo, ver elements.ChartTagHint), o la remisión a la
// documentación.
func flexFailsafeHint(trimmed string) string {
	if hint, ok := elements.ChartTagHint(trimmed); ok {
		return hint
	}
	return "Check DSL Flex syntax documentation."
}
