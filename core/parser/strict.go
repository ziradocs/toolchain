// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"
	"strconv"
	"strings"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
	"go.ziradocs.com/core/v2/internal/lineend"
	"go.ziradocs.com/core/v2/layouts"
	"go.ziradocs.com/core/v2/util"
)

// strictBody es el estado de escaneo que comparten los dos parsers del
// dialecto strict: el de presentaciones (StrictParser, bloques SLIDE) y el
// de documentos (DocumentStrictParser, bloques SECTION).
//
// Los dos difieren solo en qué abre un bloque y qué propiedades acepta ese
// bloque; el CUERPO —los elementos indentados— es la misma gramática, y
// este tipo es lo que evita duplicarla. Duplicarla sería especialmente caro
// acá: el despacho de elementos acumuló guardas de forward-progress a raíz
// de hangs encontrados fuzzeando el parser (issues #45/#155), y una copia
// paralela las perdería en cuanto una de las dos derivara.
type strictBody struct {
	nestedListTypes bool
	listStart       bool
	mathSource      bool
	// slideHeadings habilita `SECTION "Texto"` como encabezado de subsección
	// dentro de un SLIDE (issue #259). Solo el dialecto de presentaciones lo
	// activa: en DocLang strict un SECTION es un bloque de nivel superior y
	// uno indentado sigue siendo un error.
	contentMarkdown bool
	slideHeadings   bool
	headingAnchors  elements.HeadingAnchors
	lines           []string
	currentLine     int
	diagnostics     []diagnostics.Diagnostic
	logger          util.Logger

	// lineOffset son las líneas del archivo que preceden a lines[0]: el
	// frontmatter que el caller ya separó. 0 cuando lines es el archivo
	// entero (#245).
	lineOffset int

	// slideBoundaries dice que este cuerpo es el de un SLIDE de una
	// presentación: el límite de bloque es también lo que el separador de
	// láminas lee como SLIDE (elements.OpensStrictBlock). Lo fija solo
	// newStrictBodyParser; un documento y una columna tipada no.
	slideBoundaries bool

	// footnoteDefinitions separa las definiciones de notas de un TEXT (ver
	// elements.ParseContext.FootnoteDefinitions). Lo fija solo
	// NewDocumentStrictParser; una lámina y una columna tipada no.
	footnoteDefinitions bool

	// documentMarkdown dice que el cuerpo es de un documento (ver
	// elements.ParseContext.DocumentMarkdown). Lo fija NewDocumentStrictParser
	// y lo hereda una columna tipada.
	documentMarkdown bool

	// commentIndex lo comparten los elementos: dónde se cierra cada comentario
	// HTML de un documento.
	commentIndex *htmlcomment.Index
}

// position traduce un índice 0-based dentro de p.lines a una posición
// 1-based relativa al ARCHIVO completo. Único constructor de posiciones
// permitido en este archivo fuera de addErrorAt/addWarning/
// addWarningWithRuleID (que ya lo delegan) — ver
// position_offset_guard_test.go.
func (p *strictBody) position(lineIndex int) diagnostics.Position {
	return diagnostics.NewPosition(p.lineOffset+lineIndex+1, 1)
}

// parseContext construye el elements.ParseContext para esta posición del
// cuerpo, hilando lineOffset — único punto de construcción, en vez de 18
// literales `elements.ParseContext{...}` idénticos salvo por esto (#245).
func (p *strictBody) parseContext() *elements.ParseContext {
	if p.documentMarkdown && p.commentIndex == nil {
		// Un SECTION termina el elemento también dentro de un comentario.
		p.commentIndex = &htmlcomment.Index{Stop: func(line string) bool {
			return elements.OpensStrictBlock(line, p.slideBoundaries)
		}}
	}
	return &elements.ParseContext{
		Mode:            "strict",
		SlideHeadings:   p.slideHeadings,
		NestedListTypes: p.nestedListTypes,
		ListStart:       p.listStart,
		MathSource:      p.mathSource,
		Lines:           p.lines,
		CurrentLine:     p.currentLine,
		Logger:          p.logger,
		LineOffset:      p.lineOffset,
		TypedColumnBody: p.parseTypedColumnBody,
		// Solo lo usa HeadingParser, que un bloque `:::x typed` activa al leer
		// su cuerpo como flex: sus encabezados comparten la misma secuencia de
		// anchors que los SECTION del deck.
		HeadingAnchor:       p.headingAnchors.Unique,
		SlideBoundaries:     p.slideBoundaries,
		FootnoteDefinitions: p.footnoteDefinitions,
		DocumentMarkdown:    p.documentMarkdown,
		CommentIndex:        p.commentIndex,
	}
}

// parseTypedColumnBody parsea el cuerpo de una columna `<<column typed>>`
// (issue #373) con la misma gramática que el cuerpo de un SLIDE: lines llega
// dedentado respecto del marcador, así que sus elementos quedan con la sangría
// de dos espacios que parseIndentedElements exige. lineOffset es el índice, en
// el archivo, de la línea que precede a lines[0].
//
// A diferencia de un SLIDE o una sección, una columna no tiene propiedades ni
// encabezados, y es sintaxis nueva: no hay documentos previos que dependan de
// que una línea ilegible se descarte con un warning, así que todo lo que no
// llega al AST es un Error. Un `<<grid>>` anidado también lo es: los
// marcadores de grid se reconocen sobre la línea ya recortada, y flex no
// tiene cierre sin ambigüedad para anidarlo.
func (p *strictBody) parseTypedColumnBody(lines []string, lineOffset int) ([]ast.Element, []diagnostics.Diagnostic) {
	sub := &strictBody{
		nestedListTypes: p.nestedListTypes,
		listStart:       p.listStart,
		mathSource:      p.mathSource,
		lines:           lines,
		logger:          p.logger,
		lineOffset:      lineOffset,

		documentMarkdown: p.documentMarkdown,
	}
	scratch := ast.NewContentBlock(sub.position(0), "content")
	sub.parseIndentedElements(scratch, func(key, _ string) {
		sub.addError(fmt.Sprintf(
			"a typed column has no properties, so %q is not valid here; write text inside a TEXT element",
			key))
	}, nil, func(trimmed string) {
		if startsSectionKeyword(trimmed) {
			sub.addError("headings are not supported inside a column; write the heading as TEXT")
			return
		}
		if trimmed == "SLIDE" || strings.HasPrefix(trimmed, "SLIDE ") {
			sub.addError("a SLIDE cannot be opened inside a column; close the grid with <<end>> first")
			return
		}
		sub.addError(fmt.Sprintf(
			"unexpected content inside a typed column: %q is not an element", trimmed))
	})
	if sub.currentLine < len(lines) {
		// parseIndentedElements corta en la primera línea no vacía con menos de
		// dos espacios de sangría: perderla en silencio sería descartar
		// contenido.
		sub.addError("the body of a typed column must be indented two spaces under its <<column typed>> marker")
	}
	for _, el := range scratch.Elements {
		if grid, ok := el.(*ast.GridElement); ok {
			sub.diagnostics = append(sub.diagnostics, diagnostics.NewError(
				"a <<grid>> cannot be nested inside a typed column", grid.GetPosition(), "parser"))
		}
	}
	return scratch.Elements, sub.diagnostics
}

// StrictParser es un parser simple para modo Strict (versión inicial)
type StrictParser struct {
	strictBody
}

// NewStrictParser crea un parser en modo strict. Los callers de librería
// (issue #134/G1c) inyectan su propio *util.Logger en vez de depender del
// logger global de conveniencia del CLI (util.GetDefault/InitDefault), que
// solo se inicializa si el consumidor es el CLI de slidelang y llamó
// util.InitDefault primero; cualquier otro consumidor de la librería (un
// fuzz harness, doclang, un tercero) recibía silenciosamente el Noop o,
// peor, un Logger nil crudo antes de que defaultLogger se blindara con
// NewNoop() (ver el comentario sobre esa var en util/logger.go). log==nil
// degrada a un Noop en vez de propagar el nil (hallazgo de security-review
// sobre PR #177: es API exportada, así que un caller externo pasando nil no
// debe panicar en el primer log del parse).
func NewStrictParser(input string, log util.Logger) *StrictParser {
	return newStrictBodyParser(input, 0, log)
}

// newStrictBodyParser construye un StrictParser cuyo lines[0] es la línea
// lineOffset+1 del archivo — el hermano no exportado que Parser.Parse usa
// para pasarle el cuerpo (frontmatter ya separado) sin que las posiciones
// resultantes vuelvan a contar desde 1 (#245). NewStrictParser es el caso
// lineOffset=0: sigue siendo API pública de core (ver core/doc.go), así que
// conserva su firma y comportamiento. Los finales de línea se leen como LF
// (lineend.ToLF, ver Parser.Parse), también con NewStrictParser.
func newStrictBodyParser(input string, lineOffset int, log util.Logger) *StrictParser {
	if log == nil {
		log = util.NewNoop()
	}
	return &StrictParser{strictBody{
		lines:           strings.Split(lineend.ToLF(input), "\n"),
		logger:          log,
		lineOffset:      lineOffset,
		slideHeadings:   true,
		slideBoundaries: true,
	}}
}

