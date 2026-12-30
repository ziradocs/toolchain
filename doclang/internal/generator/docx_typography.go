// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/doclang/v2/themes/document"
)

// Tipografía y geometría del DOCX leídas del tema.
//
// El PDF es la referencia: el DOCX toma de las variables del tema lo mismo
// que lee el CSS de impresión del documento (core/renderer/document_html.go)
// y, cuando el tema no define una variable, el mismo respaldo que ese CSS
// (el segundo argumento de su var()). Vale para los temas embebidos y para
// los externos: los colores de un embebido siguen cableados en
// docx_styles.go, pero su tipografía sale de sus variables, igual que en su
// PDF.
//
//   - Cuerpo: --doclang-print-font-size (el tamaño de body al imprimir).
//   - Interlineado del cuerpo: --doclang-line-height.
//   - Títulos: --doclang-hN-size y --doclang-title-size, en em del cuerpo;
//     --doclang-font-heading; --doclang-title-weight y --doclang-hN-weight.
//   - Márgenes: --doclang-print-page-margin (los de la hoja del PDF) más
//     --doclang-print-padding a los lados (el relleno de body al imprimir).
//   - Índice: los colores de .toc del CSS.
//
// Cómo se lee un valor (themeCSSValue): como el CSS, una variable que el
// saneador rechaza, una palabra clave global (initial, inherit, ...) o un
// valor con funciones (var(), calc(), ...) deja el var() en su respaldo. Un
// valor que el CSS no entiende (un tamaño sin unidad, una palabra) invalida
// la propiedad y el elemento hereda: el cuerpo, el tamaño de la raíz; un
// título, el del cuerpo; el interlineado, "normal".
//
// TestDOCXTypographyDefaultsMatchCore comprueba que los respaldos de aquí son
// los del CSS de core.
const (
	// cssRootFontPt es el tamaño de la raíz del documento (16px, el del
	// navegador): la base de rem y del em del cuerpo.
	cssRootFontPt = 12.0

	cssDefaultPrintFontSize = "11pt"
	cssDefaultLineHeight    = "1.7"
	cssDefaultTitleSize     = "2.5em"
	cssDefaultH1Size        = "2.5em"
	cssDefaultH2Size        = "2em"
	cssDefaultH3Size        = "1.5em"
	cssDefaultH4Size        = "1.2em"
	cssDefaultTitleWeight   = "700"
	cssDefaultH1Weight      = "700"
	cssDefaultH2Weight      = "600"
	cssDefaultH3Weight      = "600"
	cssDefaultH4Weight      = "600"
	cssDefaultPrintPadding  = "15mm"
	cssDefaultBodyFontStack = "'Segoe UI', -apple-system, BlinkMacSystemFont, sans-serif"
	cssDefaultCodeFontStack = "'Consolas', 'Monaco', 'Courier New', monospace"

	// Interlineados fijos del CSS (no son variables del tema).
	cssTitleLineHeight = 1.15 // .doc-title-block .doc-title
	cssH1LineHeight    = 1.2
	cssH2LineHeight    = 1.25
	cssH3LineHeight    = 1.3
	cssH4LineHeight    = 1.35
	cssCodeLineHeight  = 1.5  // pre
	cssTOCLineHeight   = 1.45 // .toc > ul > li y .toc li ul li

	// Índice (.toc): título a 1.25em, segundo nivel a 0.95em y del tercero en
	// adelante a 0.92em; cada nivel entra 1.3em; el primer nivel lleva 0.35em
	// arriba y abajo, los demás 0.2em.
	cssTOCTitleSize    = 1.25
	cssTOCLevel2Size   = 0.95
	cssTOCLevel3Size   = 0.92
	cssTOCIndentEm     = 1.3
	cssTOCLevel1Margin = 0.35
	cssTOCLevelNMargin = 0.2

	// cssDefaultPageMarginIn es el margen de la hoja del PDF sin la variable
	// del tema (renderer.DefaultPDFOptions).
	cssDefaultPageMarginIn = 0.4

	twipsPerPoint = 20
	twipsPerInch  = 1440
)

