// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package enhancement

import (
	"strings"
	"unicode"

	"go.ziradocs.com/core/v2/internal/elements"
	"go.ziradocs.com/core/v2/internal/normalize/normalizer/base"
)

// TablesRule detecta y transforma listas que deberían ser tablas
type TablesRule struct {
	classifier       *base.ContentClassifier
	documentAnalyzer *base.DocumentAnalyzer
	mathSource       bool // la fuente declara math-source-v1 (ver SetMathSource)
}

// NewTablesRule crea una nueva instancia de la regla
func NewTablesRule() *TablesRule {
	return &TablesRule{
		classifier:       base.NewContentClassifier(),
		documentAnalyzer: base.NewDocumentAnalyzer(),
	}
}

// SetMathSource declara que la fuente usa math-source-v1, para cuando la regla
// normaliza solo el cuerpo: con el frontmatter delante, lo lee de ahí.
func (r *TablesRule) SetMathSource(mathSource bool) {
	r.mathSource = mathSource
}

func (r *TablesRule) Apply(content string) (string, error) {
	lines := strings.Split(content, "\n")
	modified := false

	startLine := r.documentAnalyzer.SkipFrontmatter(lines)
	// Qué líneas están dentro de un bloque especial, de una vez: preguntarlo
	// línea por línea (isInSpecialBlock) recorría el documento desde el
	// principio en cada una, y la regla era cuadrática en el largo del
	// documento (30 000 líneas, 6 s solo en esto). Las líneas no cambian
	// durante el recorrido: al reemplazar una tabla se sale del ciclo.
	special := specialBlockLines(lines)
	math := mathBlockLines(lines, special, startLine, r.mathSource || declaresMathSource(lines[:startLine]))
	inTable := tableRowLines(lines, special, math)

	// Buscar patrones de listas que sugieren tablas
	for i := startLine; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		// Si encontramos una tabla Markdown existente, no modificar
		if strings.Contains(line, "|") && strings.Contains(line, "-") {
			continue
		}

		// Si la línea parece ser parte de una tabla Markdown existente, saltar
		if strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|") && strings.Count(line, "|") > 2 {
			continue
		}

		// Saltar bloques especiales (mermaid, chart, map)
		if special[i] {
			continue
		}

		// Buscar listas estructuradas que sugieren tablas
		if r.looksLikeTableRows(lines, i) {
			tableData, consumed := r.extractTableData(lines, i)
			if len(tableData) >= 3 { // Al menos 3 filas para justificar una tabla
				// La regla arma una sola tabla por pasada: la primera
				// candidata del documento termina la pasada, la convierta
				// o no. En los casos de abajo la deja como está, pero la
				// pasada termina igual, para que una lista que venga
				// después no se convierta donde antes no se convertía.
				if inTable[i] {
					// Una fila de una tabla que el parser ya empezó a leer
					// arriba. Convertirla le metía un encabezado y un
					// separador propios a media tabla, o, con filas de una
					// sola celda ("| r0 |", dos pipes, que el chequeo de
					// arriba no salta), la borraba.
					break
				}
				if math[i] {
					// Una línea de una fórmula ("|a| = 1", "a: 1"):
					// convertirla le metía a la fórmula una tabla Markdown
					// con su separador (#557).
					break
				}
				if end := firstMarked(math, i, i+consumed); end >= 0 {
					// Las filas siguen, sin línea vacía, en una fórmula de
					// una línea ("$$ |a| = 1 $$"): la tabla termina antes
					// de ella, y sin tres filas no hay tabla.
					tableData, consumed = tableData[:end-i], end-i
					if len(tableData) < 3 {
						break
					}
				}
				markdownTable := r.convertToMarkdownTable(tableData)
				if markdownTable == "" && hasText(tableData) {
					// Menos de dos columnas: no hay tabla que armar.
					// Reemplazarlas por la cadena vacía perdía su texto.
					break
				}

				// Reemplazar las líneas originales con la tabla
				newLines := make([]string, 0, len(lines))
				newLines = append(newLines, lines[:i]...)
				newLines = append(newLines, markdownTable)
				newLines = append(newLines, lines[i+consumed:]...)

				lines = newLines
				modified = true
				break // Procesar una tabla a la vez
			}
		}
	}

	if modified {
		return strings.Join(lines, "\n"), nil
	}
	return content, nil
}