func (p *StrictParser) Parse() (*ast.AST, []diagnostics.Diagnostic) {
	astNode := ast.NewAST(diagnostics.NewPosition(1, 1))
	p.diagnostics = nil

	p.logger.Debug("PARSE", "Starting parse, total lines: %d", len(p.lines))

	// Parser simple que busca patrones básicos
	for p.currentLine < len(p.lines) {
		line := strings.TrimSpace(p.lines[p.currentLine])
		p.logger.Debug("PARSE", "Processing line: '%s'", line)

		if line == "" {
			p.logger.Debug("PARSE", "Empty line, skipping")
			p.currentLine++
			continue
		}

		// Check for SLIDE marker (content block)
		if strings.HasPrefix(line, "SLIDE") {
			block := p.parseContentBlock()
			if block != nil {
				astNode.ContentBlocks = append(astNode.ContentBlocks, *block)
			}
		} else {
			p.addError(fmt.Sprintf("unexpected content: %s", line))
			p.currentLine++
		}
	}

	p.diagnostics = append(p.diagnostics, padShortTableRows(astNode)...)
	return astNode, p.diagnostics
}

// parseBlockPropertyLine decide si trimmedLine es una propiedad de bloque
// "key: value" (heading/title/subtitle/logo, más el diagnóstico de propiedad
// desconocida) o el opener de un elemento cuyo contenido incluye ":".
//
// La heurística original era "contiene ':' y no empieza con TEXT/POINTS/:::/
// <</@": cualquier OTRA línea con dos puntos se tragaba como propiedad. Eso
// rompía IMAGE con una fuente que contuviera ":" — `IMAGE "https://…"` o
// `IMAGE "data:image/png;base64,…"` se malinterpretaban, emitiendo
// `Unknown content block property: IMAGE "https`. La causa: la lista de
// exclusión estaba INCOMPLETA (le faltaba IMAGE y el resto de openers de
// elemento), no que la detección de propiedad en sí fuera errónea.
//
// El fix completa esa exclusión: una línea es propiedad si contiene ':' y NO
// abre un elemento strict (startsStrictElement). `IMAGE "https://…"` abre un
// elemento (empieza con "IMAGE") → NO es propiedad → cae al despacho de imagen,
// donde su cadena entrecomillada (que YA soporta ':') sobrevive. Cualquier otra
// línea con ':' que no abra un elemento SÍ es una propiedad: si la clave no es
// conocida (p. ej. `título:` no-ASCII, `title.es:` con punto, `titel:` mal
// escrito) se DIAGNOSTICA como "Unknown content block property" en vez de
// descartarse en silencio — a diferencia de un intento anterior que exigía una
// clave "identificador simple" y hacía caer esas claves malformadas al
// catch-all silencioso.
func parseBlockPropertyLine(trimmedLine string) (key, value string, ok bool) {
	key, value, ok = splitBlockPropertyLine(trimmedLine)
	return key, strings.Trim(value, `"`), ok
}

func splitBlockPropertyLine(trimmedLine string) (key, rawValue string, ok bool) {
	if startsStrictElement(trimmedLine) {
		return "", "", false
	}
	idx := strings.Index(trimmedLine, ":")
	if idx < 0 {
		return "", "", false
	}
	key = strings.TrimSpace(trimmedLine[:idx])
	return key, strings.TrimSpace(trimmedLine[idx+1:]), true
}

// strictElementKeywords son las palabras clave (mayúsculas) que abren un
// elemento en modo strict — el mismo conjunto que despacha parseContentBlock
// (incluidas MERMAID/PLANTUML/CHART/MAP/MATH, cuyas ramas emiten el error
// "usa <<...>>"). Espejo local del despacho, no importado, igual que el
// formatter mantiene su propio espejo.
var strictElementKeywords = []string{
	"TEXT", "POINTS", "CODE", "IMAGE", "TABLE", "QUOTE",
	"CHECKLIST", "MERMAID", "PLANTUML", "CHART", "MAP", "MATH",
}

// startsStrictElement reporta si trimmedLine (ya sin espacios al inicio) abre
// un elemento strict — por palabra clave (IMAGE/TEXT/…) o por marcador
// simbólico (@ directiva, ::: bloque, << diagrama/chart/map/math/grid, | tabla
// Markdown). Se usa para excluir esos openers de la detección de propiedad de
// bloque: son elementos (su ':' es contenido, no un delimitador key/value), no
// propiedades. Espeja las condiciones HasPrefix del despacho de
// parseContentBlock para no discrepar de él.
func startsStrictElement(trimmedLine string) bool {
	if trimmedLine == "" {
		return false
	}
	switch trimmedLine[0] {
	case '@', '|':
		return true
	case ':':
		return strings.HasPrefix(trimmedLine, ":::")
	case '<':
		return strings.HasPrefix(trimmedLine, "<<")
	}
	for _, kw := range strictElementKeywords {
		if strings.HasPrefix(trimmedLine, kw) {
			return true
		}
	}
	return false
}

// isFlexGridMarker reporta si trimmedLine abre un grid/columna con la
// sintaxis flex ("::: grid", "::: column", y sus variantes sin espacio
// ":::grid"/":::column", que en flex también abren un grid, ver
// elements.isFlexGridOpen). En strict elements.GridParser.CanParse solo
// acepta <<grid>>, y elements.SpecialBlockParser, el fallback genérico de
// ":::", tomaría cualquiera de las dos como bloque especial, así que hace
// falta este check. En modo strict, ninguna de las dos es válida: ver el caller
// (parseIndentedElements) para el error que reemplaza el fallback a
// SpecialBlockParser (issue #108).
//
// Extrae el blockType con la MISMA lógica que SpecialBlockParser.Parse
// (elements/special_block.go: TrimSpace tras ":::", luego strings.Fields,
// primer campo) para no clasificar por prefijo suelto — un HasPrefix pelado
// contra "::: grid"/":::grid" también matchearía "::: gridlock" o
// "::: grid-note", que SpecialBlockParser vería como blockType "gridlock"/
// "grid-note", no "grid", y emitiría un error de grid engañoso para algo
// que ni siquiera pretendía serlo.
func isFlexGridMarker(trimmedLine string) bool {
	if !strings.HasPrefix(trimmedLine, ":::") {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(trimmedLine[3:]))
	if len(fields) == 0 {
		return false
	}
	return fields[0] == "grid" || fields[0] == "column"
}

