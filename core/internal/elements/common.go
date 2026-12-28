// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package elements

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/internal/fence"
	"go.ziradocs.com/core/v2/internal/htmlcomment"
	"go.ziradocs.com/core/v2/util"
)

// ElementType representa los tipos de elementos que pueden ser parseados
type ElementType int

const (
	ElementTypeText ElementType = iota
	ElementTypePoints
	ElementTypeCode
	ElementTypeImage
	ElementTypeTable
	ElementTypeSpecialBlock
	ElementTypeMermaid
	ElementTypeChart
	ElementTypeMap
	ElementTypeDirective
	ElementTypeUnknown
)

// ParseContext proporciona contexto para el parsing de elementos
type ParseContext struct {
	ContentMarkdown bool   // explicit fragment context; never a document boundary policy
	Mode            string // "strict" or "flex"
	ListStart       bool
	MathSource      bool
	NestedListTypes bool // explicit ast_capabilities source opt-in
	CurrentLine     int
	Logger          util.Logger // Logger interface for structured logging
	Lines           []string

	// SlideHeadings dice que `SECTION "Texto"` es un encabezado de subsección
	// en este cuerpo strict (el de un SLIDE). Solo lo consulta TextParser,
	// para el aviso de un TEXT sin cuerpo que absorbe un elemento (TEXT002).
	SlideHeadings bool

	// LineOffset son las líneas del archivo que preceden a Lines[0]: el
	// frontmatter que quien construyó el parser ya separó. 0 cuando Lines
	// es el archivo entero (#245).
	LineOffset int

	// HeadingAnchor, si no es nil, deduplica el anchor de un encabezado
	// dentro del alcance que el caller decida (hoy: un deck completo de
	// slidelang, vía FlexParser.uniqueHeadingAnchor). HeadingParser lo usa
	// para los encabezados que reconoce DENTRO de contenido anidado
	// (":::bloque", en el futuro una columna de grid) — el único lugar
	// donde este registry produce encabezados hoy, porque a nivel top
	// FlexParser/DocumentFlexParser interceptan "#"/"##" ANTES de llegar al
	// registry (ver flex.go/document_flex.go) y nunca llaman a
	// registry.Parse para esas líneas.
	//
	// nil (el default) cae a elements.DeriveAnchor sin deduplicar — el
	// mismo comportamiento que DocumentFlexParser ya tiene hoy a nivel top
	// (ningún dialecto de documento deduplica anchors todavía; agregarlo
	// es una decisión de producto aparte, no un efecto colateral de poder
	// anidar encabezados). Solo FlexParser fija este campo, porque solo
	// slidelang tiene el estado de deduplicación por deck (C31: un parser
	// de headings sin ese estado duplicaría ids dentro del mismo deck).
	HeadingAnchor func(text string) string

	// TypedColumnBody parsea el cuerpo de una columna strict tipada
	// (`<<column typed>>`, issue #373) con la gramática del cuerpo de un
	// SLIDE. lines ya viene dedentado respecto del marcador de la columna y
	// lineOffset es la línea del archivo que precede a lines[0], para que las
	// posiciones de los elementos sean las reales (el ligado de node-id es por
	// línea). Lo fija strictBody: el parser de elementos strict vive en
	// core/parser, que este paquete no puede importar. nil en los contextos
	// que no lo proveen (el grid reporta entonces un error en vez de perder
	// el cuerpo).
	TypedColumnBody func(lines []string, lineOffset int) ([]ast.Element, []diagnostics.Diagnostic)

	// DocumentHeadings lo fija DocumentFlexParser: en un documento, un
	// encabezado ATX de CUALQUIER nivel (`#`..`######`) interrumpe un
	// párrafo, como en CommonMark. `#` abre una sección y `##` una
	// subsección, así que TextParser tiene que cortar antes de ellos en vez
	// de tragárselos como texto. En slidelang `#`/`##` a media prosa siguen
	// siendo texto (solo `###`+ corta, issue #194): por eso es opt-in.
	DocumentHeadings bool

	// FootnoteDefinitions lo fijan los parsers de documentos para el cuerpo
	// de una sección: ahí `[^x]: texto` es la definición de una nota y va en
	// su propio TextElement (ver internal/footnote). En una presentación, y
	// dentro de un ":::bloque" o de una columna, esa línea es texto como
	// cualquier otra y queda en false.
	FootnoteDefinitions bool

	// DocumentMarkdown lo fijan los parsers de documentos: el cuerpo se lee como
	// Markdown común donde una presentación conserva la lectura que ya tenía.
	// Vale también dentro de un bloque o de una columna.
	DocumentMarkdown bool

	// footnoteBody lo fija TextParser al leer un párrafo de una nota después
	// del primero: ese párrafo no abre otra nota aunque empiece con `[^x]:`.
	footnoteBody bool

	// endsFootnote lo fija una lista al leer una nota pegada a ella (ver
	// notesInList): dice qué línea pegada a la nota sigue la lista.
	endsFootnote func(line string) bool

	// MathIndex lo comparten las láminas o secciones de un parser flex: dónde
	// cierra o se detiene una fórmula de flex abierta (ver MathIndex). Nil:
	// MathParser arma uno para Lines.
	MathIndex *MathIndex

	// FenceIndex lo comparten, igual, las láminas o secciones de un parser
	// flex: dónde cierra cada cerca de código (ver fence.Index). Nil: el
	// primer parser que lo necesita arma uno para Lines.
	FenceIndex *fence.Index

	// CommentIndex lo comparten las secciones de un documento: dónde se cierra
	// cada comentario HTML (ver commentAt). Nil: se arma uno para Lines.
	CommentIndex *htmlcomment.Index

	// RuleLines son las líneas de un documento que dicen "---" y el autor
	// escribió como una raya ("***", ver RuleSeparator): pegadas a un párrafo
	// lo terminan, pero no lo hacen título.
	RuleLines map[int]bool

	// SlideBoundaries lo fija strictBody en el cuerpo de un SLIDE de una
	// presentación strict: ahí el separador de láminas también abre la lámina
	// siguiente con un SLIDE sangrado menos de dos espacios o seguido de otro
	// espacio Unicode (ver OpensStrictBlock). Para un elemento de cuerpo
	// delimitado (DelimitedBody) queda en false mientras su cuerpo cierre. En
	// un documento, en el cuerpo de una columna tipada y en flex queda en
	// false.
	SlideBoundaries bool
}