// tableRowLines dice, para cada línea, si es una fila de una tabla Markdown
// cuyo encabezado el parser ya leyó en una línea de arriba. Calca a
// TableParser (core/internal/elements/table.go): la tabla empieza en una
// línea que abre con "|" y tiene dos pipes o más (CanParse) y sigue mientras
// cada línea abra con "|" (readMarkdownTable). Antes del encabezado el parser
// salta una línea separadora, una línea con guiones que no es un encabezado
// recuperado (su separador, con el mismo número de celdas, va en la línea
// siguiente) y una línea sin celdas; la primera línea que no salta es el
// encabezado, la primera línea de la tabla, donde la regla convierte como
// siempre. Una línea con un solo pipe no abre tabla: es texto. Las líneas de
// un bloque especial (cerca de código, etiqueta <<...>>), de un bloque $$
// (MathParser) y de una fórmula de mathBlockLines no son de ninguna tabla.
func tableRowLines(lines []string, special, math []bool) []bool {
	out := make([]bool, len(lines))
	started := false // el parser ya abrió una tabla en una línea de arriba
	header := false  // y ya leyó su encabezado
	inMath := false  // dentro de un bloque $$ de varias líneas
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if inMath {
			inMath = !strings.HasSuffix(line, "$$")
			started, header = false, false
			continue
		}
		if special[i] || math[i] || !strings.HasPrefix(line, "|") {
			started, header = false, false
			if !special[i] && strings.HasPrefix(line, "$$") {
				rest := strings.TrimSpace(strings.TrimPrefix(line, "$$"))
				inMath = rest == "" || !strings.HasSuffix(rest, "$$")
			}
			continue
		}
		if !started {
			if strings.Count(line, "|") < 2 {
				continue
			}
			started = true
		}
		if header {
			out[i] = true
			continue
		}
		next := ""
		if i+1 < len(lines) {
			next = strings.TrimSpace(lines[i+1])
		}
		header = !skippedBeforeHeader(line, next)
	}
	return out
}

// skippedBeforeHeader dice si el parser salta line cuando todavía no leyó el
// encabezado de la tabla (readMarkdownTable): una línea separadora
// (IsMarkdownSeparatorLine), una línea con "---", ":-:", ":--" o "--:" que
// no sigue un separador con su mismo número de celdas (legacyMarkdownSeparator,
// sin encabezado recuperado) o una línea sin celdas.
func skippedBeforeHeader(line, next string) bool {
	if isSeparatorLine(line) {
		return true
	}
	cells := rowCells(line)
	if len(cells) == 0 {
		return true
	}
	if strings.Contains(line, "---") || strings.Contains(line, ":-:") ||
		strings.Contains(line, ":--") || strings.Contains(line, "--:") {
		recovered := strings.HasPrefix(next, "|") && isSeparatorLine(next) && len(rowCells(next)) == len(cells)
		return !recovered
	}
	return false
}

// isSeparatorLine es IsMarkdownSeparatorLine (core/internal/elements/table.go).
func isSeparatorLine(line string) bool {
	line = strings.TrimSpace(line)
	for _, r := range line {
		if r != '|' && r != '-' && r != ':' && !unicode.IsSpace(r) {
			return false
		}
	}
	if strings.Contains(line, "---") {
		return true
	}
	return strings.HasPrefix(line, "|") &&
		(strings.Contains(line, ":-:") || strings.Contains(line, ":--") || strings.Contains(line, "--:"))
}