// themeCSSValue es el valor de la variable name tal como lo usa el var() del
// CSS, y false cuando el var() toma su respaldo: la variable no está, el
// saneador la rechaza (no llega al CSS), es una palabra clave global o trae
// una función que aquí no se resuelve. Un "!important" final es la marca de
// la declaración y se quita; otro "!" invalida la declaración.
func themeCSSValue(vars map[string]string, name string) (string, bool) {
	raw, ok := vars[name]
	if !ok {
		return "", false
	}
	return cssVarValue(name, raw)
}

func cssVarValue(name, raw string) (string, bool) {
	safe, accepted := renderer.SanitizeCSSCustomProperty(name, raw)
	if !accepted {
		return "", false
	}
	v := strings.TrimSpace(safe)
	if i := strings.LastIndexByte(v, '!'); i >= 0 && strings.EqualFold(strings.TrimSpace(v[i+1:]), "important") {
		v = strings.TrimSpace(v[:i])
	}
	if cssWideKeyword[strings.ToLower(v)] || strings.ContainsAny(v, "(!") {
		return "", false
	}
	return v, true
}

// cssFontSizePt lee un font-size de CSS en puntos. em y % son relativos a
// parentPt y rem a la raíz; las longitudes absolutas, las de
// util.ParseLengthInches. Las palabras clave (small, larger, ...) no se leen.
func cssFontSizePt(v string, parentPt float64) (float64, bool) {
	n, unit, ok := cssNumberUnit(v)
	if !ok || n <= 0 {
		return 0, false
	}
	var pt float64
	switch unit {
	case "rem":
		pt = n * cssRootFontPt
	case "em":
		pt = n * parentPt
	case "%":
		pt = n / 100 * parentPt
	case "pt":
		pt = n
	default:
		in, err := util.ParseLengthInches(v)
		if err != nil {
			return 0, false
		}
		pt = in * 72
	}
	// El paso por pulgadas deja restos de coma flotante (10.5pt sale
	// 10.4999...) que cambian el redondeo a medios puntos: se redondea a la
	// milésima de punto.
	pt = math.Round(pt*1000) / 1000
	// Word escribe el tamaño en medios puntos, de 1 a 1638 pt.
	if pt < 1 || pt > 1638 || math.IsNaN(pt) {
		return 0, false
	}
	return pt, true
}

// cssNumberUnit parte "1.5em" en 1.5 y "em". Un número sin unidad tiene
// unidad "".
func cssNumberUnit(v string) (float64, string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	i := len(v)
	for i > 0 {
		c := v[i-1]
		if (c >= 'a' && c <= 'z') || c == '%' {
			i--
			continue
		}
		break
	}
	n, err := strconv.ParseFloat(v[:i], 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, "", false
	}
	return n, v[i:], true
}

// cssLinePt es el alto de línea en puntos de un line-height de CSS sobre un
// texto de fontPt puntos, y false para "normal" o un valor que el CSS no
// acepta (que deja la propiedad en normal).
func cssLinePt(v string, fontPt float64) (float64, bool) {
	n, unit, ok := cssNumberUnit(v)
	if !ok || n <= 0 {
		return 0, false
	}
	switch unit {
	case "":
		return n * fontPt, true
	case "em":
		return n * fontPt, true
	case "%":
		return n / 100 * fontPt, true
	case "rem":
		return n * cssRootFontPt, true
	}
	in, err := util.ParseLengthInches(v)
	if err != nil {
		return 0, false
	}
	return in * 72, true
}

// docxHalfPoints redondea pt a medios puntos (w:sz), entre 2 y 3276.
func docxHalfPoints(pt float64) int {
	hp := int(math.Round(pt * 2))
	return min(max(hp, 2), 3276)
}

