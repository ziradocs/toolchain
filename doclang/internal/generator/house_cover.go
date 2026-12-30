// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/inline"
	"go.ziradocs.com/core/v2/renderer"
)

// Portada con ficha de datos de --house-style (cover). Lo que decide si sale y
// qué lleva es común al PDF (pdf_cover.go) y al DOCX (docx_cover.go).

var (
	// coverVariable es una {{variable}} como la lee renderer.ProcessVariables.
	coverVariable = regexp.MustCompile(`\{\{([a-zA-Z_][a-zA-Z0-9_]*)\}\}`)
	// coverBraces son las llaves dobles que quedan sin las variables, con lo
	// que traen junto, para el mensaje de error.
	coverBraces = regexp.MustCompile(`\{\{[^{}]*\}*|[^\s{}]*\}\}`)
)

// validate revisa los textos de la portada. Unas llaves dobles que no son una
// variable ({{ cliente }}, {{razón}}, {{cliente}) son un error: saldrían
// literales en la portada de todos los documentos. Una llave suelta no.
func (c *HouseCover) validate() error {
	braces := func(key, text string) error {
		if m := coverBraces.FindString(coverVariable.ReplaceAllString(text, " ")); m != "" {
			return fmt.Errorf("%s: %q is not a variable (expected {{name}}, with unaccented letters, digits and _)", key, m)
		}
		return nil
	}
	for _, t := range []struct{ key, text string }{{"cover.eyebrow", c.Eyebrow}, {"cover.subtitle", c.Subtitle}, {"cover.summary", c.Summary}} {
		if err := braces(t.key, t.text); err != nil {
			return err
		}
	}
	if len(c.Fields) > houseCoverMaxFields {
		return fmt.Errorf("cover.fields: %d fields, the limit is %d", len(c.Fields), houseCoverMaxFields)
	}
	for i, f := range c.Fields {
		for _, t := range []struct{ key, text string }{{"label", f.Label}, {"value", f.Value}} {
			key := fmt.Sprintf("cover.fields[%d].%s", i, t.key)
			if !isVisible(t.text) {
				return fmt.Errorf("%s: a field needs a %s", key, t.key)
			}
			if err := braces(key, t.text); err != nil {
				return err
			}
		}
	}
	return nil
}

// isVisible dice si s tiene algo que se vea: no solo espacios ni caracteres de
// formato (espacio de ancho cero, BOM...).
func isVisible(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsSpace(r) && !unicode.Is(unicode.Cf, r) })
}

// drawnCover es la portada de un documento, con sus textos ya resueltos. Un
// texto vacío no se dibuja.
type drawnCover struct {
	// auto deja el contenido en la misma hoja sin índice (ver ownPage).
	auto                       bool
	eyebrow, subtitle, summary string
	rows                       []HouseCoverField
	// meta es lo que queda de la línea de autor y fecha.
	meta []string
	rule chromeRule
	// doc es el documento con el título que lleva la portada en su front
	// matter, y plan dice si sale ahí o como el primer encabezado, elevado.
	doc  *ast.AST
	plan documentTitlePlan
	// first es la primera sección que dibuja algo después de la portada, o
	// cuántas hay si ninguna; heading dice si empieza con su encabezado, e
	// index si alguna sección va en el índice.
	first   int
	heading bool
	index   bool
}