// rowCells parte una fila como SplitMarkdownTableRow y TrimMarkdownRowEdges
// para contar sus celdas: un "|" escapado con una barra invertida, o dentro
// de un code span, no separa celdas, y las celdas vacías de los bordes no
// cuentan.
func rowCells(line string) []string {
	line = strings.TrimSpace(line)
	var cells []string
	var cur strings.Builder
	inSpan, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			escaped = false
			cur.WriteRune(r)
		case r == '\\':
			escaped = true
			cur.WriteRune(r)
		case r == '`':
			inSpan = !inSpan
			cur.WriteRune(r)
		case r == '|' && !inSpan:
			cells = append(cells, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	cells = append(cells, cur.String())
	if strings.HasPrefix(line, "|") && len(cells) > 0 && strings.TrimSpace(cells[0]) == "" {
		cells = cells[1:]
	}
	if strings.HasSuffix(line, "|") && len(cells) > 0 && strings.TrimSpace(cells[len(cells)-1]) == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

// hasText dice si alguna celda de rows tiene texto.
func hasText(rows [][]string) bool {
	for _, row := range rows {
		for _, cell := range row {
			if cell != "" {
				return true
			}
		}
	}
	return false
}

// isInCodeFence detecta si la línea en `index` está dentro de un code fence
// delimitado por "```" (p.ej. ```chart, ```map, ```json, o un fence sin
// lenguaje). Espeja EXACTAMENTE la asimetría open/close que usa el parser
// real (internal/elements/code.go, CodeParser.parseFlexCode): una línea
// SIN fence abierto que empieza con "```" (con o sin tag de lenguaje) abre
// uno; una línea CON fence abierto solo lo cierra si es un "```" EXACTO
// tras trim (parseFlexCode: `strings.TrimSpace(line) == "```"`) — NO
// cualquier línea que empiece con backticks. Un simple toggle por prefix
// match (versión anterior de esta función) trataba erróneamente una línea
// de contenido DENTRO del fence que solo empieza con "```" (p.ej. un
// string JSON que documenta su propia sintaxis con literal "```json" como
// texto) como el cierre, reabriendo la puerta al mismo bug que esta regla
// existe para arreglar — encontrado en code-review, no en el corpus.
func (r *TablesRule) isInCodeFence(lines []string, index int) bool {
	inFence := false
	for i := 0; i < index && i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if inFence {
			if line == "```" {
				inFence = false
			}
			continue
		}
		if strings.HasPrefix(line, "```") {
			inFence = true
		}
	}
	return inFence
}

// isInSpecialBlock detecta si la línea actual está dentro de un bloque especial
func (r *TablesRule) isInSpecialBlock(lines []string, index int) bool {
	// Los code fences (```chart, ```map, ```json, etc.) siempre son bloques
	// especiales: nunca reescribir su contenido como tabla Markdown.
	if r.isInCodeFence(lines, index) {
		return true
	}

	// Buscar hacia atrás para encontrar el inicio de un bloque especial
	for i := index - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])

		// Si encontramos un separador de slides, no estamos en un bloque especial
		if line == "---" {
			return false
		}

		// Detectar inicio de bloques especiales de SlideLang
		if strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>") {
			// Verificar si aún estamos dentro del bloque
			// Los bloques terminan con línea vacía o "---"
			for j := i + 1; j <= index; j++ {
				checkLine := strings.TrimSpace(lines[j])
				if checkLine == "" || checkLine == "---" {
					return false
				}
			}
			return true
		}
	}
	return false
}

// isContainerFence informa si line (ya sin espacios en los extremos) abre o
// cierra un bloque contenedor ":::" — "::: grid", "::: column", ":::note", o
// el ":::" a secas que cierra a cualquiera de ellos.
//
// Esas líneas son frontera de bloque, nunca datos de tabla. Sin este corte,
// una tabla markdown pegada a "::: column" (sin línea en blanco de por medio)
// entraba en la ventana de looksLikeTableData junto con las dos líneas de
// marcadores — que no tienen patrón pero cuentan en `count` sin romper
// `consistentPattern` — y extractTableData partía cada marcador por ":"
// (SplitN) en una fila falsa: "::: grid" → ["", ":: grid"], ":::" → ["", "::"].
// El resultado era una única tabla de nivel slide en lugar de un grid.
func isContainerFence(line string) bool {
	return strings.HasPrefix(line, ":::")
}

// specialBlockLines dice, para cada línea de lines, lo mismo que
// isInSpecialBlock(lines, i), en una sola pasada: el estado de la cerca
// antes de cada línea y, para las etiquetas <<...>>, la última línea "---" o
// <<...>> anterior y si hubo una línea vacía desde ella.
func specialBlockLines(lines []string) []bool {
	out := make([]bool, len(lines))
	inFence := false
	tag, blank := false, false // la última marca es una etiqueta; hubo una línea vacía después
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		// Lo de antes de la línea i: la cerca abierta o, si no, la etiqueta
		// sin una línea vacía o "---" entre ella y la línea i inclusive.
		out[i] = inFence || (tag && !blank && line != "" && line != "---")
		if inFence {
			if line == "```" {
				inFence = false
			}
		} else if strings.HasPrefix(line, "```") {
			inFence = true
		}
		switch {
		case line == "---":
			tag = false
		case strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>"):
			tag, blank = true, false
		case line == "":
			blank = true
		}
	}
	return out
}