// docxLineTwips es el interlineado mínimo (w:line con lineRule="atLeast")
// de un texto de fontPt puntos con un line-height de CSS de mult.
//
// atLeast y no auto: el CSS multiplica el tamaño de la letra y "auto" de Word
// multiplica el alto de línea propio de la fuente (entre 1.15 y 1.35 veces su
// tamaño según la fuente), así que 240 × 1.7 sale casi un cuarto más abierto
// que el PDF. Con atLeast el renglón mide lo mismo que en el PDF, y una línea
// con algo más alto (una imagen en línea) crece en vez de recortarse.
//
// Queda entre 0 y 31680 (22 pulgadas), el máximo del esquema: un tamaño o un
// line-height desmedido en el tema no aborta el build.
func docxLineTwips(mult, fontPt float64) int {
	return docxClampLineTwips(int(math.Round(mult * fontPt * twipsPerPoint)))
}

// docxMaxLineTwips es el máximo de w:line que aceptan el esquema y docxgo.
const docxMaxLineTwips = 31680

// docxClampLineTwips deja twips entre 0 y docxMaxLineTwips.
func docxClampLineTwips(twips int) int {
	return min(max(twips, 0), docxMaxLineTwips)
}

// themeTypographyVars son las variables de las que sale la tipografía: las
// del tema que pasó el pipeline o, para un llamador de librería que no pasó
// ninguna, las del tema embebido con ese nombre (professional si no lo hay).
func themeTypographyVars(themeName string, opts GeneratorOptions) map[string]string {
	if len(opts.ThemeVariables) > 0 {
		return opts.ThemeVariables
	}
	return document.GetTheme(themeName).Variables
}

// themePrintBodyPt es la letra de body al imprimir, en puntos. Un valor que no
// se entiende deja al cuerpo con el de la raíz.
func themePrintBodyPt(vars map[string]string) float64 {
	if v, ok := themeCSSValue(vars, "--doclang-print-font-size"); ok {
		if pt, ok := cssFontSizePt(v, cssRootFontPt); ok {
			return pt
		}
		return cssRootFontPt
	}
	body, _ := cssFontSizePt(cssDefaultPrintFontSize, cssRootFontPt)
	return body
}