func (p *StrictParser) parseContentBlock() *ast.ContentBlock {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	line := strings.TrimSpace(p.lines[p.currentLine])
	parts := strings.Fields(line)

	// elements.IsSlideLine es la misma lectura que el límite de bloque
	// (elements.OpensStrictBlock) le da a la línea dentro de un cuerpo.
	if !elements.IsSlideLine(line) {
		// Issue #45 (fuzzing): el caller (Parse(), arriba) solo confirma
		// strings.HasPrefix(line, "SLIDE") antes de llamar acá — una línea
		// como "SLIDEtitle" (sin espacio) pasa ese prefix check pero falla
		// este match exacto de parts[0]=="SLIDE". Sin avanzar p.currentLine
		// acá, Parse() vuelve a ver la MISMA línea sin cambios en la
		// siguiente iteración, la reconoce de nuevo como "empieza con
		// SLIDE", y llama a esta función otra vez — loop infinito
		// consumiendo CPU sin nunca progresar, encontrado fuzzeando el
		// parser directamente (reproducido: input crafted causaba un hang,
		// no un panic, invisible a un fuzz run que solo mira panics).
		p.addError("expected SLIDE")
		p.currentLine++
		return nil
	}

	pos := p.position(p.currentLine)
	blockType := ""
	if len(parts) > 1 {
		blockType = parts[1]
	}

	block := ast.NewContentBlock(pos, blockType)
	// `SLIDE <tipo>` declara el layout: ninguna regla lo puede reclasificar.
	block.LayoutDeclared = blockType != ""
	if len(parts) > 2 {
		// `SLIDE <tipo>` lleva una sola palabra; el resto de la línea nunca
		// se leyó (STRICT004).
		p.addWarningWithRuleID(fmt.Sprintf(
			"The text after SLIDE %s on this line was ignored: %q. SLIDE takes only the layout type on its line; the title goes below it as title: \"…\".",
			blockType, strings.Join(parts[2:], " ")), elements.KeywordLineRestRuleID)
	}
	p.currentLine++

	// Las propiedades antiguas repetidas conservan STRICT005. Si el campo
	// usa la forma JSON, declarar otra vez el mismo campo es un error.
	props := p.newRepeatedProperties("SLIDE")
	encodedFields := make(map[string]bool)
	p.parseIndentedElements(block, func(key, rawValue string) {
		value := strings.Trim(rawValue, `"`)
		field, encoded := strings.CutSuffix(key, "_json")
		if destination := slideTextProperty(block, field); destination != nil {
			if _, seen := props.last[field]; seen && (encoded || encodedFields[field]) {
				p.addError(fmt.Sprintf("SLIDE property %s must appear only once when using %s_json", field, field))
				return
			}
			if encoded {
				var valid bool
				value, valid = decodeSlideTextProperty(rawValue)
				if !valid {
					p.addError(fmt.Sprintf("SLIDE property %s expects a JSON string with valid Unicode and no line breaks", key))
					return
				}
				encodedFields[field] = true
			}
			*destination = value
			props.read(field)
		} else {
			// Antes de rechazar la llave, se prueba como opción del layout
			// del slide (issue #255): en strict las opciones van como
			// propiedades bajo el `SLIDE <tipo>`, no en un bloque aparte.
			if layouts.Accepts(blockType, key) {
				var config layouts.Config
				if block.LayoutConfig != nil {
					config = layouts.Config{Columns: block.LayoutConfig.Columns, Align: block.LayoutConfig.Align}
				}
				if err := layouts.Apply(&config, blockType, key, value); err != nil {
					p.addError(fmt.Sprintf("Invalid layout option: %v", err))
					return
				}
				block.LayoutConfig = &ast.LayoutConfig{Columns: config.Columns, Align: config.Align}
				props.read(key)
				return
			}
			// El mensaje nombra las opciones del layout cuando las tiene: sin
			// eso, un `columns:` bajo un `SLIDE hero` decía solo "propiedad
			// desconocida" y no ayudaba a encontrar el layout correcto.
			if accepted := layouts.OptionNames(blockType); len(accepted) > 0 {
				p.addError(fmt.Sprintf(
					"Unknown content block property: %s. Layout %q accepts these options: %s.",
					key, blockType, strings.Join(accepted, ", ")))
				return
			}
			p.addError(fmt.Sprintf("Unknown content block property: %s. Check DSL Strict syntax documentation.", key))
		}
	}, nil, func(trimmed string) {
		// Issue #70: antes esta línea desaparecía en silencio (solo un log
		// Debug, invisible en --lint-only y en el build por defecto). Un
		// Warning (no Error) es deliberado: un Error rompería el build de
		// cualquier .slidelang existente que ya dependiera del descarte
		// silencioso (ver TestStrictParser_SlideDialectStillToleratesUnrecognizedLines),
		// mientras que un Warning es visible sin ser un cambio incompatible.
		p.addWarningWithRuleID(
			fmt.Sprintf("Unrecognized line, content was discarded: %q. Check DSL Strict syntax documentation.", trimmed),
			"STRICT003")
	})

	return block
}

// canParseStrict pregunta al ElementParser si la línea le corresponde, en vez
// de que el despacho strict lo adivine con un HasPrefix propio.
//
// El dialecto strict NO usa GetDefaultRegistry: parseIndentedElements es una
// cadena if/else escrita a mano, así que cada tag tenía su propia condición
// duplicando —mal— lo que el parser del elemento ya declara en su CanParse. Las
// dos copias se separaron:
//
//   - `<<quiz>>`, `<<poll>>` y `<<grid>>` exigen la línea EXACTA en su CanParse
//     (no llevan atributos), pero el despacho usaba HasPrefix: en strict
//     `<<quiz>>loquesea` entraba al parser de quiz, mientras que en flex —que sí
//     va por el registry— la misma línea es texto. El mismo documento
//     significaba dos cosas según el dialecto.
//   - `<<map …>>` y la forma multilínea `<<chart` van al revés: el CanParse las
//     acepta y el HasPrefix del despacho (`<<map>>`, `<<chart:`) las rechazaba,
//     así que en strict terminaban en el catch-all como línea no reconocida.
//
// Con esta función la declaración del elemento es la única fuente de verdad y
// la deriva no puede volver a abrirse: un tag nuevo o un cambio de frontera de
// palabra se escribe una vez, en su CanParse, y los dos dialectos lo heredan.
// El literal "strict" es el modo que este cuerpo parsea; es el mismo que
// document_strict.go usa, porque comparten strictBody.
func canParseStrict(parser elements.ElementParser, trimmedLine string) bool {
	return parser.CanParse(trimmedLine, "strict")
}