// nested es el contexto del cuerpo de un bloque o de una columna: el mismo,
// sin definiciones de notas (ver FootnoteDefinitions).
func (c *ParseContext) nested() *ParseContext {
	if !c.FootnoteDefinitions {
		return c
	}
	inner := *c
	inner.FootnoteDefinitions = false
	return &inner
}

// IsBlockBoundary es el límite de bloque strict de este contexto: lo que el
// separador del dialecto lee como el SLIDE o SECTION siguiente (ver
// OpensStrictBlock).
func (c *ParseContext) IsBlockBoundary(rawLine string) bool {
	return OpensStrictBlock(rawLine, c.SlideBoundaries)
}

// Position traduce un índice 0-based dentro de ctx.Lines a una posición
// 1-based relativa al ARCHIVO completo, sumando LineOffset. Es el único
// constructor de posiciones permitido en este paquete — un
// diagnostics.NewPosition directo en un ElementParser volvería a contar
// desde el cuerpo en vez de desde el archivo (#245; ver
// position_offset_guard_test.go en core/parser).
func (ctx *ParseContext) Position(lineIndex int) diagnostics.Position {
	return diagnostics.NewPosition(ctx.LineOffset+lineIndex+1, 1)
}

// ParseResult encapsula el resultado del parsing de un elemento
type ParseResult struct {
	Element       ast.Element
	ConsumedLines int
	Error         error

	// Diagnostics permite a un ElementParser reportar problemas de contenido
	// (JSON embebido malformado, etc.) sin abortar el build: a diferencia de
	// Error (que los parsers de nivel superior siempre envuelven como
	// severidad Error), estos diagnósticos conservan la severidad que el
	// ElementParser les asigne (típicamente Warning).
	Diagnostics []diagnostics.Diagnostic

	// Unclosed lo fija un parser de cuerpo delimitado (DelimitedBody) cuando
	// el cuerpo no llegó a su propio cierre (`<<end>>`, `:::`, `@enduml`…):
	// terminó en el fin de las líneas, en un `---`, en un límite de bloque
	// (ctx.IsBlockBoundary) o, en un `<<quiz>>`, `<<poll>>` o `<<metric>>`, por
	// sangría.
	Unclosed bool

	// Trailing es un elemento que sigue a Element en su última línea: el
	// texto después del "$$" que cierra una fórmula de una línea
	// ("$$E = mc^2$$."). ConsumedLines cuenta las líneas de los dos. Quien
	// recibe el resultado agrega los dos, en ese orden (ver Elements).
	Trailing ast.Element

	// HeadingLevel, si no es 0, dice que Element es el texto de un título
	// subrayado de un documento: 1 con ===, 2 con ---. ConsumedLines cuenta el
	// subrayado. Sólo lo da el cuerpo de una sección flex.
	HeadingLevel int

	// Rest son los demás elementos que salen de estas líneas en un documento
	// con definiciones de notas: las de un TEXT strict, cada una su propio
	// elemento (ver ParseContext.FootnoteDefinitions), y las que van pegadas
	// a una lista flex (ver notesInList). ConsumedLines cuenta las líneas de
	// todos.
	Rest []ast.Element

	// tail son las líneas consumidas después del último item de una lista (ver
	// notesInList).
	tail int
}

// Elements da Element, Trailing si lo hay y Rest, en ese orden.
func (r *ParseResult) Elements() []ast.Element {
	out := []ast.Element{r.Element}
	if r.Trailing != nil {
		out = append(out, r.Trailing)
	}
	return append(out, r.Rest...)
}

// DelimitedBody lo implementa un ElementParser cuyo cuerpo tiene un final
// propio: un cierre explícito (`<<math>>`, `<<plantuml>>`, `<<chart>>`,
// `<<grid>>`, `<<quiz>>`, `<<poll>>`, `<<metric>>`, un bloque `:::` y
// `:::code-group`) o la sangría de un cuerpo literal (CODE y `<<mermaid>>`,
// que nunca quedan Unclosed). Dentro de ese cuerpo una línea es contenido,
// diga lo que diga, y el límite es solo el de columna 0: strictBody lo lee
// con SlideBoundaries en false. Si el cuerpo tomó una línea que el separador
// de láminas lee como SLIDE y no cierra (ParseResult.Unclosed), o su cierre es
// el de un elemento que abre después de esa línea (el <<end>> de un <<chart>>
// de la lámina de abajo), lo vuelve a leer con SlideBoundaries, para que no
// se trague la lámina.
//
// Un ElementParser sin DelimitedBody (TEXT, POINTS, CHECKLIST, IMAGE, TABLE,
// QUOTE, `@notes`…) se lee siempre con SlideBoundaries: su cuerpo no tiene
// otro final que el elemento o la lámina siguiente.
type DelimitedBody interface {
	ElementParser
	delimitedBody()
}

