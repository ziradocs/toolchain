// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"regexp"
	"strings"
	"unicode"

	"go.ziradocs.com/core/v2/ast"
)

// PlantUMLParser maneja el parsing de diagramas PlantUML
type PlantUMLParser struct{}

// CanParse determina si puede parsear una línea como PlantUML
func (p *PlantUMLParser) CanParse(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	// <<plantuml>> y <<plantuml title="…">> en los dos modos (ver
	// parseDiagramTag).
	if matched, _, _ := parseDiagramTag(trimmed, "plantuml"); matched {
		return mode == "strict" || mode == "flex"
	}
	switch mode {
	case "flex":
		// En flex mode, soportar también @startuml y ```plantuml
		if strings.HasPrefix(trimmed, "@startuml") {
			return true
		}
		// Una cerca de markdown con lenguaje "plantuml" (```, ````, ~~~)
		if fenceInfoHasPrefix(trimmed, "plantuml") {
			return true
		}
	}

	return false
}

// canParseAt: una cerca ~~~plantuml abre solo si cierra (ver fence).
func (p *PlantUMLParser) canParseAt(ctx *ParseContext, i int) bool {
	return p.CanParse(ctx.Lines[i], ctx.Mode) && tildeFenceCloses(ctx, i)
}

// Parse parsea un elemento PlantUML
func (p *PlantUMLParser) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{Error: nil}
	}

	pos := ctx.Position(startIndex)
	openingLine := strings.TrimSpace(ctx.Lines[startIndex])

	// Detectar formato: <<plantuml>>, @startuml, o ```plantuml
	isMarkdownFormat := fenceInfoHasPrefix(openingLine, "plantuml")
	isNativeFormat := strings.HasPrefix(openingLine, "@startuml")

	consumedLines := 1 // Cuenta la línea de apertura (<<plantuml>>, @startuml, o ```plantuml)
	// body son las líneas del diagrama tal como están en la fuente: la
	// sangría común se quita una sola vez al final (dedentCommonPrefix) y la
	// relativa se conserva, porque hay diagramas que la usan como sintaxis
	// (@startyaml) y en los demás es la que escribió el autor.
	var body []string
	foundStartUml := isNativeFormat // Si empezó con @startuml, ya lo encontramos
	// closed: el cuerpo llegó a su cierre (```, @enduml o <<end>>); ver DelimitedBody.
	closed := false

	if isMarkdownFormat {
		// Formato Markdown: ```plantuml ... ```, hasta el cierre de la
		// cerca con la regla de internal/fence (antes, ``` o ````).
		_, end, fenceClosed, _ := ctx.fenceAt(startIndex)
		lines, consumed := ctx.fenceBody(startIndex, end, fenceClosed)
		body = append(body, lines...)
		consumedLines = consumed
		closed = fenceClosed
	} else if isNativeFormat {
		// Formato nativo PlantUML: @startuml ... @enduml
		// Incluir @startuml en el contenido
		body = append(body, "@startuml")

		for i := startIndex + 1; i < len(ctx.Lines); i++ {
			line := ctx.Lines[i]
			trimmed := strings.TrimSpace(line)

			// Terminar al encontrar @enduml
			if strings.HasPrefix(trimmed, "@enduml") {
				body = append(body, "@enduml")
				consumedLines++
				closed = true
				break
			}

			body = append(body, line)
			consumedLines++
		}
	} else {
		// Formato <<plantuml>> - leer hasta @enduml o nuevo elemento
		// NO usar auto-detección de indentación porque en DocLang el contenido no está indentado

		foundEnduml := false
		for i := startIndex + 1; i < len(ctx.Lines); i++ {
			line := ctx.Lines[i]
			trimmedLine := strings.TrimSpace(line)

			// Skip empty lines al inicio (antes de @startuml)
			if trimmedLine == "" && len(body) == 0 {
				consumedLines++
				continue
			}

			// El chequeo de IsNewElement de abajo solo corre en flex — en
			// strict no hay ningún límite salvo @enduml, así que un
			// <<plantuml>> sin cerrar tenía el mismo bug que #107: se
			// tragaba todos los slides/secciones siguientes hasta EOF.
			// Gateado a strict a propósito: en flex el contenido va a
			// columna 0 sin indentación (comentario de arriba), así que un
			// diagrama con un participante/actor literalmente llamado
			// "SLIDE" (p. ej. "SLIDE -> API: render") viviría en columna 0 y
			// dispararía esto por error si corriera en ambos modos — flex ya
			// tiene su propio límite (IsNewElement, unas líneas más abajo).
			if ctx.Mode == "strict" && ctx.IsBlockBoundary(line) {
				break
			}

			// Un <<end>> antes del @enduml cierra el bloque, como en los demás
			// <<…>>: antes era una línea más del diagrama y el bloque seguía
			// hasta el @enduml de otro elemento o el límite siguiente, y se
			// tragaba lo que venía después (un TEXT, la lámina de abajo). Una
			// línea que solo dice <<end>> no es PlantUML.
			if trimmedLine == "<<end>>" {
				consumedLines++
				closed = true
				break
			}

			// Terminar si encontramos @enduml
			if strings.HasPrefix(trimmedLine, "@enduml") {
				body = append(body, line)
				consumedLines++
				foundEnduml = true
				closed = true
				break
			}

			// En flex mode, detectar si empieza un nuevo elemento (SOLO SI NO HEMOS VISTO @STARTUML)
			if len(body) == 0 && ctx.Mode == "flex" && IsNewElement(trimmedLine, ctx.Mode) && !strings.HasPrefix(trimmedLine, "@startuml") {
				break
			}

			// Detectar @startuml si no se ha encontrado aún
			if !foundStartUml && strings.HasPrefix(trimmedLine, "@startuml") {
				foundStartUml = true
			}

			// Agregar línea al contenido (incluso si está vacía - líneas vacías dentro del diagrama son válidas)
			body = append(body, line)
			consumedLines++
		}

		// Consumir el <<end>> si existe (para formato <<plantuml>> ... <<end>>)
		if foundEnduml && startIndex+consumedLines < len(ctx.Lines) {
			nextLine := strings.TrimSpace(ctx.Lines[startIndex+consumedLines])
			switch nextLine {
			case "<<end>>":
				consumedLines++
			case "":
				// Si hay línea vacía, consumirla también
				consumedLines++
				// Verificar si después de la línea vacía hay <<end>>
				if startIndex+consumedLines < len(ctx.Lines) {
					nextNextLine := strings.TrimSpace(ctx.Lines[startIndex+consumedLines])
					if nextNextLine == "<<end>>" {
						consumedLines++
					}
				}
			}
		}
	}

	// Asegurarse de que el contenido tiene @startuml y @enduml
	contentStr := dedentPlantUMLBody(body)
	if !strings.Contains(contentStr, "@startuml") {
		contentStr = "@startuml\n" + contentStr
	}
	if !strings.Contains(contentStr, "@enduml") {
		contentStr = contentStr + "\n@enduml"
	}

	// Detectar tipo de diagrama de forma más robusta. Los patrones están
	// anclados al principio de la línea y siempre se corrieron sobre líneas
	// recortadas: se les pasa el contenido recortado para que conservar la
	// sangría no cambie el tipo detectado.
	diagramType := detectPlantUMLType(trimLines(contentStr))

	// Crear elemento PlantUML
	element := ast.NewPlantUMLElement(pos, diagramType, contentStr)
	var tagErr error
	if !isMarkdownFormat && !isNativeFormat {
		_, element.Title, tagErr = parseDiagramTag(openingLine, "plantuml")
	}

	return &ParseResult{
		Element:       element,
		ConsumedLines: consumedLines,
		Error:         tagErr,
		Unclosed:      !closed,
	}
}