// parseIndentedElements consume el cuerpo indentado de un bloque strict
// —propiedades `clave: valor` y elementos— hasta la primera línea no vacía
// sin indentar, que pertenece ya al siguiente bloque y NO se consume.
//
// handleProperty recibe la clave y el valor todavía sin quitarle las
// comillas, para que SLIDE pueda leer propiedades en JSON. SECTION (level/id)
// conserva el tratamiento histórico del valor.
//
// stopAt, si no es nil, corta el cuerpo ante una línea INDENTADA que el
// caller reconoce como apertura de otro bloque. Sin él, esa línea caería al
// catch-all del despacho, que la descarta en silencio: un `SECTION`
// indentado por error desaparecería del documento sin un solo diagnóstico.
// Cortar acá deja que el bucle de nivel superior la vea y la reporte con el
// error que corresponde.
//
// onUnrecognized, si no es nil, recibe toda línea que el despacho no supo
// reconocer. Con nil el contenido se descarta sin ningún diagnóstico — nadie
// pasa nil hoy. Ambos dialectos reportan la línea descartada (issue #70):
// el de presentaciones con un Warning (STRICT003, ver parseContentBlock),
// el documental con un Error (ver parseSection en document_strict.go). La
// diferencia de severidad es deliberada, no un descuido — un Error ahí
// rompería el build de cualquier .slidelang existente que dependiera del
// descarte silencioso (ver TestStrictParser_SlideDialectStillToleratesUnrecognizedLines);
// un Warning es visible sin ser un cambio incompatible. El dialecto
// documental, sin ese lastre de compatibilidad, puede permitirse el Error
// completo: "declarado, nunca reinterpretado" es incompatible con perder
// contenido sin avisar, y un `TEXXT` mal tecleado no puede terminar en un
// build exitoso que borró el párrafo de abajo.
func (p *strictBody) parseIndentedElements(
	block *ast.ContentBlock,
	handleProperty func(key, rawValue string),
	stopAt func(trimmed string) bool,
	onUnrecognized func(trimmed string),
) {
	for p.currentLine < len(p.lines) {
		// Issue #45 (fuzzing): guarda genérica de forward-progress, igual a
		// la de flex.go/document_flex.go. Los 2 hangs que encontró el fuzzer
		// se parcharon en el handler puntual que los causaba
		// (parseMarkdownTableElement), pero este loop despacha a más de una
		// docena de parseXElement — cualquiera de ellos que en el futuro
		// gane un camino de retorno sin avanzar p.currentLine reproduciría
		// la misma clase de bug. Esta guarda lo cierra de forma genérica en
		// vez de depender de auditar cada handler a mano.
		startLine := p.currentLine
		line := p.lines[p.currentLine]

		// Si no está indentado, es el fin del slide. Es la mitad del límite
		// de bloque que mira la sangría (elements.LeavesStrictBlockBody, ver
		// elements.OpensStrictBlock).
		if elements.LeavesStrictBlockBody(line) {
			break
		}

		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" {
			p.currentLine++
			continue
		}
		if stopAt != nil && stopAt(trimmedLine) {
			break
		}
		// Un comentario HTML de un documento. Va antes que las propiedades
		// porque adentro puede haber un ':'.
		if p.documentMarkdown && htmlcomment.Opens(trimmedLine) {
			if comment, n := p.parseContext().Comment(p.currentLine); comment != nil {
				block.Elements = append(block.Elements, comment)
				p.currentLine += n
				continue
			}
		}
		// Encabezado de subsección de un slide. Va antes que las propiedades
		// porque `SECTION "Q1: ventas"` tiene un ':' que parseBlockPropertyLine
		// leería como clave/valor.
		if p.slideHeadings && startsSectionKeyword(trimmedLine) {
			if element := p.parseSlideHeading(); element != nil {
				block.Elements = append(block.Elements, element)
			}
			continue
		} // Parsear propiedades del bloque
		if key, rawValue, ok := splitBlockPropertyLine(trimmedLine); ok {
			handleProperty(key, rawValue)
			p.currentLine++
			continue
		} // Parsear elementos
		if strings.HasPrefix(trimmedLine, "TEXT") {
			block.Elements = append(block.Elements, p.parseTextElements()...)
		} else if strings.HasPrefix(trimmedLine, "POINTS") {
			block.Elements = append(block.Elements, p.parsePointsElements()...)
		} else if strings.HasPrefix(trimmedLine, "CODE") {
			element := p.parseCodeElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if strings.HasPrefix(trimmedLine, "IMAGE") {
			element := p.parseImageElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if strings.HasPrefix(trimmedLine, "TABLE") {
			element := p.parseTableElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if strings.HasPrefix(trimmedLine, "QUOTE") {
			element := p.parseQuoteElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if strings.HasPrefix(trimmedLine, "CHECKLIST") {
			block.Elements = append(block.Elements, p.parseChecklistElements()...)
		} else if strings.HasPrefix(trimmedLine, ":::code-group") {
			element := p.parseCodeGroupElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if isFlexGridMarker(trimmedLine) {
			// issue #108: sin este branch, "::: grid"/"::: column" caía al
			// ":::" genérico de abajo (SpecialBlockParser), que acepta
			// cualquier palabra como BlockType — produciendo un special_block
			// plano en vez de un GridElement, con solo un warning SPECIAL001
			// (build pasa, deck se renderiza como una pila de callouts en vez
			// de columnas). Cubre las 4 grafías porque SpecialBlockParser
			// acepta ":::grid" (sin espacio) igual que "::: grid"; sin él,
			// esa forma seguiría colándose incluso con este fix.
			p.addError("Invalid syntax for grid layout. In strict mode, use: <<grid>> / <<column>> / <<end>>")
			p.currentLine++
		} else if strings.HasPrefix(trimmedLine, ":::") {
			p.logger.Debug("PARSE", "Found special block element, calling parseSpecialBlockElement")
			element := p.parseSpecialBlockElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
			p.logger.Debug("PARSE", "Finished parseSpecialBlockElement")
		} else if canParseStrict(&elements.MermaidParser{}, trimmedLine) {
			element := p.parseMermaidElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.PlantUMLParser{}, trimmedLine) {
			element := p.parsePlantUMLElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.ChartParser{}, trimmedLine) {
			element := p.parseChartElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.MediaParser{}, trimmedLine) {
			element := p.parseMediaElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.MapParser{}, trimmedLine) {
			element := p.parseMapElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.QuizParser{}, trimmedLine) {
			element := p.parseQuizElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.PollParser{}, trimmedLine) {
			element := p.parsePollElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.MetricParser{}, trimmedLine) {
			element := p.parseMetricElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.GridParser{}, trimmedLine) {
			element := p.parseGridElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if canParseStrict(&elements.MathParser{}, trimmedLine) {
			element := p.parseMathElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if strings.HasPrefix(trimmedLine, "MERMAID") {
			p.addError("Invalid syntax for Mermaid diagram. In strict mode, use: <<mermaid>>")
			p.currentLine++
		} else if strings.HasPrefix(trimmedLine, "PLANTUML") {
			p.addError("Invalid syntax for PlantUML diagram. In strict mode, use: <<plantuml>>")
			p.currentLine++
		} else if strings.HasPrefix(trimmedLine, "CHART") {
			p.addError("Invalid syntax for Chart element. In strict mode, use: <<chart:type>>")
			p.currentLine++
		} else if strings.HasPrefix(trimmedLine, "MAP") {
			p.addError("Invalid syntax for Map element. In strict mode, use: <<map>>")
			p.currentLine++
		} else if strings.HasPrefix(trimmedLine, "MATH") {
			p.addError("Invalid syntax for Math element. In strict mode, use: <<math>>")
			p.currentLine++
		} else if strings.HasPrefix(trimmedLine, "@") {
			// Directivas empiezan con @
			element := p.parseDirectiveElement()
			if element != nil {
				block.Elements = append(block.Elements, element)
			}
		} else if strings.HasPrefix(trimmedLine, "|") && strings.Contains(trimmedLine, "|") {
			// Markdown table detection
			p.logger.Debug("PARSE", "Found markdown table at line %d: '%s'", p.currentLine, trimmedLine)
			element := p.parseMarkdownTableElement()
			if element != nil {
				p.logger.Debug("PARSE", "Successfully parsed markdown table with %d headers", len(element.(*ast.TableElement).Headers))
				block.Elements = append(block.Elements, element)
			} else {
				p.logger.Debug("PARSE", "Failed to parse markdown table")
			}
		} else {
			p.logger.Debug("PARSE", "No matching element pattern for line %d: '%s'", p.currentLine, trimmedLine)
			if onUnrecognized != nil {
				onUnrecognized(trimmedLine)
			}
			p.currentLine++
		}

		if p.currentLine == startLine {
			p.currentLine++
		}
	}
}

// runElement lee con parser el elemento de la línea actual. Ninguno se traga
// la lámina o la sección siguiente, salvo que esté dentro de un cuerpo
// delimitado que cierra:
//
//   - Un elemento sin cuerpo delimitado (TEXT, POINTS, QUOTE, @notes…) se
//     lee con el límite de bloque de este cuerpo (ctx.IsBlockBoundary: en una
//     lámina, también lo que el separador de láminas lee como SLIDE, como un
//     "\tSLIDE" o un "SLIDE\u00a0content"), y termina ahí como antes de un
//     "SLIDE" en columna 0 (readElement).
//   - Uno con cuerpo delimitado (elements.DelimitedBody: CODE, <<mermaid>>,
//     <<math>>, :::…) se lee primero con el límite de columna 0 solo, como
//     siempre: una línea de su cuerpo que empieza con SLIDE es contenido. Si
//     tomó una línea que el separador de láminas lee como SLIDE y no cierra
//     (ParseResult.Unclosed), o cierra con un cierre ajeno (closerOpenedAfter:
//     el de un elemento que abre después de esa línea), se vuelve a leer con
//     el límite de la lámina.
//
// Leer dos veces supone que Parse no cambia nada fuera de su resultado. Lo
// único que un parser puede cambiar es la cuenta de anchors de encabezados,
// por ctx.HeadingAnchor (los de un bloque ":::x{typed}"), así que cada lectura
// la hace sobre su propia copia (tryRead) y solo la que se queda la pasa al
// deck (TestStrictUnclosedTypedBlockAnchorsCountOnce).
func (p *strictBody) runElement(parser elements.ElementParser, ctx *elements.ParseContext) *elements.ParseResult {
	if _, delimited := parser.(elements.DelimitedBody); delimited && ctx.SlideBoundaries {
		closedCtx := *ctx
		closedCtx.SlideBoundaries = false
		result, keep := p.tryRead(parser, &closedCtx)
		if result.Unclosed {
			if p.boundaryWithin(ctx, result.ConsumedLines) < 0 {
				keep()
				return result
			}
			return p.readElement(parser, ctx)
		}
		end := p.currentLine + result.ConsumedLines
		b := p.slideLineOutsideNested(&closedCtx, end)
		if b < 0 || !p.closerOpenedAfter(parser, &closedCtx, b, end) {
			keep()
			return result
		}
		if b == p.boundaryWithin(ctx, result.ConsumedLines) {
			return p.readElement(parser, ctx)
		}
		// Antes de b hay otra línea SLIDE, dentro de un elemento anidado que
		// cierra (el Go de gofmt en un :::code-group): el elemento termina en
		// b, sin cortar en esa.
		cut := closedCtx
		cut.Lines = p.lines[:b]
		result, keep = p.tryRead(parser, &cut)
		keep()
		return result
	}
	return p.readElement(parser, ctx)
}

// slideLineOutsideNested es la primera línea que el separador de láminas lee
// como SLIDE entre la línea actual y end (exclusivo), sin contar las que están
// dentro de un elemento anidado de cuerpo delimitado que cierra antes de end:
// esas son de ese elemento (el "\t\tSLIDE TokenType = iota" de gofmt en un
// :::code-group, el "\tSLIDE ->> API" de un <<mermaid>> con su <<end>>). -1
// si no hay. ctx es el límite de columna 0.
func (p *strictBody) slideLineOutsideNested(ctx *elements.ParseContext, end int) int {
	// last es la última línea de cierre de cada familia antes de la última
	// línea del cuerpo: un elemento anidado que abre después de la última de
	// su familia no cierra antes de end y no hace falta leerlo. Sin esto, N
	// bloques ":::" sin cerrar se leían cada uno hasta el final.
	last := map[string]int{"colon": -1, "angle": -1}
	for i := p.currentLine + 1; i < end-1; i++ {
		if family := closerFamilyOf(p.lines[i : i+1]); family != "" {
			last[family] = i
		}
	}
	for i := p.currentLine + 1; i < end; i++ {
		if elements.OpensStrictBlock(p.lines[i], true) {
			return i
		}
		parser := strictDelimitedOpener(strings.TrimSpace(p.lines[i]), p.slideHeadings)
		if parser == nil {
			continue
		}
		if _, code := parser.(*elements.CodeParser); !code && last[openerFamily(parser)] <= i {
			continue
		}
		if r := p.probe(parser, ctx, i, end); r != nil && !r.Unclosed && r.ConsumedLines > 0 && i+r.ConsumedLines < end {
			i += r.ConsumedLines - 1
		}
	}
	return -1
}

// openerFamily es la familia del cierre propio de un elemento de cuerpo
// delimitado: "colon" para un bloque ":::" y un :::code-group, "angle" para
// los <<…>>.
func openerFamily(parser elements.ElementParser) string {
	switch parser.(type) {
	case *elements.SpecialBlockParser, *elements.CodeGroupParser:
		return "colon"
	}
	return "angle"
}

// probe lee con parser, desde la línea i, el elemento que abre ahí, sin pasar
// de end y sobre una copia de los anchors que nunca pasa al deck.
func (p *strictBody) probe(parser elements.ElementParser, ctx *elements.ParseContext, i, end int) *elements.ParseResult {
	c := *ctx
	c.Lines = p.lines[:end]
	c.CurrentLine = i
	anchors := p.headingAnchors.Clone()
	c.HeadingAnchor = anchors.Unique
	return parser.Parse(&c, i)
}

// closerOpenedAfter reporta si el cierre de un cuerpo delimitado que va de la
// línea actual a end (exclusivo) es de otro elemento: el de uno que abre
// después de la línea SLIDE b, como lo leería la lámina que el separador abre
// en b. Un <<math>> sin <<end>> antes de un "\tSLIDE content" y de una lámina
// con un <<chart>> cerrado tomaba el <<end>> del chart como suyo y se tragaba
// la lámina; leído desde el <<chart>>, ese <<end>> es del chart.
//
// Solo un cuerpo que termina en una línea de cierre puede tener un cierre
// ajeno (closerFamilyOf). Un CODE termina por sangría y no tiene ninguna: un
// "<<math>>" y un "<<end>>" sangrados dentro de él son código, como el
// "\tSLIDE content" de arriba. Tampoco un <<mermaid>> que termina por
// sangría.
//
// Candidato es cada línea entre b y el cierre que abre un elemento de cuerpo
// delimitado en el cuerpo de esa lámina (sangrada dos espacios), cuyo cierre
// es de la misma familia que el de arriba (takesCloserOf: un ":::" solo lo
// reclama un bloque ":::", un "<<end>>" o un "@enduml" uno de los <<…>>, y un
// CODE o un :::code-group cualquiera, como código), y que no está dentro de
// una fence de afuera (la primera línea de fence que le sigue solo cierra).
// Se lee desde su línea sin pasar del cierre. Si su cuerpo llega hasta el
// cierre, el cierre es de él: lo cierra, o es contenido suyo (un <<plantuml>>
// sin @enduml toma el <<end>> como diagrama). Si cierra antes, se salta su
// cuerpo: lo que abre adentro no es de la lámina. Un candidato que no cumple
// se salta y se sigue buscando. Lo demás (el "\tSLIDE -> API: render" de un
// <<plantuml>> que sigue hasta su @enduml, el Go de gofmt en la fence de un
// :::code-group, sintaxis de slidelang dentro de una fence) no tiene ningún
// candidato y sigue como antes.
//
// Un candidato de otra familia no se lee, la fence se busca en una sola
// pasada y un candidato que cierra antes se salta entero, así que el costo
// es lineal salvo con candidatos que no cierran antes del cierre: cada uno se
// lee hasta el cierre. Con N elementos sin cerrar de la misma familia, cada
// uno con su línea SLIDE (un <<math>> sin <<end>> por lámina y un solo
// <<end>> al final), cada uno lee hasta el final dos veces, una como el de
// arriba y otra como candidato: N², el doble de la misma fuente sin el <<end>>
// final, que ya costaba N² en v2.63.0.
func (p *strictBody) closerOpenedAfter(outer elements.ElementParser, ctx *elements.ParseContext, b, end int) bool {
	family := closerFamilyOf(p.lines[p.currentLine:end])
	if _, code := outer.(*elements.CodeParser); code || family == "" {
		return false
	}
	// fence es la primera línea de fence (```) después de la línea que se
	// mira; avanza con ella, así que encontrarla cuesta una pasada en total.
	fence := b
	// La última línea es el cierre mismo: no abre el elemento que lo reclama.
	for i := b + 1; i < end-1; i++ {
		if elements.LeavesStrictBlockBody(p.lines[i]) {
			// No es del cuerpo de la lámina de b: la termina.
			continue
		}
		parser := strictDelimitedOpener(strings.TrimSpace(p.lines[i]), p.slideHeadings)
		if parser == nil || !takesCloserOf(parser, family) {
			continue
		}
		for fence <= i || fence < end && !strings.HasPrefix(strings.TrimSpace(p.lines[fence]), "```") {
			fence++
		}
		if fence < end && strings.Trim(strings.TrimSpace(p.lines[fence]), "`") == "" {
			// La primera línea de fence que sigue solo cierra: el candidato
			// está dentro de una fence de afuera (sintaxis de slidelang
			// dentro de un :::code-group), no en una lámina.
			continue
		}
		r := p.probe(parser, ctx, i, end)
		if r == nil || r.ConsumedLines <= 0 {
			continue
		}
		if i+r.ConsumedLines >= end {
			return true
		}
		if !r.Unclosed {
			i += r.ConsumedLines - 1
		}
	}
	return false
}

// takesCloserOf reporta si un elemento de cuerpo delimitado puede ser dueño
// de un cierre de esa familia (closerFamilyOf): un bloque ":::" de un ":::",
// uno de los <<…>> de un "<<end>>", un "<</x>>" o un "@enduml". Un CODE y un
// :::code-group, que guardan su cuerpo como código, pueden tener cualquier
// cierre adentro como una línea de código (un "<<end>>" sangrado bajo el CODE
// de la lámina de abajo).
func takesCloserOf(parser elements.ElementParser, family string) bool {
	switch parser.(type) {
	case *elements.CodeParser, *elements.CodeGroupParser:
		return true
	case *elements.SpecialBlockParser:
		return family == "colon"
	}
	return family == "angle"
}

// closerFamilyOf es la familia de la última línea no vacía de lines si es una
// línea de cierre ("<<end>>", un "<</x>>", un "@enduml" o un ":::"), o "".
func closerFamilyOf(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		switch {
		case trimmed == "":
			continue
		case trimmed == ":::":
			return "colon"
		case trimmed == "<<end>>", strings.HasPrefix(trimmed, "<</"), strings.HasPrefix(trimmed, "@enduml"):
			return "angle"
		}
		return ""
	}
	return ""
}

// strictDelimitedOpener es el parser de cuerpo delimitado (DelimitedBody) con
// el que parseIndentedElements leería la línea trimmed, en el mismo orden en
// que despacha, o nil si esa línea no abre uno (una propiedad, un TEXT, un
// IMAGE, un <<map>>…). Si cambia el orden de parseIndentedElements, cambia
// acá.
func strictDelimitedOpener(trimmed string, slideHeadings bool) elements.ElementParser {
	if trimmed == "" || slideHeadings && startsSectionKeyword(trimmed) {
		return nil
	}
	if _, _, ok := parseBlockPropertyLine(trimmed); ok {
		return nil
	}
	switch {
	case strings.HasPrefix(trimmed, "TEXT"), strings.HasPrefix(trimmed, "POINTS"):
		return nil
	case strings.HasPrefix(trimmed, "CODE"):
		return &elements.CodeParser{}
	case strings.HasPrefix(trimmed, "IMAGE"), strings.HasPrefix(trimmed, "TABLE"),
		strings.HasPrefix(trimmed, "QUOTE"), strings.HasPrefix(trimmed, "CHECKLIST"):
		return nil
	case trimmed == ":::":
		// Un ":::" solo cierra; no abre nada.
		return nil
	case strings.HasPrefix(trimmed, ":::code-group"):
		return &elements.CodeGroupParser{}
	case isFlexGridMarker(trimmed):
		return nil
	case strings.HasPrefix(trimmed, ":::"):
		return &elements.SpecialBlockParser{}
	}
	for _, parser := range []elements.ElementParser{
		&elements.MermaidParser{}, &elements.PlantUMLParser{}, &elements.ChartParser{},
		&elements.MediaParser{}, &elements.MapParser{}, &elements.QuizParser{},
		&elements.PollParser{}, &elements.MetricParser{}, &elements.GridParser{},
		&elements.MathParser{},
	} {
		if canParseStrict(parser, trimmed) {
			if _, delimited := parser.(elements.DelimitedBody); delimited {
				return parser
			}
			return nil
		}
	}
	return nil
}

// readElement lee el elemento con ctx. Si el resultado llega al límite de
// bloque siguiente (ctx.IsBlockBoundary), lo vuelve a leer con las líneas
// cortadas antes de él, como si el bloque terminara ahí: así un elemento que
// no corta por su cuenta en esa línea termina igual que antes de un "SLIDE"
// en columna 0.
func (p *strictBody) readElement(parser elements.ElementParser, ctx *elements.ParseContext) *elements.ParseResult {
	result, keep := p.tryRead(parser, ctx)
	if b := p.boundaryWithin(ctx, result.ConsumedLines); b >= 0 {
		cut := *ctx
		cut.Lines = p.lines[:b]
		result, keep = p.tryRead(parser, &cut)
	}
	keep()
	return result
}

// tryRead corre parser con ctx sobre una copia de los anchors del deck, que
// la copia reemplaza cuando se llama a keep.
func (p *strictBody) tryRead(parser elements.ElementParser, ctx *elements.ParseContext) (result *elements.ParseResult, keep func()) {
	var scratch *elements.HeadingAnchors
	c := *ctx
	c.HeadingAnchor = func(text string) string {
		if scratch == nil {
			a := p.headingAnchors.Clone()
			scratch = &a
		}
		return scratch.Unique(text)
	}
	return parser.Parse(&c, p.currentLine), func() {
		if scratch != nil {
			p.headingAnchors = *scratch
		}
	}
}

// boundaryWithin es el índice de la primera línea de límite de bloque
// (ctx.IsBlockBoundary) entre la que sigue a la actual y las consumed que un
// elemento tomó, o -1.
func (p *strictBody) boundaryWithin(ctx *elements.ParseContext, consumed int) int {
	end := min(p.currentLine+consumed, len(p.lines))
	for i := p.currentLine + 1; i < end; i++ {
		if ctx.IsBlockBoundary(p.lines[i]) {
			return i
		}
	}
	return -1
}

// applyElementResult aplica el resultado de un ElementParser (registra su
// error/diagnostics y avanza p.currentLine) para los parsers de elemento
// individuales de abajo (parseTextElements, parseChartElement, etc.) —
// factoriza el patrón que los 14 repetían idéntico.
//
// Acota (clamp) ConsumedLines para que ningún elemento pueda avanzar más
// allá del siguiente SLIDE o SECTION de columna 0 (ctx.IsBlockBoundary sin
// SlideBoundaries) — defensa en profundidad para la clase de
// bug de issue #107. Con runElement no debería disparar nunca; si lo hace, es
// un camino nuevo que no pasó por runElement o un parser de cuerpo
// delimitado que no corta en la columna 0. Una línea SLIDE no canónica dentro
// de un cuerpo delimitado cerrado es contenido, así que no cuenta acá.
// Recortar en silencio dejaría el AST con un elemento que ya absorbió
// contenido ajeno (p. ej. un chart.Title tomado de la slide siguiente), así
// que el clamp siempre emite un error nombrando al elemento, nunca recorta
// callado.
func (p *strictBody) applyElementResult(result *elements.ParseResult, elementName string) ast.Element {
	if result.Error != nil {
		// En la línea interna a la que apunta el error, si trae una
		// (elements.LineError); si no, en la que abre el elemento.
		p.diagnostics = append(p.diagnostics, p.parseContext().ErrorDiagnostic(result.Error, p.currentLine, "parser"))
	}
	p.diagnostics = append(p.diagnostics, result.Diagnostics...)

	consumed := result.ConsumedLines
	columnZero := p.parseContext()
	columnZero.SlideBoundaries = false
	if i := p.boundaryWithin(columnZero, consumed); i >= 0 {
		// El mensaje no lleva número de línea: un @include o un node-id
		// lo mueven y el texto no se remapea con la posición. La línea
		// culpable se nombra por su contenido.
		p.addError(fmt.Sprintf(
			"internal error: %s element consumed past the next SLIDE/SECTION boundary (%q) — this is a parser bug, please report it with a minimal repro",
			elementName, elements.ShortLine(strings.TrimSpace(p.lines[i])),
		))
		consumed = i - p.currentLine
	}

	p.currentLine += consumed
	return result.Element
}

// applyElementsResult es applyElementResult para un elemento que en un documento
// puede dar varios: cada definición de una nota y cada comentario es el suyo
// (ParseResult.Rest).
func (p *strictBody) applyElementsResult(result *elements.ParseResult, elementName string) []ast.Element {
	element := p.applyElementResult(result, elementName)
	if element == nil {
		return nil
	}
	return append([]ast.Element{element}, result.Rest...)
}

func (p *strictBody) parseTextElements() []ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular TextParser
	textParser := &elements.TextParser{}

	ctx := p.parseContext()

	result := p.runElement(textParser, ctx)
	return p.applyElementsResult(result, "TEXT")
}

func (p *strictBody) parsePointsElements() []ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular PointsParser completely
	pointsParser := &elements.PointsParser{}

	ctx := p.parseContext()

	result := p.runElement(pointsParser, ctx)
	return p.applyElementsResult(result, "POINTS")
}

func (p *strictBody) parseCodeElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular CodeParser
	codeParser := &elements.CodeParser{}

	ctx := p.parseContext()

	result := p.runElement(codeParser, ctx)
	return p.applyElementResult(result, "CODE")
}

func (p *strictBody) parseImageElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular ImageParser
	imageParser := &elements.ImageParser{}

	ctx := p.parseContext()

	result := p.runElement(imageParser, ctx)
	return p.applyElementResult(result, "IMAGE")
}

// repeatedProperties lleva, por propiedad de un contenedor strict (SLIDE,
// SECTION, el SECTION de un SLIDE), la línea (índice en p.lines) de la
// última vez que se leyó. Una propiedad repetida pisa a la anterior, como
// siempre; la anterior se avisa (STRICT005) porque su valor ya no llega al
// AST. Es el criterio de QUOTE001 y del repeatedKeys de los elementos. Solo
// se registra lo que de verdad se leyó: un valor que se rechaza con un error
// no reemplaza a nadie.
type repeatedProperties struct {
	p         *strictBody
	container string
	last      map[string]int
}

func (p *strictBody) newRepeatedProperties(container string) *repeatedProperties {
	return &repeatedProperties{p: p, container: container, last: map[string]int{}}
}

// read registra que la propiedad key, en la línea actual, se leyó.
func (r *repeatedProperties) read(key string) {
	line := r.p.currentLine
	if prev, ok := r.last[key]; ok {
		r.p.addWarningAt(prev, fmt.Sprintf(
			"This %s: line of the %s was ignored: %q. The later %q replaces it; only the last %s: is read.",
			key, r.container, strings.TrimSpace(r.p.lines[prev]), strings.TrimSpace(r.p.lines[line]), key),
			elements.ContainerPropertyRuleID)
	}
	r.last[key] = line
}

func (p *strictBody) addError(msg string) {
	p.addErrorAt(p.currentLine, msg)
}

// addErrorAt ancla el error en una línea concreta (índice 0-based), para los
// diagnósticos que se detectan cuando p.currentLine ya avanzó más allá de la
// línea culpable — el parser de documentos, por ejemplo, valida las
// propiedades de una sección recién después de consumir todo su cuerpo.
func (p *strictBody) addErrorAt(lineIndex int, msg string) {
	pos := p.position(lineIndex)
	p.diagnostics = append(p.diagnostics,
		diagnostics.NewError(msg, pos, "parser"))
}

func (p *strictBody) addWarning(msg string) {
	pos := p.position(p.currentLine)
	p.diagnostics = append(p.diagnostics,
		diagnostics.NewWarning(msg, pos, "parser"))
}

// addWarningAt es addWarningWithRuleID anclado en otra línea (índice
// 0-based), como addErrorAt.
func (p *strictBody) addWarningAt(lineIndex int, msg, ruleID string) {
	p.diagnostics = append(p.diagnostics,
		diagnostics.NewWarning(msg, p.position(lineIndex), "parser").WithRuleID(ruleID))
}

// addWarningWithRuleID es addWarning con un RuleID adjunto, para que el
// diagnóstico sea greppable/suprimible por política de lint (mismo idioma
// que FRONT005/TABLE004, ver frontmatter.go/table.go).
func (p *strictBody) addWarningWithRuleID(msg, ruleID string) {
	pos := p.position(p.currentLine)
	p.diagnostics = append(p.diagnostics,
		diagnostics.NewWarning(msg, pos, "parser").WithRuleID(ruleID))
}

func (p *strictBody) parseTableElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular TableParser
	tableParser := &elements.TableParser{}

	ctx := p.parseContext()

	result := p.runElement(tableParser, ctx)
	return p.applyElementResult(result, "TABLE")
}