// LineError es el Error de un ElementParser que es de una línea interna del
// elemento (un marcador de <<map>> sin coordenadas, una línea de un <<math>>
// literal sin la sangría estructural), no de la línea donde abre.
//
// Sin la línea, quien recibe el ParseResult no tiene otra que anclar el
// error en la apertura del elemento, y el autor busca la falla en la línea
// equivocada. El error sigue yendo por ParseResult.Error, no por
// Diagnostics: cada consumidor decide su severidad (un error en el cuerpo de
// un SLIDE o una sección, el aviso SPECIAL003 dentro de un bloque ":::") y
// alguno corta con él (un fragmento de contenido), así que pasarlo a
// Diagnostics le cambiaría la severidad o el AST a alguno.
//
// Line y End son índices en el ctx.Lines que recibió el parser; End es la
// última línea del tramo cuando el error cubre varias (End <= Line si es
// una sola). El texto es el de Err, sin número de línea.
type LineError struct {
	Err  error
	Line int
	End  int
}

func (e *LineError) Error() string { return e.Err.Error() }

func (e *LineError) Unwrap() error { return e.Err }

// errorAtLine envuelve err (si no es nil) con la línea i de ctx.Lines.
func errorAtLine(err error, i int) error {
	if err == nil {
		return nil
	}
	return &LineError{Err: err, Line: i, End: i}
}

// ErrorLines dice a qué líneas de ctx.Lines apunta el Error de un
// ParseResult: las de su LineError, o la línea opening (donde abre el
// elemento) si el error no trae una. end es la última línea del tramo; vale
// line si el error es de una sola.
func ErrorLines(err error, opening int) (line, end int) {
	var le *LineError
	if errors.As(err, &le) && le.Line >= 0 {
		if le.End > le.Line {
			return le.Line, le.End
		}
		return le.Line, le.Line
	}
	return opening, opening
}

// ErrorDiagnostic arma el diagnóstico de severidad Error del Error de un
// ParseResult, con la posición de la línea a la que apunta (ErrorLines) y,
// si cubre un tramo, su EndPosition. opening es la línea (índice en
// ctx.Lines) donde abre el elemento, para un error sin línea propia.
func (ctx *ParseContext) ErrorDiagnostic(err error, opening int, source string) diagnostics.Diagnostic {
	line, end := ErrorLines(err, opening)
	d := diagnostics.NewError(err.Error(), ctx.Position(line), source)
	if end > line {
		d = d.WithEndPosition(ctx.Position(end))
	}
	return d
}

// fenceIndex da el fence.Index de ctx.Lines (se arma la primera vez).
func (ctx *ParseContext) fenceIndex() *fence.Index {
	if ctx.FenceIndex == nil {
		ctx.FenceIndex = fence.NewIndex()
	}
	return ctx.FenceIndex
}

// fenceAt dice si ctx.Lines[i] abre una cerca de código con la regla de
// internal/fence (una de tildes, solo si cierra), y dónde termina: end es la
// línea que la cierra (closed en true) o la última línea.
func (ctx *ParseContext) fenceAt(i int) (f fence.Fence, end int, closed, ok bool) {
	ix := ctx.fenceIndex()
	if f, ok = ix.At(ctx.Lines, i); !ok {
		return fence.Fence{}, 0, false, false
	}
	end, closed, _ = ix.End(ctx.Lines, i, f)
	return f, end, closed, true
}

// fenceBody son las líneas entre la apertura de una cerca en start y end
// (lo que devolvió fenceAt), y cuántas líneas ocupa el bloque entero.
func (ctx *ParseContext) fenceBody(start, end int, closed bool) (body []string, consumed int) {
	stop, consumed := len(ctx.Lines), len(ctx.Lines)-start
	if closed {
		stop, consumed = end, end-start+1
	}
	return append([]string(nil), ctx.Lines[start+1:stop]...), consumed
}

// commentAt dice si en un documento ctx.Lines[i] abre un comentario HTML de
// bloque, y en qué línea termina. Lo que hay adentro no se lee.
func (ctx *ParseContext) commentAt(i int) (end int, ok bool) {
	if !ctx.DocumentMarkdown || !htmlcomment.Opens(strings.TrimSpace(ctx.Lines[i])) {
		return 0, false
	}
	if ctx.CommentIndex == nil {
		ctx.CommentIndex = &htmlcomment.Index{}
	}
	return ctx.CommentIndex.Block(ctx.Lines, i)
}

// Comment es el comentario HTML de bloque que empieza en ctx.Lines[i], tal como
// se escribió, y las líneas que ocupa, o nil si ahí no hay ninguno.
func (ctx *ParseContext) Comment(i int) (*ast.TextElement, int) {
	end, ok := ctx.commentAt(i)
	if !ok {
		return nil, 0
	}
	return ast.NewTextElement(ctx.Position(i), htmlcomment.Text(ctx.Lines[i:end+1])), end - i + 1
}