// delimitedBody: el cuerpo de un <<plantuml>> termina en su @enduml (ver
// DelimitedBody). Sin él, PlantUMLParser agrega el @enduml y el bloque se
// corta antes de la lámina siguiente como cualquier cuerpo sin cerrar.
func (*PlantUMLParser) delimitedBody() {}

// dedentPlantUMLBody es el contenido de un diagrama PlantUML: las líneas de
// body sin la sangría común (dedentLines) y con @startuml y @enduml, que son
// marcadores y no parte del diagrama, sin la suya. Las líneas de los
// marcadores no cuentan para la sangría común: un cuerpo sangrado bajo un
// @startuml en la columna 0 pierde esa sangría, igual que antes. Como antes,
// cada línea va sin espacio al final (plantUMLLine), las líneas en blanco del
// principio se descartan y las de adentro, también junto a los marcadores, se
// conservan. Las que siguen al @enduml se descartan.
func dedentPlantUMLBody(body []string) string {
	lines := make([]string, len(body))
	for i, l := range body {
		lines[i] = plantUMLLine(l)
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	var head, tail []string
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "@startuml") {
		head, lines = []string{strings.TrimSpace(lines[0])}, lines[1:]
	}
	last := len(lines) - 1
	for last >= 0 && lines[last] == "" {
		last--
	}
	if last >= 0 && strings.HasPrefix(strings.TrimSpace(lines[last]), "@enduml") {
		tail, lines = []string{strings.TrimSpace(lines[last])}, lines[:last]
	}
	// Sin marcadores, un cuerpo vacío queda como "" y Parse le agrega
	// @startuml y @enduml alrededor, como antes.
	parts := append(append(append([]string{}, head...), dedentLines(lines)...), tail...)
	return strings.Join(parts, "\n")
}