// mathBlockLines dice, para cada línea, si es parte de una fórmula en bloque,
// de la línea que la abre a la que la cierra. Calca la apertura y el cierre
// de MathParser (core/internal/elements/math.go) en flex:
//
//   - Una línea que empieza con "$$" abre una fórmula. Si lo que sigue a ese
//     "$$" termina en "$$" (y no es solo "$$"), la fórmula es esa línea; si
//     no, sigue hasta la primera línea que termine en "$$", inclusive, o
//     hasta un "---", que no es de la fórmula, o hasta el final. Con
//     math-source-v1 (literal) el parser no recorta la línea antes de buscar
//     el "$$" de cierre (solo le quita el "\r" de CRLF), y "$$$$" es una
//     fórmula vacía de una línea (MathParser.parseLiteral); la regla hace lo
//     mismo.
//   - "~~~math" (tres o más ~) abre una fórmula que cierra el primer fence
//     de ~, al menos tan largo, inclusive. Sin cierre no es fórmula. El
//     fence de ``` ya lo salta specialBlockLines.
//   - "<<math>>" abre una fórmula que sigue hasta "<<end>>", inclusive, o
//     hasta un "---", que no es de ella, o hasta el final. Puede tener líneas
//     vacías, donde specialBlockLines da por terminada la etiqueta.
//
// Solo es fórmula donde el parser llama a MathParser: al principio de un
// elemento. Un "$$" o un "~~~math" pegado a la línea de un párrafo es texto de
// ese párrafo (TextParser no corta ahí; "<<math>>" sí lo corta), y el cuerpo
// de un bloque ":::" no lee fórmulas (nestedContentParsers no tiene a
// MathParser). Ahí la regla convierte como antes: las líneas que siguen son
// texto o una tabla para el parser, no una fórmula. Donde no es seguro qué
// lee el parser, la regla también convierte como antes: después de un "# ",
// un "---" o un "***" pegados a un párrafo (en una presentación siguen el
// párrafo, en un documento no), después de una línea de siete "#" o más con
// texto (un documento la lee como encabezado de nivel 6, una presentación como
// texto), en una columna "::: column typed" (que sí lee
// fórmulas), después de un ":::" que no cierra su bloque y justo después de
// un "<<end>>" (lo que sigue a una etiqueta hasta la línea vacía es un bloque
// especial).
//
// Los bloques ":::" se siguen en todas las líneas menos en las de una cerca
// de código, también en las que siguen a una etiqueta <<...>>: un ":::" pegado
// al "<<end>>" de un <<chart>> cierra su bloque igual. Una fórmula no abre en
// una línea de un bloque especial (special) ni antes de start (el
// frontmatter).
func mathBlockLines(lines []string, special []bool, start int, literal bool) []bool {
	out := make([]bool, len(lines))
	fence := fenceLines(lines)
	tildeAfter := longestTildeLineAfter(lines)
	para := false    // la línea anterior es de un párrafo
	list := false    // la línea anterior es de una lista, que sigue en un renglón sin marca
	var open []byte  // bloques ":::" abiertos: 'g' un grid, 'c' una columna, 'o' otro
	gridEnd := false // cerró una columna: el grid sigue con otra columna o termina en ":::"
	for i := max(start, 0); i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if fence[i] {
			para, list = false, false
			continue
		}
		if gridEnd {
			// GridParser: después de una columna cerrada, el grid sigue con
			// otra "::: column", cierra con su ":::" o ya terminó.
			switch {
			case line == "":
				continue
			case line == ":::":
				open, gridEnd = open[:len(open)-1], false
				para, list = false, false
				continue
			case containerKind(line) == 'c':
				open, gridEnd = append(open, 'c'), false
				continue
			default:
				open, gridEnd = open[:len(open)-1], false
			}
		}
		if len(open) > 0 {
			top := open[len(open)-1]
			switch {
			case line == ":::":
				open = open[:len(open)-1]
				gridEnd = top == 'c' && len(open) > 0 && open[len(open)-1] == 'g'
				para, list = false, false
			case line == "---":
				// Un ":::note" sin cerrar termina en "---" (SpecialBlockParser);
				// una columna de grid sigue.
				for len(open) > 0 && open[len(open)-1] == 'o' {
					open = open[:len(open)-1]
				}
				para, list = false, false
			case top == 'c' && containerKind(line) == 'c':
				// Otra columna: la anterior termina aquí, sin su ":::".
			case opensContainer(line):
				open = append(open, containerKind(line))
			}
			continue
		}
		if opensContainer(line) {
			open = append(open, containerKind(line))
			para, list = false, false
			continue
		}
		if special[i] {
			para, list = false, false
			continue
		}
		end := -1
		switch {
		case line == "<<math>>":
			end = closeAngleMath(lines, i)
		case para:
		case strings.HasPrefix(line, "$$"):
			end = closeDollarMath(lines, i, literal)
		case tildeMathFence(line) != "":
			if fence := tildeMathFence(line); i+1 < len(lines) && tildeAfter[i+1] >= len(fence) {
				end = closeTildeMath(lines, i, fence)
			}
		}
		if end >= i {
			for j := i; j <= end; j++ {
				out[j] = true
			}
			i = end
			para, list = false, false
			continue
		}
		switch {
		case line == "":
			para, list = false, false
		case para:
			if interruptsParagraph(line) {
				para, list = false, startsListItem(line)
			}
		case startsElement(line):
			list = startsListItem(line)
		case list:
			// Un renglón de la lista sin marca: sigue la lista.
		default:
			para = true
		}
	}
	return out
}