// lookaheadParser lo implementa un ElementParser que no decide con su línea
// sola: una cerca de tildes abre un bloque solo si cierra más abajo.
type lookaheadParser interface {
	canParseAt(ctx *ParseContext, i int) bool
}

// canParseAt es parser.CanParse para ctx.Lines[i], con las líneas de abajo
// si el parser las necesita (lookaheadParser).
func canParseAt(parser ElementParser, ctx *ParseContext, i int) bool {
	if lp, ok := parser.(lookaheadParser); ok {
		return lp.canParseAt(ctx, i)
	}
	return parser.CanParse(ctx.Lines[i], ctx.Mode)
}

// tildeFenceCloses dice si ctx.Lines[i] abre una cerca de tildes que cierra más
// abajo, o si no es una cerca de tildes (entonces decide
// CanParse).
func tildeFenceCloses(ctx *ParseContext, i int) bool {
	f, ok := fence.Open(strings.TrimSpace(ctx.Lines[i]))
	if !ok || f.Char != '~' {
		return true
	}
	return ctx.fenceIndex().Close(ctx.Lines, i, f) >= 0
}

// ElementParser define la interfaz común para parsers de elementos
type ElementParser interface {
	// CanParse determina si este parser puede manejar la línea dada
	CanParse(line string, mode string) bool

	// Parse parsea el elemento comenzando desde las líneas dadas
	Parse(ctx *ParseContext, startIndex int) *ParseResult
}

// Registry mantiene todos los parsers de elementos registrados
type Registry struct {
	parsers []ElementParser
}

// NewRegistry crea un nuevo registro de parsers
func NewRegistry() *Registry {
	return &Registry{
		parsers: make([]ElementParser, 0),
	}
}

// Register añade un parser al registro
func (r *Registry) Register(parser ElementParser) {
	r.parsers = append(r.parsers, parser)
}

// Parse intenta parsear un elemento usando todos los parsers registrados
func (r *Registry) Parse(ctx *ParseContext, startIndex int) *ParseResult {
	if startIndex >= len(ctx.Lines) {
		return &ParseResult{
			Element:       nil,
			ConsumedLines: 0,
			Error:         nil,
		}
	}

	line := ctx.Lines[startIndex]

	if comment, n := ctx.Comment(startIndex); comment != nil {
		return &ParseResult{Element: comment, ConsumedLines: n}
	}

	// Intentar con cada parser registrado
	for _, parser := range r.parsers {
		points, isPoints := parser.(*PointsParser)
		if ctx.ListStart && isPoints && (points.isListItem(strings.TrimSpace(line)) || malformedPointMarker(strings.TrimSpace(line))) {
			return parser.Parse(ctx, startIndex)
		}
		if canParseAt(parser, ctx, startIndex) {
			return parser.Parse(ctx, startIndex)
		}
	}

	// Si ningún parser especializado puede manejarlo, crear elemento de texto por defecto
	return &ParseResult{
		Element:       nil,
		ConsumedLines: 0,
		Error:         nil,
	}
}

// GetDefaultRegistry retorna un registro con todos los parsers estándar
func GetDefaultRegistry() *Registry {
	registry := NewRegistry()

	// Registrar parsers en orden de prioridad (más específicos primero)
	registry.Register(&MathParser{}) // Ecuaciones LaTeX (issue #239-B) — prefijo <<math>>/$$ inequívoco
	registry.Register(&MermaidParser{})
	registry.Register(&PlantUMLParser{}) // PlantUML diagrams (UML-focused)
	registry.Register(&ChartParser{})
	registry.Register(&MediaParser{}) // Audio/video embebido (issue #21) — mismo estilo de marcador que ChartParser
	registry.Register(&MapParser{})
	registry.Register(&QuizParser{}) // <<quiz>>/<<poll>> (issue #198) — tags exactos, sin atributos
	registry.Register(&PollParser{})
	registry.Register(&MetricParser{})
	registry.Register(&CodeGroupParser{})
	registry.Register(&CodeParser{})
	registry.Register(&GridParser{}) // Grid layout parser debe ir ANTES que SpecialBlockParser
	registry.Register(&SpecialBlockParser{})
	registry.Register(&DirectiveParser{})
	registry.Register(&ImageParser{})
	registry.Register(&TableParser{})
	registry.Register(&QuoteParser{})     // Citas en bloque
	registry.Register(&ChecklistParser{}) // Listas de tareas con checkboxes
	registry.Register(&PointsParser{})
	registry.Register(&TextParser{}) // TextParser debe ir al final como fallback

	return registry
}