func (p *strictBody) parseQuoteElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular QuoteParser
	quoteParser := &elements.QuoteParser{}

	ctx := p.parseContext()

	result := p.runElement(quoteParser, ctx)
	return p.applyElementResult(result, "QUOTE")
}

func (p *strictBody) parseChecklistElements() []ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular ChecklistParser
	checklistParser := &elements.ChecklistParser{}

	ctx := p.parseContext()

	result := p.runElement(checklistParser, ctx)
	return p.applyElementsResult(result, "CHECKLIST")
}

func (p *strictBody) parseSpecialBlockElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular SpecialBlockParser
	specialBlockParser := &elements.SpecialBlockParser{}

	ctx := p.parseContext()

	result := p.runElement(specialBlockParser, ctx)
	if result.Element == nil && result.ConsumedLines > 0 {
		// Un ":::" que no abre ningún bloque (sin tipo, o "::: :::") se
		// consume sin producir nada. Antes desaparecía en silencio; ahora
		// con el aviso de línea descartada del cuerpo strict (STRICT003).
		p.addWarningWithRuleID(fmt.Sprintf(
			"This %q closes no block and opens none, so it was ignored. A block opens with a type, as in :::info, and closes with a \":::\" line at the end of its body.",
			strings.TrimSpace(p.lines[p.currentLine])), "STRICT003")
	}
	return p.applyElementResult(result, ":::")
}