// applyThemeTypography completa s con la tipografía, los márgenes y los
// colores del índice del tema (ver arriba).
func applyThemeTypography(s *DOCXStyle, vars map[string]string, logger util.Logger) {
	body := themePrintBodyPt(vars)
	s.BodySizePt = body
	s.FontSize = strconv.Itoa(docxHalfPoints(body))
	s.FontSizeBase = s.FontSize

	// Títulos, en em del cuerpo. Un valor que no se entiende deja el título
	// del tamaño del cuerpo, como hereda en el CSS.
	for _, h := range []struct {
		dst      *string
		pt       *float64
		name     string
		fallback string
	}{
		{&s.TitleSize, &s.TitleSizePt, "--doclang-title-size", cssDefaultTitleSize},
		{&s.H1Size, &s.H1SizePt, "--doclang-h1-size", cssDefaultH1Size},
		{&s.H2Size, &s.H2SizePt, "--doclang-h2-size", cssDefaultH2Size},
		{&s.H3Size, &s.H3SizePt, "--doclang-h3-size", cssDefaultH3Size},
		{&s.H4Size, &s.H4SizePt, "--doclang-h4-size", cssDefaultH4Size},
	} {
		pt, _ := cssFontSizePt(h.fallback, body)
		if v, ok := themeCSSValue(vars, h.name); ok {
			if p, ok := cssFontSizePt(v, body); ok {
				pt = p
			} else {
				pt = body
			}
		}
		*h.pt = pt
		*h.dst = strconv.Itoa(docxHalfPoints(pt))
	}

	// La regla bajo h1, del tamaño de h1 que se acaba de leer.
	s.H1Rule = themeH1Rule(vars, s.H1SizePt)

	// Interlineado del cuerpo: 0 es "normal" (el sencillo de Word).
	s.BodyLineTwips = 0
	lineValue := cssDefaultLineHeight
	if v, ok := themeCSSValue(vars, "--doclang-line-height"); ok {
		lineValue = v
	}
	if pt, ok := cssLinePt(lineValue, body); ok {
		s.BodyLineTwips = docxClampLineTwips(int(math.Round(pt * twipsPerPoint)))
	}

	// Pesos: el respaldo del CSS es 700 para el título y h1 y 600 para h2 a
	// h4, negrita en Word (docxBoldFromWeight).
	for _, w := range []struct {
		dst      *bool
		name     string
		fallback string
	}{
		{&s.TitleBold, "--doclang-title-weight", cssDefaultTitleWeight},
		{&s.H1Bold, "--doclang-h1-weight", cssDefaultH1Weight},
		{&s.H2Bold, "--doclang-h2-weight", cssDefaultH2Weight},
		{&s.H3Bold, "--doclang-h3-weight", cssDefaultH3Weight},
		{&s.H4Bold, "--doclang-h4-weight", cssDefaultH4Weight},
	} {
		*w.dst, _ = docxBoldFromWeight(w.name, w.fallback)
		if v, ok := vars[w.name]; ok {
			if bold, ok := docxBoldFromWeight(w.name, v); ok {
				*w.dst = bold
			}
		}
	}

	// Fuentes. El cuerpo y el código ya los resolvió el estilo base (el
	// cableado de un embebido o styleFromThemeVariables); aquí van las
	// pilas completas, para describir cada fuente en fontTable.xml, y la
	// fuente de los títulos, que sin variable hereda la del cuerpo.
	s.BodyFontStack = cssDefaultBodyFontStack
	if v, ok := vars["--doclang-font-main"]; ok {
		s.BodyFontStack = v
	}
	s.CodeFontStack = cssDefaultCodeFontStack
	for _, name := range []string{"--doclang-code-font", "--doclang-font-code"} {
		if v, ok := vars[name]; ok {
			s.CodeFontStack = v
			break
		}
	}
	s.HeadingFontFamily, s.HeadingFontStack = s.FontFamily, s.BodyFontStack
	if v, ok := vars["--doclang-font-heading"]; ok {
		if f, ok := sanitizeThemeFont(v); ok {
			s.HeadingFontFamily, s.HeadingFontStack = f, v
		}
	}

	s.PageMargins = themeDOCXMargins(vars, body, s.PageSize, logger)

	// Índice: los colores de .toc, si se leen sobre el papel como texto.
	readable := func(name, literal string) string {
		if v, ok := themeCSSValue(vars, name); ok {
			if c, ok := sanitizeThemeColor(v); ok && contrastAtLeast(c, docxPaperColor, docxMinBodyRatio) {
				return c
			}
		}
		c, _ := sanitizeThemeColor(literal)
		return c
	}
	s.TOCTitleColor = readable("--doclang-toc-title-color", tocTitleLiteral)
	s.TOCLinkColor = readable("--doclang-toc-link-color", tocLinkLiteral)
	s.TOCSubColor = readable("--doclang-toc-subsection-color", tocSubsectionLiteral)

	// Salto después del índice. Sin la variable, el DOCX sí corta la hoja
	// (un valor por defecto solo de Word: en el PDF, sin ella, break-after
	// de .toc queda en auto y no corta). Con la variable manda su valor, como
	// en el PDF: los que fuerzan una hoja nueva dan el salto (Word no
	// distingue la hoja par de la impar en un salto de párrafo) y cualquier
	// otro (auto, avoid, o uno que el CSS descarta) lo quita.
	s.TOCBreakAfter = true
	if _, set := vars["--doclang-toc-break-after"]; set {
		s.TOCBreakAfter = false
		if v, ok := themeCSSValue(vars, "--doclang-toc-break-after"); ok {
			s.TOCBreakAfter = cssForcesPage(v)
		}
	}
}

// cssForcesPage dice si v, un break-after de CSS, empieza una hoja nueva.
func cssForcesPage(v string) bool {
	switch strings.ToLower(v) {
	case "page", "always", "left", "right", "recto", "verso":
		return true
	}
	return false
}