// IsJustASeparator determina si una línea de "cierre" (p. ej. ":::") en el
// índice i es en realidad solo un separador entre sub-bloques repetidos —
// si el próximo contenido no-trivial es un nuevo sub-bloque que empieza con
// subBlockPrefix — en vez del cierre real del bloque padre. Necesario
// porque el marcador de cierre de un sub-bloque (columna, tab, step, etc.)
// y el del bloque padre comparten la misma sintaxis a secas (":::") — sin
// este lookahead, un parser confundiría el cierre de un sub-bloque
// intermedio con el cierre del bloque entero, perdiendo los sub-bloques
// siguientes (issue #57 — extraído del bug de doble-avance encontrado en
// GridParser.Parse, issue #9: sin línea en blanco entre el ":::" de cierre
// de una columna y el "::: column" siguiente, el parser perdía columnas
// completas).
//
// El lookahead se detiene (retorna false) al toparse con closingMarker de
// nuevo, o con cualquier línea que empiece con alguno de blockTerminators
// (p. ej. "SLIDE ") — cualquiera de los dos indica que no queda otro
// sub-bloque antes del fin real del bloque padre.
func IsJustASeparator(lines []string, i int, subBlockPrefix, closingMarker string, blockTerminators ...string) bool {
	return IsJustASeparatorFunc(lines, i, func(next string) bool {
		return strings.HasPrefix(next, subBlockPrefix)
	}, closingMarker, blockTerminators...)
}

// IsJustASeparatorFunc es IsJustASeparator con el sub-bloque reconocido por
// opensSubBlock (que recibe la línea recortada) en vez de por un prefijo: la
// columna de un grid flex se abre con "::: column" o con ":::column"
// (isFlexColumnOpen).
func IsJustASeparatorFunc(lines []string, i int, opensSubBlock func(string) bool, closingMarker string, blockTerminators ...string) bool {
	for j := i + 1; j < len(lines); j++ {
		next := strings.TrimSpace(lines[j])
		if opensSubBlock(next) {
			return true
		}
		if next == closingMarker {
			return false
		}
		for _, term := range blockTerminators {
			if strings.HasPrefix(next, term) {
				return false
			}
		}
	}
	return false
}

// strictTopLevelKeywords son las palabras clave que abren un bloque strict de
// nivel superior: "SLIDE" en slidelang, "SECTION" en doclang. Ver
// IsStrictBlockBoundary.
var strictTopLevelKeywords = []string{"SLIDE", "SECTION"}

// IsStrictBlockBoundary reporta si rawLine (SIN trim) abre un bloque strict de
// nivel superior — "SLIDE " (slidelang) o "SECTION " (doclang), en columna 0,
// sin sangría, con frontera de palabra tras el keyword ("SLIDEfoo"/
// "SECTIONfoo" no cuentan — mismo motivo que startsSectionKeyword en
// parser/document_strict.go, issue #45: un HasPrefix pelado los aceptaría
// pese a no ser el keyword real, y el caller los re-despacharía sin fin).
//
// Se chequea la línea cruda a propósito: es la sangría, no las palabras, lo
// que distingue un límite real de contenido indentado que casualmente
// empieza con esas palabras (una columna de grid, una fila de datos de
// chart...). Cualquier parser strict de bloque delimitado que no tenga un
// marcador de cierre obligatorio en cada línea (chart, math, plantuml)
// necesita este chequeo para no tragarse el bloque siguiente cuando el
// autor omite el cierre (issue #107).
//
// Es la parte de columna 0 del límite de bloque. Un parser con ParseContext
// pregunta ctx.IsBlockBoundary (OpensStrictBlock), que en el cuerpo de un
// SLIDE agrega lo demás que el separador de láminas lee como SLIDE; esta
// función sola queda para los que leen líneas sin contexto (el JSON de un
// chart, el cuerpo de un quiz o un poll, vía IsEmbeddedBlockBoundary) y para
// flex. Lo que esos se tragan en una presentación lo corta
// strictBody.runElement en core/parser.
func IsStrictBlockBoundary(rawLine string) bool {
	for _, kw := range strictTopLevelKeywords {
		if !strings.HasPrefix(rawLine, kw) {
			continue
		}
		rest := rawLine[len(kw):]
		if rest == "" || rest[0] == ' ' || rest[0] == '\t' {
			return true
		}
	}
	return false
}

// OpensStrictBlock es el límite de bloque strict: reporta si rawLine (sin
// recortar) abre el bloque siguiente, con el mismo criterio que el separador
// que lo va a leer. Ningún elemento strict lee más allá de esa línea, salvo
// que sea de la segunda forma de abajo y esté dentro de un cuerpo delimitado
// que cierra (DelimitedBody).
//
//   - "SLIDE" o "SECTION" en columna 0 seguido del fin de la línea, un
//     espacio o un tab (IsStrictBlockBoundary), en los dos dialectos. Es lo
//     que el separador de secciones de un documento lee como SECTION; un
//     SECTION sangrado no abre la sección (es un error).
//   - Con slides (el cuerpo de un SLIDE de una presentación), además lo que
//     el separador de láminas lee como un SLIDE: una línea que cierra el
//     cuerpo del SLIDE (LeavesStrictBlockBody: no empieza con dos espacios) y
//     cuyo primer campo es "SLIDE" (IsSlideLine).
func OpensStrictBlock(rawLine string, slides bool) bool {
	if IsStrictBlockBoundary(rawLine) {
		return true
	}
	return slides && LeavesStrictBlockBody(rawLine) && IsSlideLine(strings.TrimSpace(rawLine))
}

// LeavesStrictBlockBody reporta si line cierra el cuerpo de un SLIDE o un
// SECTION strict: tiene texto y no empieza con dos espacios. Es el corte de
// parseIndentedElements en core/parser.
func LeavesStrictBlockBody(line string) bool {
	return strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "  ")
}