// fenceLines dice, para cada línea, si está dentro de una cerca de código:
// el estado de cerca de specialBlockLines, sin las etiquetas <<...>>.
func fenceLines(lines []string) []bool {
	out := make([]bool, len(lines))
	inFence := false
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		out[i] = inFence
		if inFence {
			inFence = line != "```"
		} else {
			inFence = strings.HasPrefix(line, "```")
		}
	}
	return out
}

// declaresMathSource dice si el frontmatter (las líneas antes del cuerpo)
// declara math-source-v1 en ast_capabilities, en una lista de bloque o entre
// corchetes. El normalizador le pasa a la regla la fuente con su frontmatter.
func declaresMathSource(frontmatter []string) bool {
	inList := false
	for _, raw := range frontmatter {
		line := strings.TrimSpace(raw)
		key, value, isKey := strings.Cut(line, ":")
		switch {
		case inList && strings.HasPrefix(line, "-"):
			if strings.Trim(strings.TrimSpace(line[1:]), `"'`) == "math-source-v1" {
				return true
			}
		case isKey && strings.TrimSpace(key) == "ast_capabilities" && raw == strings.TrimLeft(raw, " \t"):
			value = strings.TrimSpace(value)
			inList = value == ""
			for _, c := range strings.Split(strings.Trim(value, "[]"), ",") {
				if strings.Trim(strings.TrimSpace(c), `"'`) == "math-source-v1" {
					return true
				}
			}
		case line != "" && raw == strings.TrimLeft(raw, " \t"):
			inList = false
		}
	}
	return false
}

// opensContainer dice si line abre un bloque ":::" que cierra un ":::" a
// secas: ":::note", "::: grid", ":::code-group". Un ":::tipo ... :::" en una
// sola línea ya se cerró.
func opensContainer(line string) bool {
	if !strings.HasPrefix(line, ":::") || strings.TrimSpace(line[3:]) == "" {
		return false
	}
	rest, closed := strings.CutSuffix(line[3:], ":::")
	return !closed || (rest != "" && !strings.HasSuffix(rest, " "))
}

// containerKind dice qué bloque ":::" abre line: 'g' un "::: grid", 'c' una
// "::: column" (también "::: column typed", que sí lee fórmulas: ahí la regla
// convierte como antes), 'o' cualquier otro, y 0 si no abre ninguno.
func containerKind(line string) byte {
	if !opensContainer(line) {
		return 0
	}
	name := strings.TrimSpace(line[3:])
	switch {
	case name == "grid" || strings.HasPrefix(name, "grid "):
		return 'g'
	case name == "column" || strings.HasPrefix(name, "column "):
		return 'c'
	}
	return 'o'
}