// resolveDOCXPageSize es el papel del DOCX en twips: page.size, o
// defaultSize (--default-page-size) si page.size no está o no se reconoce,
// o A4 (ver resolvePaperSize).
func resolveDOCXPageSize(page *ast.PageConfig, defaultSize string, logger util.Logger) domain.PageSize {
	w, h, ok := resolvePaperSize(page, defaultSize, func(declared string) {
		if defaultSize == "" {
			logger.Warn("DOCX: page.size %q is not a recognized paper size (e.g. A4, Letter, Legal) — keeping A4", declared)
			return
		}
		logger.Warn("DOCX: page.size %q is not a recognized paper size (e.g. A4, Letter, Legal) — using the default page size %s", declared, defaultSize)
	})
	if !ok {
		return domain.PageSizeA4
	}
	return domain.PageSize{
		Width:  int(math.Round(w * twipsPerInch)),
		Height: int(math.Round(h * twipsPerInch)),
	}
}

// themeDOCXMargins son los márgenes de la hoja en twips (arriba, derecha,
// abajo, izquierda): los del PDF (--doclang-print-page-margin o el margen por
// defecto del PDF) y, a la derecha y a la izquierda, el relleno de body al
// imprimir (--doclang-print-padding, 15mm sin la variable). Arriba y abajo
// ese relleno solo existe al principio y al final del documento, no en cada
// hoja, así que no se suma.
//
// El relleno es el padding de body, así que se resuelve como en el CSS: em
// contra la letra de body (bodyPt, el --doclang-print-font-size), rem contra
// la de la raíz y % contra el ancho de la caja que contiene a body (el papel
// menos los márgenes de la hoja), también arriba y abajo.
func themeDOCXMargins(vars map[string]string, bodyPt float64, paper domain.PageSize, logger util.Logger) [4]int {
	paperW := float64(paper.Width) / twipsPerInch
	paperH := float64(paper.Height) / twipsPerInch
	m := [4]float64{cssDefaultPageMarginIn, cssDefaultPageMarginIn, cssDefaultPageMarginIn, cssDefaultPageMarginIn}
	if tm, ok := themePageMargins(vars, paperW, paperH, logger); ok {
		// Word mide en twips enteros. Tras redondear cada lado, la hoja
		// todavía debe tener espacio para el contenido.
		rounded := docxMarginTwips(tm)
		if rounded[1]+rounded[3] < paper.Width && rounded[0]+rounded[2] < paper.Height {
			m = tm
		} else {
			logger.Warn("DOCX: %s deja la hoja sin área de contenido al redondear a twips", themePageMarginVariable)
		}
	}
	pad := themePrintPadding(vars, bodyPt, paperW-m[1]-m[3])
	// Con el relleno, la caja de texto conserva al menos una pulgada.
	if m[1]+pad[1]+m[3]+pad[3] <= paperW-1 {
		m[1] += pad[1]
		m[3] += pad[3]
	}
	return docxMarginTwips(m)
}

// themePrintPadding es el relleno de body al imprimir, en pulgadas (arriba,
// derecha, abajo, izquierda), con la letra de body en bodyPt puntos y widthIn
// entre los márgenes de la hoja.
func themePrintPadding(vars map[string]string, bodyPt, widthIn float64) [4]float64 {
	if v, ok := themeCSSValue(vars, "--doclang-print-padding"); ok {
		pad, err := parsePaddingShorthand(v, bodyPt, widthIn)
		if err != nil {
			return [4]float64{} // el CSS descarta el relleno
		}
		return pad
	}
	pad, _ := parseMarginShorthand(cssDefaultPrintPadding)
	return pad
}

func docxMarginTwips(m [4]float64) [4]int {
	var out [4]int
	for i, v := range m {
		out[i] = int(math.Round(v * twipsPerInch))
	}
	return out
}