// IsSlideLine reporta si trimmed es una línea SLIDE: su primer campo
// (strings.Fields, que también separa en un espacio Unicode, VT o FF) es
// "SLIDE". Es como parseContentBlock lee la línea que abre una lámina;
// "SLIDEfoo" no lo es.
func IsSlideLine(trimmed string) bool {
	fields := strings.Fields(trimmed)
	return len(fields) > 0 && fields[0] == "SLIDE"
}

// CalculateIndentLevel calcula el nivel de indentación de una línea
// Cuenta espacios como 1 y tabs como 4 espacios
func CalculateIndentLevel(line string) int {
	indentLevel := 0
loop:
	for _, char := range line {
		switch char {
		case ' ':
			indentLevel++
		case '\t':
			indentLevel += 4 // Count tabs as 4 spaces
		default:
			break loop
		}
	}
	return indentLevel
}

// IsEmbeddedBlockBoundary reporta si rawLine termina el cuerpo de un elemento
// embebido (`<<chart>>`, `<<quiz>>`, `<<poll>>`…) SIN ser su cierre: una línea
// que pertenece al documento y no al bloque.
//
// El llamador la consulta DESPUÉS de haber descartado sus propios cerradores
// (`<<end>>`, `<</chart>>`), porque la rama de `<<` de acá abajo también los
// matchearía. Y corta sin consumir la línea: es del documento, y consumirla es
// exactamente la pérdida silenciosa del issue #192.
//
// Vivía como isChartContentBoundary en chart.go; se promovió al agregar
// quiz/poll (issue #198), que necesitan el mismo criterio. Chart delega.
func IsEmbeddedBlockBoundary(rawLine string) bool {
	if IsStrictBlockBoundary(rawLine) {
		return true
	}
	trimmed := strings.TrimSpace(rawLine)
	if trimmed == "<<end>>" || trimmed == "---" {
		return true
	}
	if strings.HasPrefix(trimmed, "<<") {
		return true
	}
	if strings.HasPrefix(trimmed, "# ") && !strings.HasPrefix(trimmed, "##") {
		return true // H1 crea nuevas secciones, no H2/H3 ("##", "###")
	}
	if strings.HasPrefix(trimmed, "##") {
		return true // H2/H3 son subsection headers
	}
	return false
}

// AutoDetectIndentation estructura que ayuda con la auto-detección de indentación
type AutoDetectIndentation struct {
	ExpectedIndent int // -1 significa no detectado aún
}

// NewAutoDetectIndentation crea una nueva instancia para auto-detección
func NewAutoDetectIndentation() *AutoDetectIndentation {
	return &AutoDetectIndentation{
		ExpectedIndent: -1,
	}
}

// ShouldProcessLine determina si una línea debería ser procesada como parte del bloque indentado
// Retorna true si la línea debería procesarse, false si debería terminar el bloque
func (a *AutoDetectIndentation) ShouldProcessLine(line string, verbose bool, lineNumber int, parserName string) bool {
	currentIndent := CalculateIndentLevel(line)
	trimmedLine := strings.TrimSpace(line)

	// Skip empty lines
	if trimmedLine == "" {
		return true
	}
	// Auto-detect expected indentation from first non-empty line
	if a.ExpectedIndent == -1 && currentIndent > 0 {
		a.ExpectedIndent = currentIndent
	}

	// Check if this line should be part of the block
	if a.ExpectedIndent > 0 && currentIndent < a.ExpectedIndent && trimmedLine != "" {
		return false
	}
	// If we haven't detected indentation yet and line has no indentation, break
	if a.ExpectedIndent == -1 && currentIndent == 0 && trimmedLine != "" {
		return false
	}

	return true
}

// HasStrictKeyword reporta si trimmed (una línea ya sin espacios al inicio)
// empieza con la palabra clave kw como palabra completa: después de kw solo
// puede venir el fin de la línea, un espacio (tab y espacios Unicode
// incluidos), `{` de un atributo (CODE{verbatim}) o `:`. "TEXTO citado",
// "MAPA norte" o "TEXT-heavy" no empiezan con TEXT ni con MAP (issue #489).
func HasStrictKeyword(trimmed, kw string) bool {
	rest, ok := strings.CutPrefix(trimmed, kw)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsSpace(r) || r == '{' || r == ':'
}