// interruptsParagraph dice si line corta un párrafo en los dos dialectos:
// TextParser.isOtherElementType (una etiqueta <<...>>, "## ", un bloque
// ":::", una directiva, una viñeta, una cerca de código, una imagen sola, una
// fila de tabla), un encabezado de nivel 3 a 6 con texto
// (flexSubsectionHeadingPrefix) y una lista que empieza en 1
// (isStartOfNumberedList). Un "# ", un "---" y un "***" cortan el párrafo
// solo en un documento, y la regla no sabe cuál es: los deja en el párrafo.
func interruptsParagraph(line string) bool {
	switch {
	case strings.HasPrefix(line, "<<") && strings.Contains(line, ">>"),
		strings.HasPrefix(line, "## "),
		strings.HasPrefix(line, ":::"),
		strings.HasPrefix(line, "@"),
		strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "), strings.HasPrefix(line, "+ "),
		strings.HasPrefix(line, "```"),
		elements.IsMarkdownImageLine(line),
		strings.HasPrefix(line, "|") && strings.Count(line, "|") >= 2,
		headingLevel(line) >= 3:
		return true
	}
	digits, _, ok := orderedNumber(line)
	return ok && strings.TrimLeft(digits, "0") == "1"
}

// startsElement dice si line, después de una línea vacía o de otro elemento,
// es de un elemento y no el principio de un párrafo: lo que corta un párrafo,
// un encabezado con texto ("# " a "###### "), una cita, una lista (numerada,
// de hasta dos dígitos, como PointsParser.CanParse), un "---" o un thematic
// break ("***", "___", "* * *").
func startsElement(line string) bool {
	return interruptsParagraph(line) || startsListItem(line) || headingLevel(line) > 0 ||
		strings.HasPrefix(line, ">") || line == "---" || isThematicBreak(line)
}

// startsListItem dice si line abre un renglón de una lista para
// PointsParser.CanParse: una viñeta ("- ", "* ", "+ ", que no sea un thematic
// break) o un número de uno o dos dígitos con "." o ")" y un espacio.
func startsListItem(line string) bool {
	if isThematicBreak(line) {
		return false
	}
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ") {
		return true
	}
	digits, _, ok := orderedNumber(line)
	return ok && len(digits) <= 2
}

// headingLevel da el nivel de un encabezado Markdown de uno a seis "#" con
// espacio o tab y texto después ("#1 en ventas", "##Resumen" y "#etiqueta"
// son texto), o 0.
func headingLevel(line string) int {
	n := 0
	for n < len(line) && line[n] == '#' {
		n++
	}
	if n == 0 || n > 6 || n >= len(line) || (line[n] != ' ' && line[n] != '\t') || strings.TrimSpace(line[n:]) == "" {
		return 0
	}
	return n
}

// orderedNumber es la función del mismo nombre de core/internal/elements
// (points.go): los dígitos y la marca de un renglón "12. x" o "12) x".
func orderedNumber(line string) (string, string, bool) {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) || (line[i] != '.' && line[i] != ')') || line[i+1] != ' ' {
		return "", "", false
	}
	return line[:i], line[i : i+1], true
}

// isThematicBreak es la función del mismo nombre de core/internal/elements
// (text.go): tres o más "*" o "_" iguales, con espacios o tabs entre ellos.
func isThematicBreak(line string) bool {
	if len(line) < 3 {
		return false
	}
	var marker rune
	count := 0
	for _, r := range line {
		switch r {
		case ' ', '\t':
			continue
		case '*', '_':
			if marker == 0 {
				marker = r
			} else if r != marker {
				return false
			}
			count++
		default:
			return false
		}
	}
	return count >= 3
}

// closeDollarMath da la última línea del bloque $$ que abre lines[start]:
// MathParser.parseDollarForm o, con math-source-v1, parseLiteral.
func closeDollarMath(lines []string, start int, literal bool) int {
	if literal {
		// parseLiteral: el "\r" de CRLF es del final de la línea.
		rest := strings.TrimSuffix(strings.TrimPrefix(strings.TrimLeft(lines[start], " \t"), "$$"), "\r")
		if strings.HasSuffix(rest, "$$") && len(rest) >= 2 {
			return start
		}
	} else if rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[start]), "$$")); strings.HasSuffix(rest, "$$") && rest != "$$" {
		return start
	}
	end := start
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if line == "---" {
			break
		}
		end = j
		if literal && (line == "$$" || strings.HasSuffix(strings.TrimSuffix(lines[j], "\r"), "$$")) || !literal && strings.HasSuffix(line, "$$") {
			break
		}
	}
	return end
}