func (p *strictBody) parseCodeGroupElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular CodeGroupParser
	codeGroupParser := &elements.CodeGroupParser{}

	ctx := p.parseContext()

	result := p.runElement(codeGroupParser, ctx)
	return p.applyElementResult(result, ":::code-group")
}

func (p *strictBody) parseMermaidElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular MermaidParser
	mermaidParser := &elements.MermaidParser{}

	ctx := p.parseContext()

	result := p.runElement(mermaidParser, ctx)
	return p.applyElementResult(result, "<<mermaid>>")
}

func (p *strictBody) parseMathElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular MathParser (issue #239-B)
	mathParser := &elements.MathParser{}

	ctx := p.parseContext()

	result := p.runElement(mathParser, ctx)
	return p.applyElementResult(result, "<<math>>")
}

func (p *strictBody) parsePlantUMLElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular PlantUMLParser
	plantUMLParser := &elements.PlantUMLParser{}

	ctx := p.parseContext()

	result := p.runElement(plantUMLParser, ctx)
	return p.applyElementResult(result, "<<plantuml>>")
}

func (p *strictBody) parseChartElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular ChartParser
	chartParser := &elements.ChartParser{}

	ctx := p.parseContext()

	result := p.runElement(chartParser, ctx)
	return p.applyElementResult(result, "<<chart>>")
}