// startsStrictElementLine es la rama strict de IsNewElement: trimmed abre un
// elemento por marcador simbólico o por palabra clave. Con wholeWord, la
// palabra clave tiene que ser palabra completa (HasStrictKeyword); sin él,
// alcanza el prefijo, como siempre.
//
// Los marcadores simbólicos son @ directiva, ::: special block/grid/
// code-group, << diagrama/chart/map/math y | tabla Markdown. Antes solo se
// reconocían los keywords en mayúsculas — un CHECKLIST o QUOTE inmediatamente
// seguido (sin línea en blanco) por, p. ej., un `<<math>>` o `::: info` se
// tragaba ese elemento hermano como si fuera contenido/continuación propio,
// en vez de cortar el loop (misma clase de bug que el fix de IMAGE: "strict
// IMAGE deja de tragarse elementos hermanos").
//
// Hay otras listas de palabras clave que siguen por prefijo a propósito:
// startsStrictElement en parser/strict.go (detección de propiedad en
// posición de elemento) y startsNewStrictElement en image.go (fin del
// caption de una IMAGE). Las dos deciden qué hay en posición de elemento,
// donde el despacho no cambió con el issue #489. strictNewElementKeywords
// en formatter/strict.go espeja esta lista para el texto de una cita, con el
// mismo límite de palabra que EndsStrictBody.
func startsStrictElementLine(trimmed string, wholeWord bool) bool {
	if len(trimmed) > 0 {
		switch trimmed[0] {
		case '@', '|':
			return true
		case ':':
			if strings.HasPrefix(trimmed, ":::") {
				return true
			}
		case '<':
			if strings.HasPrefix(trimmed, "<<") {
				return true
			}
		}
	}

	// Keywords que inician elementos en modo estricto
	keywords := []string{
		"TEXT", "POINTS", "CODE", "IMAGE", "TABLE",
		"QUOTE", "CHECKLIST", "MERMAID", "CHART", "MAP",
		"DIRECTIVE", "SPECIAL_BLOCK", "CODE_GROUP", "MATH",
		// Encabezado de subsección dentro de un SLIDE (v2.38). Sin él, un
		// QUOTE o CHECKLIST seguido de un SECTION se tragaba el encabezado
		// como texto y su node-id quedaba huérfano.
		"SECTION ",
	}
	for _, keyword := range keywords {
		// "SECTION " ya trae su separador.
		if !wholeWord || strings.HasSuffix(keyword, " ") {
			if strings.HasPrefix(trimmed, keyword) {
				return true
			}
			continue
		}
		if HasStrictKeyword(trimmed, keyword) {
			return true
		}
	}
	return false
}

// EndsStrictBody dice si line (la línea completa, con su sangría) termina el
// cuerpo de un QUOTE o un CHECKLIST strict cuya cabecera tiene sangría
// headerIndent. Una línea más sangrada que la cabecera es del cuerpo salvo que
// abra otro elemento con la palabra clave completa: "TEXTO citado",
// "TEXT-heavy" o "MAPA norte" son texto del cuerpo (issue #489). Una línea a
// la sangría de la cabecera, o menos, está en posición de elemento y corta
// como siempre, por prefijo: "TEXTO" ahí sigue abriendo un TEXT.
func EndsStrictBody(line string, headerIndent int) bool {
	trimmed := strings.TrimSpace(line)
	if CalculateIndentLevel(line) <= headerIndent {
		return startsStrictElementLine(trimmed, false)
	}
	return startsStrictElementLine(trimmed, true)
}

// IsNewElement verifica si una línea inicia un nuevo elemento
// Esta función centraliza la lógica de detección de elementos para evitar duplicación
// entre diferentes parsers.
//
// Parámetros:
//   - line: La línea de texto a verificar
//   - mode: El modo de parsing ("strict" o "flex")
//
// Retorna:
//   - true si la línea inicia un nuevo elemento
//   - false si la línea es contenido de un elemento existente
func IsNewElement(line string, mode string) bool {
	trimmed := strings.TrimSpace(line)

	if mode == "strict" && startsStrictElementLine(trimmed, false) {
		return true
	}

	if mode == "flex" {
		// Primero verificar si es un formato [x] pero no un checklist válido
		// Esto debe hacerse ANTES de verificar listas regulares
		if len(trimmed) >= 5 &&
			(strings.HasPrefix(trimmed, "- [") ||
				strings.HasPrefix(trimmed, "* [") ||
				strings.HasPrefix(trimmed, "+ [")) {
			// Verificar que el siguiente carácter después de [ sea seguido inmediatamente por ]
			if trimmed[4] == ']' {
				// Verificar que el carácter dentro de los corchetes sea válido para checklist
				checkChar := trimmed[3]
				if checkChar == ' ' || checkChar == 'x' || checkChar == 'X' {
					return true // Es un checklist válido
				}
				// Si tiene formato [x] pero no es un checklist válido, no es ni checklist ni lista
				return false
			} else {
				// Si tiene formato "- [algo..." pero no es [x], no es ni checklist ni lista
				// Es texto regular que casualmente empieza con "- ["
				return false
			}
		}

		// Elementos que inician con sintaxis específica en modo flex
		if strings.HasPrefix(trimmed, "#") || // Headers
			strings.HasPrefix(trimmed, "- ") || // Lists
			strings.HasPrefix(trimmed, "* ") || // Lists
			strings.HasPrefix(trimmed, "+ ") || // Lists
			strings.HasPrefix(trimmed, "```") || // Code blocks (una de tildes la corta el que tiene las líneas de abajo)
			strings.HasPrefix(trimmed, "![") || // Images
			strings.HasPrefix(trimmed, "|") || // Tables
			strings.HasPrefix(trimmed, "> ") || // Quotes
			strings.HasPrefix(trimmed, ":::") { // Special blocks
			return true
		}

		// Listas numeradas (1. 2. 3. etc., o 1) 2) 3))
		if len(trimmed) > 2 && (trimmed[1] == '.' || trimmed[1] == ')') && trimmed[0] >= '0' && trimmed[0] <= '9' {
			return true
		}
	}

	return false
}