// closeAngleMath da la última línea del bloque <<math>> que abre lines[start]
// (MathParser.parseAngleForm en flex).
func closeAngleMath(lines []string, start int) int {
	end := start
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if line == "---" {
			break
		}
		end = j
		if line == "<<end>>" {
			break
		}
	}
	return end
}

// tildeMathFence es mathFenceOpening (core/internal/elements/math.go) para
// un fence de ~: el fence de apertura si line abre un ~~~math, y "" si no.
func tildeMathFence(line string) string {
	n := 0
	for n < len(line) && line[n] == '~' {
		n++
	}
	if n < 3 || strings.TrimSpace(line[n:]) != "math" {
		return ""
	}
	return line[:n]
}

// longestTildeLineAfter da, para cada línea i, el largo de la línea más larga
// hecha solo de ~ desde i hasta el final: un ~~~math abierto en i-1 tiene
// cierre si ese largo alcanza el de su fence. Sin esto, cada ~~~math sin
// cierre recorría el resto del documento.
func longestTildeLineAfter(lines []string) []int {
	out := make([]int, len(lines)+1)
	for i := len(lines) - 1; i >= 0; i-- {
		out[i] = out[i+1]
		if line := strings.TrimSpace(lines[i]); line != "" && strings.Trim(line, "~") == "" && len(line) > out[i] {
			out[i] = len(line)
		}
	}
	return out
}

// closeTildeMath da la línea que cierra el ~~~math que abre lines[start]
// (MathParser.parseFenceForm), o -1 si no hay cierre y no es fórmula.
func closeTildeMath(lines []string, start int, fence string) int {
	for j := start + 1; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		if len(line) >= len(fence) && strings.Trim(line, "~") == "" {
			return j
		}
	}
	return -1
}

// firstMarked da la primera línea de [from, to) marcada en marks, o -1.
func firstMarked(marks []bool, from, to int) int {
	for i := from; i < to && i < len(marks); i++ {
		if marks[i] {
			return i
		}
	}
	return -1
}

// looksLikeTableData verifica si una serie de líneas parece datos de tabla
func (r *TablesRule) looksLikeTableData(lines []string, startIndex int) bool {
	// Verificar que no estamos dentro de un bloque especial
	if r.isInSpecialBlock(lines, startIndex) {
		return false
	}
	return r.looksLikeTableRows(lines, startIndex)
}

// looksLikeTableRows es looksLikeTableData para una línea que ya se sabe que
// no está dentro de un bloque especial.
func (r *TablesRule) looksLikeTableRows(lines []string, startIndex int) bool {
	// Verificar si ya es una tabla Markdown bien formada
	currentLine := strings.TrimSpace(lines[startIndex])
	if strings.HasPrefix(currentLine, "|") && strings.HasSuffix(currentLine, "|") {
		// Es una tabla Markdown, verificar si está bien formada
		nextIndex := startIndex + 1
		if nextIndex < len(lines) {
			nextLine := strings.TrimSpace(lines[nextIndex])
			// Si la siguiente línea es un separador, es una tabla Markdown válida
			if strings.Contains(nextLine, "---") || strings.Contains(nextLine, ":-:") ||
				strings.Contains(nextLine, ":--") || strings.Contains(nextLine, "--:") {
				return false // Es una tabla Markdown válida, no procesar
			}
		}
	}

	// Verificar contexto adicional - no procesar si parece configuración
	if startIndex > 0 {
		prevLine := strings.TrimSpace(lines[startIndex-1])
		// No procesar si la línea anterior parece una clave de configuración
		if strings.HasSuffix(prevLine, ":") && !strings.Contains(prevLine, " ") {
			return false
		}
	}

	count := 0
	patternCount := 0
	consistentPattern := true
	var firstPattern string

	for i := startIndex; i < len(lines) && count < 5; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || line == "---" || isContainerFence(line) {
			break
		}

		// Si es una lista simple con bullets, NO es tabla
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") ||
			strings.HasPrefix(line, "+ ") || strings.HasPrefix(line, "#") {
			return false
		}

		// No procesar arrays JSON-like
		if strings.HasPrefix(line, "[") || strings.HasPrefix(line, "]") ||
			strings.Contains(line, "[\"") || strings.Contains(line, "\",") {
			return false
		}

		// Detectar y validar el patrón
		currentPattern := r.detectLinePattern(line)
		if currentPattern != "" {
			if firstPattern == "" {
				firstPattern = currentPattern
			}
			if currentPattern == firstPattern {
				patternCount++
			} else {
				consistentPattern = false
			}
		}

		count++
	}

	// Requerir al menos 3 líneas con patrones consistentes
	return count >= 3 && patternCount >= 3 && consistentPattern
}