func (p *strictBody) parseMediaElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular MediaParser (issue #21)
	mediaParser := &elements.MediaParser{}

	ctx := p.parseContext()

	result := p.runElement(mediaParser, ctx)
	return p.applyElementResult(result, "media")
}

func (p *strictBody) parseGridElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular GridParser (strict form: <<grid>> … <<end>>)
	gridParser := &elements.GridParser{}

	ctx := p.parseContext()

	result := p.runElement(gridParser, ctx)
	return p.applyElementResult(result, "<<grid>>")
}

func (p *strictBody) parseMapElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular MapParser
	mapParser := &elements.MapParser{}

	ctx := p.parseContext()

	result := p.runElement(mapParser, ctx)
	return p.applyElementResult(result, "<<map>>")
}

// parseQuizElement y parsePollElement despachan los tags de quiz/poll en el
// dialecto strict (issue #198). Strict NO usa el registry de elementos —
// parseIndentedElements es una cadena if/else escrita a mano —, así que
// registrar los parsers no alcanza: hace falta una rama por tag. Estas dos
// funciones viven en strictBody, compartido por StrictParser (slidelang) y
// DocumentStrictParser (doclang), así que una sola rama cubre los dos
// dialectos.
func (p *strictBody) parseQuizElement() ast.Element {
	return p.parseEmbeddedElement(&elements.QuizParser{}, "<<quiz>>")
}

func (p *strictBody) parsePollElement() ast.Element {
	return p.parseEmbeddedElement(&elements.PollParser{}, "<<poll>>")
}

func (p *strictBody) parseMetricElement() ast.Element {
	return p.parseEmbeddedElement(&elements.MetricParser{}, "<<metric>>")
}

// parseEmbeddedElement corre un ElementParser del registry sobre la posición
// actual del cuerpo strict. Es el cuerpo compartido de parseMapElement y
// compañía, extraído al agregar quiz/poll para no clonarlo dos veces más.
func (p *strictBody) parseEmbeddedElement(parser elements.ElementParser, tag string) ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	ctx := p.parseContext()

	return p.applyElementResult(p.runElement(parser, ctx), tag)
}