// planCover resuelve la portada de doc, o da nil si no lleva.
//
// Sale si el documento da valor, en sus variables:, a una de las que la portada
// usa. title, author, date y theme no cuentan: los tiene casi cualquier
// documento, y un memorándum de media hoja acabaría con portada.
func planCover(style *HouseStyle, doc *ast.AST, numbering bool) *drawnCover {
	if style == nil || style.Cover == nil || doc == nil || doc.FrontMatter == nil {
		return nil
	}
	c, fm := style.Cover, doc.FrontMatter
	variables := fm.BuildVariables()
	values := coverValues(variables, DocumentTitle(doc, ""))

	texts := []string{c.Eyebrow, c.Subtitle, c.Summary}
	for _, f := range c.Fields {
		texts = append(texts, f.Label, f.Value)
	}
	given := false
	for _, m := range coverVariable.FindAllStringSubmatch(strings.Join(texts, "\n"), -1) {
		switch m[1] {
		case "title", "author", "date", "theme":
		default:
			given = given || values[m[1]] != ""
		}
	}
	if !given {
		return nil
	}

	used := map[string]bool{}
	fill := func(texts ...string) []string { return fillCover(texts, values, used) }
	out := &drawnCover{auto: strings.EqualFold(strings.TrimSpace(c.Page), "auto"), eyebrow: fill(c.Eyebrow)[0], subtitle: fill(c.Subtitle)[0], summary: fill(c.Summary)[0]}
	for _, f := range c.Fields {
		if row := fill(f.Label, f.Value); row[0] != "" {
			out.rows = append(out.rows, HouseCoverField{Label: row[0], Value: row[1]})
		}
	}
	if out.eyebrow+out.subtitle+out.summary == "" && len(out.rows) == 0 {
		return nil
	}
	for _, m := range []struct{ name, text string }{{"author", fm.Author}, {"date", fm.Date}} {
		if text := strings.TrimSpace(m.text); text != "" && !used[m.name] {
			out.meta = append(out.meta, text)
		}
	}
	out.rule, _ = readChromeRule(c.Border, false, nil)

	out.doc = withCoverTitle(doc)
	out.plan = planDocumentTitle(out.doc, numbering, renderer.DocumentSectionAnchors(doc, true), variables)
	// Con contenido antes, el encabezado se queda en su lugar y el título sale
	// también aquí: está en otra hoja.
	out.plan.omitTitle = false
	body := inline.Read(doc).Body(doc, renderer.HeadingHTML)
	out.first = len(body.ContentBlocks)
	for i, block := range body.ContentBlocks {
		title, _ := block.SectionTitle()
		titled := inline.StripComments(title, inline.Line) != ""
		out.index = out.index || titled
		heading := titled && i != out.plan.hoistedBlock
		if i < out.first && (heading || len(block.Elements) > 0) {
			out.first, out.heading = i, heading
		}
	}
	return out
}

// ownPage dice si la portada va en su propia hoja. toc es si el índice está
// prendido (GeneratorOptions.TOC), tenga entradas o no: qué encabezados entran
// no es igual en Word y en el PDF.
func (c *drawnCover) ownPage(toc bool) bool { return toc || !c.auto }

// coverValues son los valores que la portada puede escribir. Una lista, un mapa
// y una variable en blanco no están: cuentan como sin valor. title es el del
// documento; el nombre del archivo, que el encabezado sí escribe, no cuenta.
func coverValues(variables map[string]interface{}, title string) map[string]string {
	values := map[string]string{}
	set := func(name, text string) {
		if text = oneLine(text); isVisible(text) {
			values[name] = text
		}
	}
	for name, v := range variables {
		// BuildVariables ya dio como texto los números, los sí o no y las fechas.
		if text, ok := v.(string); ok {
			set(name, text)
		}
	}
	set("title", titleText(title))
	return values
}

// fillCover sustituye las {{variables}} de texts, una sola vez: un valor con
// {{...}} sale tal cual. Si a uno le falta una variable, todos quedan vacíos.
// used junta las variables escritas.
func fillCover(texts []string, values map[string]string, used map[string]bool) []string {
	out := make([]string, len(texts))
	for _, text := range texts {
		for _, m := range coverVariable.FindAllStringSubmatch(text, -1) {
			if values[m[1]] == "" {
				return out
			}
		}
	}
	for i, text := range texts {
		text = coverVariable.ReplaceAllStringFunc(text, func(m string) string {
			name := m[2 : len(m)-2]
			used[name] = true
			return values[name]
		})
		// El HTML junta los espacios seguidos y Word no.
		out[i] = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == ' ' }), " ")
	}
	return out
}