// detectLinePattern detecta el patrón de separación en una línea
func (r *TablesRule) detectLinePattern(line string) string {
	// Contar delimitadores
	pipeCount := strings.Count(line, "|")
	tabCount := strings.Count(line, "\t")
	colonCount := strings.Count(line, ":")

	// Priorizar pipes (más común en tablas). Issue #174: exigir "|" inicial,
	// igual que TableParser.CanParse (core/internal/elements/table.go) y
	// TextParser.isOtherElementType — sin esto, 3+ líneas de prosa seguidas
	// con 2+ "|" cada una (p. ej. varios renglones de "**A:** 1 | **B:** 2")
	// se reescribían en una tabla markdown falsa antes de que el parser
	// corriera.
	if strings.HasPrefix(line, "|") && pipeCount >= 2 {
		return "pipe"
	}
	// Tabs también son comunes
	if tabCount >= 2 {
		return "tab"
	}
	// Solo aceptar dos puntos si parece key:value consistente
	if colonCount == 1 && r.classifier.LooksLikeKeyValuePair(line) &&
		!r.classifier.LooksLikeDescriptiveText(line) {
		// Verificar que no sea código o definición
		if !strings.Contains(line, "//") && !strings.Contains(line, "=>") &&
			!strings.Contains(line, "->") && !strings.Contains(line, "function") &&
			!strings.Contains(line, "var") && !strings.Contains(line, "let") {
			return "colon"
		}
	}

	return ""
}

// extractTableData extrae datos de tabla de las líneas
func (r *TablesRule) extractTableData(lines []string, startIndex int) ([][]string, int) {
	var tableData [][]string
	consumed := 0

	for i := startIndex; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || isContainerFence(line) {
			break
		}

		var row []string
		// Separar por diferentes delimitadores
		if strings.Contains(line, "|") {
			row = strings.Split(line, "|")
			// Limpiar celdas vacías de los extremos (típico en tablas Markdown)
			if len(row) > 0 && strings.TrimSpace(row[0]) == "" {
				row = row[1:]
			}
			if len(row) > 0 && strings.TrimSpace(row[len(row)-1]) == "" {
				row = row[:len(row)-1]
			}
		} else if strings.Contains(line, "\t") {
			row = strings.Split(line, "\t")
		} else if strings.Contains(line, ":") {
			row = strings.SplitN(line, ":", 2)
		} else {
			break
		}

		// Limpiar espacios
		for j := range row {
			row[j] = strings.TrimSpace(row[j])
		}

		tableData = append(tableData, row)
		consumed++

		if consumed >= 10 { // Límite de seguridad
			break
		}
	}

	return tableData, consumed
}

// convertToMarkdownTable convierte datos a tabla Markdown
func (r *TablesRule) convertToMarkdownTable(data [][]string) string {
	if len(data) == 0 {
		return ""
	}

	// Determinar número de columnas
	maxCols := 0
	for _, row := range data {
		if len(row) > maxCols {
			maxCols = len(row)
		}
	}

	if maxCols < 2 {
		return "" // No vale la pena hacer tabla
	}

	var result strings.Builder

	// Header row (primera fila)
	result.WriteString("|")
	for i := 0; i < maxCols; i++ {
		if i < len(data[0]) {
			result.WriteString(" " + data[0][i] + " |")
		} else {
			result.WriteString("   |")
		}
	}
	result.WriteString("\n")

	// Separator row
	result.WriteString("|")
	for i := 0; i < maxCols; i++ {
		result.WriteString("---|")
	}
	result.WriteString("\n")

	// Data rows
	for i := 1; i < len(data); i++ {
		result.WriteString("|")
		for j := 0; j < maxCols; j++ {
			if j < len(data[i]) {
				result.WriteString(" " + data[i][j] + " |")
			} else {
				result.WriteString("   |")
			}
		}
		result.WriteString("\n")
	}

	return result.String()
}

func (r *TablesRule) Description() string {
	return "Convierte listas estructuradas en tablas Markdown cuando es apropiado"
}

func (r *TablesRule) Priority() int {
	return 5
}

func (r *TablesRule) Category() base.RuleCategory {
	return base.CategoryEnhancement
}