// parseMarkdownTableElement parsea tablas en formato markdown
func (p *strictBody) parseMarkdownTableElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Issue #45 (fuzzing): el caller solo confirma que la línea empieza con
	// "|" y contiene otro "|" en algún lado (ver parseContentBlock) antes de
	// llamar acá — una línea como "|xyz" que empieza con "|" pero NO termina
	// en "|" no cumple ninguna de las condiciones de abajo (ni header row,
	// ni separator, ni data row), así que esta función podía retornar sin
	// avanzar p.currentLine en absoluto. El caller no re-chequea nada
	// especial en ese caso: vuelve a ver la MISMA línea, la reconoce de
	// nuevo como "posible tabla", y llama a esta función otra vez — loop
	// infinito consumiendo CPU. defer garantiza progreso sin importar por
	// qué código de salida se llegue al return.
	startLine := p.currentLine
	defer func() {
		if p.currentLine == startLine {
			p.currentLine++
		}
	}()

	pos := p.position(p.currentLine)
	table := ast.NewTableElement(pos)

	// Inicializados como slices vacíos (no nil): Headers/Rows no llevan
	// omitempty en el AST, así que un valor nil se serializaría como JSON
	// null en vez de [] (issue #8 - viola el JSON Schema del contrato).
	headers := []string{}
	rows := [][]string{}
	var rowPositions []diagnostics.Position

	// Parse header row
	headerParsed := false
	line := strings.TrimSpace(p.lines[p.currentLine])
	if strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|") {
		cells := elements.SplitMarkdownTableRow(line)
		for i := 1; i < len(cells)-1; i++ { // Skip first and last empty cells
			headers = append(headers, strings.TrimSpace(cells[i]))
		}
		if len(headers) == 0 {
			// "|" sola: una fila sin celdas. La tabla sale vacía, como
			// siempre, pero con aviso (TABLE008).
			p.addWarningWithRuleID(fmt.Sprintf(
				"This table row has no cells and was ignored: %q. Write the cells between pipes, as in | a | b |.", line),
				elements.TableLineRuleID)
		}
		p.currentLine++
		headerParsed = true
	} else {
		// La primera fila no cierra con "|": no hay encabezado, la tabla
		// sale vacía y la línea no llega al AST (TABLE008).
		p.addWarningWithRuleID(fmt.Sprintf(
			"This line starts a Markdown table but is not a table row, so it was ignored: %q. A row starts and ends with a pipe, as in | a | b |.", line),
			elements.TableLineRuleID)
	}

	// Skip separator row (|---------|--------|), keeping the column
	// alignment it declares (table-align-v1), same as the flex parser.
	if p.currentLine < len(p.lines) {
		separatorLine := strings.TrimSpace(p.lines[p.currentLine])
		// La misma regla que la tabla de flex y de ":::": una fila con
		// texto además de los guiones ("| 2019 | --- |") es la primera fila
		// de datos, no el separador.
		isSeparator, lost, mismatch := false, false, false
		switch {
		case !headerParsed:
			// Sin encabezado, esta es la misma línea que ya recibió su
			// aviso arriba, no una fila después del encabezado. Se consume
			// como siempre (con "---"): cambiarlo cambiaría qué filas toma
			// la tabla.
			isSeparator = strings.Contains(separatorLine, "---")
		case elements.IsMarkdownSeparatorLine(separatorLine) ||
			strings.HasPrefix(separatorLine, "|") && elements.IsHeaderSeparatorLine(separatorLine, len(headers)):
			// IsHeaderSeparatorLine suma el separador de guiones cortos de
			// GFM con una celda por columna ("|--|--|"), que antes era la
			// primera fila de datos: tomarlo por separador solo saca esa
			// fila. Sin pipe inicial, strict sigue pidiendo "---"
			// ("--|--" o ":-- | --:" cortan la tabla, como antes): sin
			// revisar que las filas de abajo quepan, unirlas podría dar
			// TABLE003 en un documento que compilaba.
			isSeparator = true
		case strings.Contains(separatorLine, "---") &&
			(!strings.HasPrefix(separatorLine, "|") || !strings.HasSuffix(separatorLine, "|")):
			// Una línea con "---" que no abre y cierra con "|" ("a --- b",
			// "| x --- y") no es una fila que strict sepa leer: más abajo
			// cortaría la tabla o se saltaría como fila malformada. Se
			// sigue tomando por separador, como siempre, y como no lo es,
			// su texto se pierde: se avisa (TABLE008).
			isSeparator, lost = true, true
		case strings.Contains(separatorLine, "---") &&
			len(elements.TrimMarkdownRowEdges(separatorLine, elements.SplitMarkdownTableRow(separatorLine))) != len(headers):
			// Una fila completa con "---" en una celda es de datos solo si
			// tiene una celda por columna: con otro número de celdas, el
			// lint (TABLE003, un error) haría fallar un documento que antes
			// compilaba, cuando esta línea se tomaba por separador. Se sigue
			// tomando por separador, con aviso (TABLE008).
			isSeparator, lost, mismatch = true, true, true
		}
		if isSeparator {
			sepCells := elements.TrimMarkdownRowEdges(separatorLine, elements.SplitMarkdownTableRow(separatorLine))
			switch {
			case mismatch:
				p.addWarningWithRuleID(fmt.Sprintf(
					"This line, right after the table header, has dashes in it and %d cells where the header has %d, so it is read as the separator row and its cells were ignored: %q. A row with dashes in a cell stays in the table when it has one cell per column; a separator row has only dashes and colons, as in | --- | :-: |.", len(sepCells), len(headers), separatorLine),
					elements.TableLineRuleID)
			case lost:
				p.addWarningWithRuleID(fmt.Sprintf(
					"This line, right after the table header, is read as the separator row because it contains \"---\", so its cells were ignored: %q. A separator row has only dashes and colons, as in | --- | :-: |; a data row starts and ends with a pipe, as in | a | --- |.", separatorLine),
					elements.TableLineRuleID)
			case headerParsed && !strings.Contains(separatorLine, "|") && len(headers) != 1:
				// Una línea de guiones sin "|" ("---", "-----", ":---:")
				// también se toma por separador, aunque no tenga una celda
				// por columna: lo que el autor escribió como una línea suelta
				// no llega a ningún lado. Con una sola columna la línea sí
				// tiene una celda por columna: se sigue leyendo como
				// separador, sin aviso.
				p.addWarningWithRuleID(fmt.Sprintf(
					"This line, right after the table header, has no pipes but is read as the table's separator row: %q. Write the separator between pipes with one cell per column, as in | --- | --- |; strict has no horizontal rule, so a line of dashes on its own is not an element.", separatorLine),
					elements.TableLineRuleID)
			}
			table.ColumnAlign = elements.MarkdownColumnAlign(sepCells, len(headers))
			p.currentLine++
		}
	}

	// Parse data rows
	for p.currentLine < len(p.lines) {
		line := strings.TrimSpace(p.lines[p.currentLine])

		// Ninguna continuación de tabla en absoluto: termina acá.
		if !strings.HasPrefix(line, "|") {
			break
		}

		if !strings.HasSuffix(line, "|") {
			// Fila malformada — empieza con "|" pero no cierra (p. ej.
			// "|xyz"). Issue #155: antes esto SIEMPRE cortaba el loop, y
			// el caller (parseContentBlock) volvía a ver esta MISMA línea,
			// la reconocía de nuevo como "posible tabla" (empieza con
			// "|") y llamaba a parseMarkdownTableElement desde cero —
			// fragmentando una tabla legítima en 2-3 TableElement
			// separados, con pérdida silenciosa de las filas restantes.
			if !headerParsed {
				// Sin header válido: no hay tabla que continuar. Cortar
				// acá preserva la garantía de issue #8
				// (TestStrictParser_ParseMarkdownTableElement_MalformedHeader_HeadersNotNull):
				// "| A | B" sola sigue devolviendo Headers/Rows como
				// slice vacío [] (nunca nil), sin tratarla como error
				// fatal ni intentar "continuar" una tabla que nunca
				// existió.
				break
			}
			// Con header válido ya parseado: absorber la fila malformada
			// (saltarla, con un warning visible) y seguir acumulando las
			// filas siguientes en la MISMA tabla, en vez de fragmentar.
			p.addWarning(fmt.Sprintf("malformed table row skipped: %q", line))
			p.currentLine++
			continue
		}

		cells := elements.SplitMarkdownTableRow(line)
		// Una fila "|" sola es una fila sin celdas: queda en el AST como
		// fila vacía, igual que en flex y dentro de un ":::". Antes se
		// descartaba sin aviso. No es separador: no tiene guiones.
		row := []string{}
		for i := 1; i < len(cells)-1; i++ { // Skip first and last empty cells
			row = append(row, strings.TrimSpace(cells[i]))
		}
		rows = append(rows, row)
		rowPositions = append(rowPositions, p.position(p.currentLine))

		p.currentLine++
	}

	table.Headers = headers
	table.Rows = rows
	table.RowPositions = rowPositions
	// issue #20: derive Cells from the flat view in this hand-rolled
	// markdown-table parser too (it doesn't go through
	// elements.TableParser.Parse, which already derives Cells for every
	// other parse path).
	table.Cells = ast.DeriveCellsFromFlat(headers, rows)
	return table
}

func (p *strictBody) parseDirectiveElement() ast.Element {
	if p.currentLine >= len(p.lines) {
		return nil
	}

	// Use modular DirectiveParser
	directiveParser := &elements.DirectiveParser{}

	ctx := p.parseContext()
	result := p.runElement(directiveParser, ctx)
	return p.applyElementResult(result, "@directive")
}

// minSlideHeadingLevel es el nivel más alto de un encabezado dentro de un
// slide, igual que en flex: `#` abre un slide y `##` es su subtítulo, así que
// un encabezado de subsección empieza en 3.
const minSlideHeadingLevel = 3

// parseSlideHeading consume un `SECTION "Texto"` dentro de un SLIDE y sus
// propiedades indentadas (`level:` 3-6, por omisión 3, e `id:`). A diferencia
// del SECTION de DocLang no tiene cuerpo: un slide es plano, así que los
// elementos que siguen al encabezado van al mismo nivel de indentación que
// él. Produce exactamente el mismo elemento que `###` en flex, con el anchor
// repartido por la misma secuencia (elements.HeadingAnchors), de modo que
// flex y strict emiten AST idéntico y `slidelang fmt` no pierde el
// encabezado.
func (p *strictBody) parseSlideHeading() ast.Element {
	headerLine := p.currentLine
	header := p.lines[headerLine]
	headerIndent := len(header) - len(strings.TrimLeft(header, " \t"))
	title, errMsg := parseSectionHeader(strings.TrimSpace(header))
	p.currentLine++
	if errMsg != "" {
		p.addErrorAt(headerLine, errMsg)
		return nil
	}
	if strings.TrimSpace(title) == "" {
		p.addErrorAt(headerLine, fmt.Sprintf("%s inside a SLIDE requires a non-empty title", sectionKeyword))
		return nil
	}

	minimum := minSlideHeadingLevel
	if p.contentMarkdown {
		minimum = 1
	}
	level := minimum
	explicitID := ""
	props := p.newRepeatedProperties(sectionKeyword)
	for p.currentLine < len(p.lines) {
		line := p.lines[p.currentLine]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent <= headerIndent {
			break
		}
		key, value, ok := parseBlockPropertyLine(trimmed)
		switch {
		case ok && key == "level":
			n, convErr := strconv.Atoi(strings.TrimSpace(value))
			if convErr != nil || n < minimum || n > maxSectionLevel {
				p.addError(fmt.Sprintf("level of a %s inside a SLIDE must be an integer between %d and %d, got %q", sectionKeyword, minimum, maxSectionLevel, value))
			} else {
				level = n
				props.read(key)
			}
		case ok && key == "id":
			explicitID = value
			if elements.DeriveAnchor(value) == "" {
				p.addError(fmt.Sprintf("id %q has no usable characters for an anchor (only letters, digits, '-' and '_' survive)", value))
				explicitID = ""
			} else {
				props.read(key)
			}
		case ok:
			p.addError(fmt.Sprintf("Unknown %s property inside a SLIDE: %s. It accepts `level:` and `id:`.", sectionKeyword, key))
		default:
			p.addError(fmt.Sprintf("a %s inside a SLIDE has no body: %q must go at the slide's element indentation, not under the heading", sectionKeyword, trimmed))
		}
		p.currentLine++
	}

	anchor := ""
	if explicitID != "" {
		anchor = elements.DeriveAnchor(explicitID)
		if !p.headingAnchors.Reserve(anchor) {
			p.addErrorAt(headerLine, fmt.Sprintf("duplicate heading id %q in this presentation", anchor))
		}
	} else {
		anchor = p.headingAnchors.Unique(title)
	}
	return elements.BuildHeadingElement(title, level, p.position(headerLine), anchor)
}