// parsePaddingShorthand lee un padding de CSS de una a cuatro longitudes, en
// pulgadas. A diferencia de parseMarginShorthand (los márgenes de la hoja,
// donde em y % no tienen contra qué resolverse), acepta em (contra fontPt),
// rem (contra la raíz) y % (contra widthIn).
func parsePaddingShorthand(raw string, fontPt, widthIn float64) ([4]float64, error) {
	fields := strings.Fields(raw)
	if len(fields) == 0 || len(fields) > 4 {
		return [4]float64{}, fmt.Errorf("se esperaban de una a cuatro longitudes, hay %d", len(fields))
	}
	lengths := make([]string, len(fields))
	for i, f := range fields {
		lengths[i] = f
		n, unit, ok := cssNumberUnit(f)
		if !ok {
			continue
		}
		var in float64
		switch unit {
		case "em":
			in = n * fontPt / 72
		case "rem":
			in = n * cssRootFontPt / 72
		case "%":
			in = n / 100 * widthIn
		default:
			continue
		}
		if in < 0 {
			return [4]float64{}, fmt.Errorf("longitud negativa %q", f)
		}
		lengths[i] = strconv.FormatFloat(in, 'f', -1, 64) + "in"
	}
	return parseMarginShorthand(strings.Join(lengths, " "))
}

// applyPageGeometry configura la sección antes de calcular la caja de texto.
// El encabezado y el pie quedan a media pulgada del borde o, si el margen
// es menor, a la distancia del margen.
func (g *DOCXGenerator) applyPageGeometry(doc domain.Document) error {
	section, err := doc.DefaultSection()
	if err != nil {
		return fmt.Errorf("failed to get default section: %w", err)
	}
	if err := section.SetPageSize(g.style.PageSize); err != nil {
		return fmt.Errorf("failed to set DOCX page size: %w", err)
	}
	m := g.style.PageMargins
	if m == [4]int{} {
		return nil
	}
	margins := section.Margins()
	margins.Top, margins.Right, margins.Bottom, margins.Left = m[0], m[1], m[2], m[3]
	margins.Header = min(margins.Header, m[0])
	margins.Footer = min(margins.Footer, m[2])
	if err := section.SetMargins(margins); err != nil {
		g.logger.Warn("DOCX: no se pudieron poner los márgenes del tema: %v", err)
	}
	return nil
}