// plantUMLLine es una línea del cuerpo sin el espacio del final (también
// Unicode, como U+00A0, y el "\r") y sin los espacios Unicode de su sangría,
// que la recortaba toda antes de conservar la sangría relativa; los espacios
// y tabs de la sangría se quedan para dedentLines.
func plantUMLLine(l string) string {
	l = strings.TrimRightFunc(l, unicode.IsSpace)
	text := strings.TrimLeftFunc(l, unicode.IsSpace)
	lead := l[:len(l)-len(text)]
	if strings.Trim(lead, " \t") == "" {
		return l
	}
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' {
			return r
		}
		return -1
	}, lead) + text
}

// trimLines es text con cada línea recortada.
func trimLines(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSpace(l)
	}
	return strings.Join(lines, "\n")
}

// plantUMLTypePattern empareja un tipo de diagrama con el patrón que lo
// detecta. detectPlantUMLType recorre estos pares EN ORDEN — a diferencia
// de un map, cuyo orden de iteración Go aleatoriza por proceso — porque
// varios patrones se superponen a propósito (p. ej. "actor "/"database "
// aparecen en más de una categoría) y el bloque de contenido real puede
// matchear a más de uno. El orden de abajo es el orden en el que estas
// categorías se escribieron originalmente (cuando todavía vivían en un
// map.Iterate implícito), preservado tal cual para no cambiar qué tipo
// gana en un bloque ambiguo — solo que ahora SIEMPRE es el mismo.
type plantUMLTypePattern struct {
	diagramType string
	pattern     *regexp.Regexp
}

// plantUMLTypePatterns son los patrones comunes de PlantUML, en el orden de
// prioridad que detectPlantUMLType respeta.
var plantUMLTypePatterns = []plantUMLTypePattern{
	{"sequence", regexp.MustCompile(`(?m)^[a-z0-9_]+\s*-+>|^participant\s|^actor\s|^boundary\s|^control\s|^entity\s|^database\s`)},
	{"class", regexp.MustCompile(`(?m)^class\s|^interface\s|^abstract\s|^enum\s|extends\s|implements\s`)},
	{"component", regexp.MustCompile(`(?m)^\[.*\]|^component\s|^package\s|^node\s|^cloud\s|^database\s`)},
	{"usecase", regexp.MustCompile(`(?m)^usecase\s|^actor\s|^\(.*\)|-->\s*\(|\)\s*-->`)},
	{"activity", regexp.MustCompile(`(?m)^:.*;$|^if\s*\(.*\)|^while\s*\(.*\)|^repeat|^fork|^partition`)},
	{"state", regexp.MustCompile(`(?m)^state\s|^\[\*\]|state.*:|\s+-->\s+\[\*\]`)},
	{"object", regexp.MustCompile(`(?m)^object\s|^map\s`)},
	{"deployment", regexp.MustCompile(`(?m)^node\s|^artifact\s|^cloud\s|^database\s|^frame\s`)},
	{"timing", regexp.MustCompile(`(?m)^robust\s|^concise\s|^clock\s|@\d+`)},
	{"gantt", regexp.MustCompile(`(?m)^@startgantt|project starts|task\s|milestone\s`)},
}

// detectPlantUMLType detecta el tipo de diagrama PlantUML
func detectPlantUMLType(content string) string {
	content = strings.ToLower(content)

	// Buscar el primer patrón que coincida
	for _, p := range plantUMLTypePatterns {
		if p.pattern.MatchString(content) {
			return p.diagramType
		}
	}

	// Default: sequence (más común)
	return "sequence"
}