// withCoverTitle es doc con el título de su portada. Sin title: es el primer
// `#`, que entonces se eleva como si title: dijera lo mismo; el nombre del
// archivo no se dibuja nunca (ver documentTitleBlock).
func withCoverTitle(doc *ast.AST) *ast.AST {
	heading := firstHeading(doc)
	if declaredTitle(doc.FrontMatter) || strings.TrimSpace(titleHeadingText(doc, heading)) == "" {
		return doc
	}
	out, fm := *doc, *doc.FrontMatter
	fm.Title, out.FrontMatter = heading, &fm
	return &out
}

// Medidas de la portada, comunes al PDF y al DOCX. Los tamaños y el aire
// arriba de cada parte van en em del cuerpo.
const (
	// coverTopIn es el aire entre el margen de la hoja y lo primero (20 mm).
	// Si el contenido sigue en la misma hoja, la portada empieza donde
	// empezaría el título.
	coverTopIn = 20 / 25.4

	coverEyebrowSize      = 0.95
	coverSubtitleSize     = 1.35
	coverSubtitleLine     = 1.35
	coverTitleGap         = 0.5
	coverSubtitleGap      = 0.6
	coverMetaGap          = 0.7
	coverRuleGap          = 1.4
	coverTableGap         = 1.7
	coverSummaryGap       = 1.7
	coverBodyGap          = 2.6 // antes del contenido, si sigue en la misma hoja
	coverLabelShare       = 0.28
	coverLabelMinContrast = 1.06
	coverLabelMaxContrast = 1.6
)

// themeColorOn es el color, en RRGGBB, que se ve de una variable del tema sobre
// el fondo under (también RRGGBB): resuelve var(), entiende las funciones de
// color de CSS y compone la transparencia. Sin la variable, o si el CSS la
// descarta, es el de fallback. ok es false si no se puede medir (un degradado).
func themeColorOn(vars map[string]string, name, fallback, under string) (string, bool) {
	d := themeDeriver{vars: vars}
	value := fallback
	if v, ok := d.get(name); ok {
		if v, ok = d.cssValue(v); ok && !cssWideKeyword[strings.ToLower(v)] {
			value = v
		}
	}
	if strings.Contains(value, "(") && !docxColorCall(value) {
		return "", false
	}
	seen, ok := overBg(value, "#"+under)
	if !ok {
		return "", false
	}
	r, g, b, ok := a11y.ParseColor(seen)
	return fmt.Sprintf("%02X%02X%02X", r, g, b), ok
}

// coverColors da, en RRGGBB, el color de acento y el fondo de las etiquetas
// sobre un papel paper con texto text (también RRGGBB).
//
// El acento es el primer color del tema que se lee sobre el papel: antes que
// accent-color, que muchos temas usan para los vínculos, van el del índice, el
// de la regla de los títulos y el de los títulos. Sin ninguno, el del texto.
//
// El fondo es el de la fila alterna o el del encabezado de tabla si es un tono
// suave que se distingue del papel; el encabezado de muchos temas es oscuro,
// con letra blanca. Si ninguno sirve, el papel con un poco del color del texto.
func coverColors(vars map[string]string, paper, text string) (accent, labelBg string) {
	accent = text
	for _, name := range []string{"toc-accent", "h1-border-color", "h1-color", "accent-color", "link-color"} {
		if c, ok := themeColorOn(vars, name, "", paper); ok && contrastAtLeast(c, "#"+paper, docxMinBodyRatio) {
			accent = c
			break
		}
	}
	for _, name := range []string{"table-stripe-bg", "table-header-bg"} {
		if c, ok := themeColorOn(vars, name, "", paper); ok && contrastAtLeast(c, "#"+paper, coverLabelMinContrast) &&
			!contrastAtLeast(c, "#"+paper, coverLabelMaxContrast) && contrastAtLeast(text, "#"+c, docxMinBodyRatio) {
			return accent, c
		}
	}
	mixed, _ := mixColor("#"+text, "#"+paper, tableHeaderMix)
	return accent, strings.ToUpper(strings.TrimPrefix(mixed, "#"))
}