// applyDocumentStyles lleva la tipografía del tema a styles.xml: la fuente y
// el tamaño del cuerpo en docDefaults, la fuente, el tamaño, el peso y el
// color de cada título en los estilos Heading1 a Heading9 y Title (antes
// Calibri Light de docxgo), la fuente del cuerpo en Normal, Header y Footer,
// y los niveles del índice en TOC1 a TOC6. Los runs del documento ya traen
// su formato; los estilos son lo que Word usa para lo que se escriba o se
// regenere en Word (un título nuevo, el índice al actualizarlo).
//
// Heading1 lo comparten h1 y el título elevado al bloque de título
// (planDocumentTitle); Heading4 a Heading6 llevan el formato de h4. Un run
// en negrita la trae explícita, pero run.SetBold(false) no escribe nada y el
// run hereda la del estilo, así que un estilo compartido va en negrita solo
// si todos sus usos la llevan.
func (g *DOCXGenerator) applyDocumentStyles(doc domain.Document) {
	s := g.style
	if d, ok := doc.(interface{ SetDefaultFont(string) error }); ok {
		if err := d.SetDefaultFont(s.FontFamily); err != nil {
			g.logger.Warn("DOCX: no se pudo poner la fuente por defecto: %v", err)
		}
	}
	if d, ok := doc.(interface{ SetDefaultFontSize(int) error }); ok {
		if err := d.SetDefaultFontSize(g.parseSize(s.FontSizeBase)); err != nil {
			g.logger.Warn("DOCX: no se pudo poner el tamaño por defecto: %v", err)
		}
	}

	type styleSpec struct {
		id     string
		font   string
		size   int
		bold   *bool
		color  string
		indent int
		before int
		after  int
	}
	boolp := func(b bool) *bool { return &b }
	bodyPt := s.BodySizePt
	emTwips := func(em, pt float64) int { return int(math.Round(em * pt * twipsPerPoint)) }
	specs := []styleSpec{
		{id: domain.StyleIDNormal, font: s.FontFamily},
		{id: domain.StyleIDHeader, font: s.FontFamily, size: docxChromeHalfPoints()},
		{id: domain.StyleIDFooter, font: s.FontFamily, size: docxChromeHalfPoints()},
		{id: domain.StyleIDTitle, font: s.HeadingFontFamily, size: g.parseSize(s.TitleSize), bold: boolp(s.TitleBold), color: s.H1Color},
		{id: domain.StyleIDHeading1, font: s.HeadingFontFamily, size: g.parseSize(s.H1Size), bold: boolp(s.H1Bold && s.TitleBold), color: s.H1Color},
		{id: domain.StyleIDHeading2, font: s.HeadingFontFamily, size: g.parseSize(s.H2Size), bold: boolp(s.H2Bold), color: s.H2Color},
		{id: domain.StyleIDHeading3, font: s.HeadingFontFamily, size: g.parseSize(s.H3Size), bold: boolp(s.H3Bold), color: s.H3Color},
	}
	for _, id := range []string{domain.StyleIDHeading4, domain.StyleIDHeading5, domain.StyleIDHeading6, domain.StyleIDHeading7, domain.StyleIDHeading8, domain.StyleIDHeading9} {
		specs = append(specs, styleSpec{id: id, font: s.HeadingFontFamily, size: g.parseSize(s.H4Size), bold: boolp(s.H4Bold), color: s.H4Color})
	}
	for level := 1; level <= 6; level++ {
		specs = append(specs, styleSpec{
			id:     docxTOCStyleID(level),
			font:   s.FontFamily,
			size:   docxHalfPoints(docxTOCLevelSize(level) * bodyPt),
			bold:   boolp(level == 1),
			color:  docxTOCLevelColor(s, level),
			indent: emTwips(cssTOCIndentEm*float64(level-1), bodyPt),
			before: emTwips(docxTOCLevelMargin(level), bodyPt),
			after:  emTwips(docxTOCLevelMargin(level), bodyPt),
		})
	}

	g.styleSizes = map[string]int{}
	g.styleLines = map[string]int{}
	for level := 1; level <= 6; level++ {
		size := docxHalfPoints(docxTOCLevelSize(level) * bodyPt)
		g.styleLines[docxTOCStyleID(level)] = docxLineTwips(cssTOCLineHeight, float64(size)/2)
	}
	sm := doc.StyleManager()
	for _, spec := range specs {
		st, err := sm.GetStyle(spec.id)
		if err != nil {
			g.logger.Warn("DOCX: style %s not found: %v", spec.id, err)
			continue
		}
		if spec.font != "" {
			_ = st.SetFont(domain.Font{Name: spec.font})
		}
		ps, ok := st.(domain.ParagraphStyle)
		if !ok {
			continue
		}
		if spec.size > 0 {
			_ = ps.SetSize(spec.size)
			g.styleSizes[spec.id] = spec.size
		}
		if spec.bold != nil {
			_ = ps.SetBold(*spec.bold)
		}
		if spec.color != "" {
			_ = ps.SetColor(g.parseColor(spec.color))
		}
		if spec.indent > 0 {
			_ = ps.SetIndentation(domain.Indentation{Left: spec.indent})
		}
		if spec.before > 0 {
			_ = ps.SetSpacingBefore(spec.before)
		}
		if spec.after > 0 {
			_ = ps.SetSpacingAfter(spec.after)
		}
	}
}

// docxTOCStyleID es el estilo de un nivel del índice (TOC1 a TOC9).
func docxTOCStyleID(level int) string {
	return "TOC" + strconv.Itoa(min(max(level, 1), 9))
}

// docxTOCLevelSize es el tamaño de un nivel del índice en em del cuerpo.
func docxTOCLevelSize(level int) float64 {
	switch {
	case level <= 1:
		return 1
	case level == 2:
		return cssTOCLevel2Size
	default:
		return cssTOCLevel3Size
	}
}

// docxTOCLevelMargin es el espacio arriba y abajo de una entrada del índice,
// en em del cuerpo.
func docxTOCLevelMargin(level int) float64 {
	if level <= 1 {
		return cssTOCLevel1Margin
	}
	return cssTOCLevelNMargin
}

// docxTOCLevelColor es el color de un nivel del índice.
func docxTOCLevelColor(s DOCXStyle, level int) string {
	if level <= 1 {
		return s.TOCLinkColor
	}
	return s.TOCSubColor
}