// splitTopLevelCommas parte s por las comas que están FUERA de comillas
// dobles y devuelve los items EN BRUTO — sin recortar espacios ni quitar las
// comillas — junto con ok=false si el conteo de comillas quedó impar.
//
// Devolver el item en bruto es lo que permite compartirlo entre llamadores con
// necesidades distintas: elements.TableParser desenvuelve la celda (una celda
// es siempre texto), mientras ChartParser necesita ver las comillas intactas
// para decidir si el item es una etiqueta o un número. Cada llamador se queda
// también con su propio manejo de items vacíos (una fila de chart los ignora;
// una fila de tabla conserva la celda vacía de una coma final).
//
// El ok=false es una red de seguridad, no una validación: con un conteo impar
// de comillas la entrada está malformada y el llamador debe caer a su
// comportamiento previo (el split ingenuo por comas) en vez de inventar una
// interpretación. Ver splitInlineArray (internal/elements/table.go) para la
// política completa —incluido por qué el backslash NO es escape acá.
//
// No absorbe a parseCSVLine (internal/elements/map.go), que resuelve el mismo
// problema para los marcadores de <<map>>: aquel CONSERVA las comillas dentro
// del campo y descarta el último campo si quedó vacío. Es otro contrato, con
// sus propias fixtures; unificarlos sería un cambio de comportamiento en
// mapas disfrazado de refactor.
func splitTopLevelCommas(s string) ([]string, bool) {
	items := []string{}
	start := 0
	inQuotes := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			inQuotes = !inQuotes
		case ',':
			if !inQuotes {
				items = append(items, s[start:i])
				start = i + 1
			}
		}
	}
	if inQuotes {
		return nil, false
	}
	return append(items, s[start:]), true
}

// closesInlineTagOnce valida el CIERRE de un tag inline con atributos, donde
// `rest` es lo que sigue al nombre del tag (`" lat=…>>"` para `<<map lat=…>>`).
// La regla es que la línea termine en ">>" y que no traiga ningún otro ">>"
// antes: un tag inline abre y cierra exactamente una vez.
//
// Se afirma sobre la PRIMERA aparición de ">>", no sobre el sufijo. Las dos
// versiones anteriores de esta regla se rompieron por no hacerlo:
//
//   - `HasSuffix(">>")` a secas —lo que usaban map, media y, tras una primera
//     corrección incompleta, chart— acepta `<<chart: bar>>basura>>`, que
//     termina en ">>".
//   - "corta el sufijo y fijate que lo que queda no traiga otro >>" acepta
//     `<<chart: bar>>>`: cortar ">>" de ">>>" deja ">", y un cierre SOLAPADO
//     no se ve en lo que queda. Medido: los cuatro tags con atributos lo
//     aceptaban, en los dos dialectos.
//
// Buscar el primer ">>" y exigir que empiece exactamente en len(rest)-2 cubre
// las tres formas de una sola vez, porque no razona sobre restos. El
// `len(rest) >= 2` no es defensivo: sin él, un `rest` de un solo carácter da
// Index == -1 == len-2 y pasaría. Y no es un caso de laboratorio; medido en la CLI
// publicada, esa línea produce un chart de tipo `bar>>basura` que se traga el
// `title:` del slide, y como el slide se queda sin título, LastSlideClosingRule
// lo reclasifica de `content` a `closing` si es el último. El build termina en
// verde, solo con warnings.
//
// Vive acá y no copiado en cada parser porque la lección de esta ronda es
// precisamente esa: tres copias de "está cerrado" es como se llega a la cuarta
// vez. Un tag nuevo con atributos se rutea por acá.
func closesInlineTagOnce(rest string) bool {
	return len(rest) >= 2 && strings.Index(rest, ">>") == len(rest)-2
}

// collectFencedBody recoge las líneas entre la cerca de markdown que abre en
// ctx.Lines[startIndex] (```lang, ````lang, ~~~lang) y su cierre, con la
// regla de internal/fence: una línea de solo el mismo carácter, al menos
// tantos como la apertura, o, si no hay ninguna, el respaldo de una cerca de
// backticks (la primera línea que es exactamente ```). Antes cerraba en ```
// o en ````, también una cerca de cuatro que guardaba una línea ```. Un fence
// SIEMPRE delimita su cuerpo sin ambigüedad, a diferencia del cuerpo de un
// `<<chart>>`/`<<map>>` sin fence (ver ChartParser.parseJSONBlock). Si el
// archivo termina sin cierre, devuelve todo lo que había hasta EOF.
//
// Devuelve el cuerpo SIN el fence de apertura/cierre y consumed = total de
// líneas ocupadas por el bloque completo (apertura + cuerpo + cierre).
func collectFencedBody(ctx *ParseContext, startIndex int) (body string, consumed int) {
	_, end, closed, ok := ctx.fenceAt(startIndex)
	if !ok {
		return "", 1
	}
	lines, consumed := ctx.fenceBody(startIndex, end, closed)
	return strings.Join(lines, "\n"), consumed
}

// isFencedBlockOpener reporta si trimmedLine abre una cerca de markdown para
// lang (```lang, ````lang o ~~~lang, sin nada más en la línea: el corpus
// real y MermaidParser no toleran sufijos). Compartido por Chart/Map para no
// duplicar la condición en cada CanParse. Una de tildes abre solo si cierra
// (ver canParseAt de cada uno).
func isFencedBlockOpener(trimmedLine, lang string) bool {
	f, ok := fence.Open(trimmedLine)
	return ok && f.Info == lang
}

// fenceInfoHasPrefix dice si trimmedLine abre una cerca cuyo info string
// empieza con lang (```mermaid…, ~~~plantuml…).
func fenceInfoHasPrefix(trimmedLine, lang string) bool {
	f, ok := fence.Open(trimmedLine)
	return ok && strings.HasPrefix(f.Info, lang)
}
