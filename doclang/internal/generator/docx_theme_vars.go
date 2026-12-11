// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"regexp"
	"strings"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/core/v2/util"
)

// Estilos DOCX para temas externos.
//
// Los temas embebidos (professional, academic, technical, page-view) tienen un
// DOCXStyle cableado en docx_styles.go. Un tema externo (JSON cargado por
// themes/document/loader.go) solo trae variables CSS --doclang-*; aquí se
// traducen a un DOCXStyle partiendo de professional. Tamaños, espaciados y
// negritas no se derivan del tema: salen de professional.
//
// Los valores terminan interpolados en XML de Word, así que nada pasa sin
// sanearse: los colores solo se aceptan como #rgb o #rrggbb, y las fuentes
// como una familia de letras, dígitos, espacio y guion.

var (
	themeHexColorRe  = regexp.MustCompile(`^#([0-9A-Fa-f]{3}|[0-9A-Fa-f]{6})$`)
	themeFontNameRe  = regexp.MustCompile(`^[A-Za-z0-9 -]{1,64}$`)
	cssGenericFamily = map[string]bool{
		"serif": true, "sans-serif": true, "monospace": true, "cursive": true,
		"fantasy": true, "system-ui": true, "ui-serif": true, "ui-sans-serif": true,
		"ui-monospace": true, "ui-rounded": true, "emoji": true, "math": true,
		"fangsong": true, "inherit": true, "initial": true, "unset": true,
		"revert": true, "-apple-system": true, "blinkmacsystemfont": true,
		// Familias de emoji y símbolos: no sirven para texto corrido.
		"apple color emoji": true, "segoe ui emoji": true, "segoe ui symbol": true,
		"noto color emoji": true,
	}
)

// sanitizeThemeColor convierte "#rgb" o "#rrggbb" a "RRGGBB" en mayúsculas.
// Cualquier otra cosa (rgb(), var(), nombres, gradientes, url(), #rrggbbaa)
// devuelve "", false.
func sanitizeThemeColor(value string) (string, bool) {
	m := themeHexColorRe.FindStringSubmatch(strings.TrimSpace(value))
	if m == nil {
		return "", false
	}
	hex := strings.ToUpper(m[1])
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	return hex, true
}

// sanitizeThemeFont recorre el stack CSS y devuelve la primera familia que no
// sea utilizable: sin comillas, de letras ASCII, dígitos, espacio y guion (1 a
// 64 caracteres). Se saltan las familias genéricas de CSS (sans-serif,
// system-ui, ui-*, ...), las de emoji y símbolos, y cualquier nombre que no
// cumpla el formato (acentos, símbolos, caracteres fuera de ASCII); el valor
// nunca llega al XML. Si ninguna sirve, devuelve false.
func sanitizeThemeFont(value string) (string, bool) {
	for _, family := range splitCSSFamilies(value) {
		family = strings.TrimSpace(family)
		if len(family) >= 2 && (family[0] == '\'' || family[0] == '"') && family[len(family)-1] == family[0] {
			family = strings.TrimSpace(family[1 : len(family)-1])
		}
		if cssGenericFamily[strings.ToLower(family)] {
			continue
		}
		if !themeFontNameRe.MatchString(family) {
			continue // nombre que no se puede escribir en el XML: se salta
		}
		return family, true
	}
	return "", false
}

// splitCSSFamilies parte un stack CSS en sus familias, respetando las comillas.
func splitCSSFamilies(stack string) []string {
	var (
		out   []string
		quote rune
		start int
	)
	for i, r := range stack {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ',':
			out = append(out, stack[start:i])
			start = i + 1
		}
	}
	return append(out, stack[start:])
}

// Contraste mínimo (WCAG) de cada color de texto del DOCX. El papel es blanco:
// el DOCX no pinta el fondo de página (Word no lo imprime por defecto).
const (
	docxPaperColor    = "#FFFFFF"
	docxMinBodyRatio  = 4.5 // texto, enlaces, código inline, y texto sobre un fondo propio
	docxMinLargeRatio = 3.0 // texto claro y títulos
)

func contrastAtLeast(fg, bg string, min float64) bool {
	ratio, ok := a11y.ContrastRatio("#"+fg, bg)
	return ok && ratio >= min
}

// styleFromThemeVariables arma el DOCXStyle de un tema externo: parte de
// professional y reemplaza solo lo que el tema define con un valor válido.
func styleFromThemeVariables(vars map[string]string, logger util.Logger) DOCXStyle {
	style := GetStyleForTheme("professional", logger)

	color := func(dst *string, names ...string) {
		for _, name := range names {
			if v, ok := vars[name]; ok {
				if c, ok := sanitizeThemeColor(v); ok {
					*dst = c
					return
				}
			}
		}
	}
	font := func(dst *string, names ...string) {
		for _, name := range names {
			if v, ok := vars[name]; ok {
				if f, ok := sanitizeThemeFont(v); ok {
					*dst = f
					return
				}
			}
		}
	}

	// Tipografía. El HTML usa --doclang-code-font para el código;
	// --doclang-font-code es el nombre del contrato estándar.
	font(&style.FontFamily, "--doclang-font-main")
	font(&style.CodeFontFamily, "--doclang-code-font", "--doclang-font-code")

	// Texto sobre papel blanco: un color sin contraste suficiente se descarta
	// y queda el de professional. Un tema oscuro (texto claro, fondo oscuro)
	// no se puede pintar en un papel que el DOCX no oscurece.
	withContrast := func(dst *string, min float64, name string) bool {
		prev := *dst
		color(dst, name)
		if !contrastAtLeast(*dst, docxPaperColor, min) {
			*dst = prev
			return false
		}
		_, defined := sanitizeThemeColor(vars[name])
		return defined
	}
	withContrast(&style.H1Color, docxMinLargeRatio, "--doclang-h1-color")
	withContrast(&style.H2Color, docxMinLargeRatio, "--doclang-h2-color")
	withContrast(&style.H3Color, docxMinLargeRatio, "--doclang-h3-color")
	withContrast(&style.H4Color, docxMinLargeRatio, "--doclang-h4-color")
	withContrast(&style.TextColor, docxMinBodyRatio, "--doclang-text-color")
	withContrast(&style.TextLightColor, docxMinLargeRatio, "--doclang-text-light")
	linkFromTheme := withContrast(&style.LinkColor, docxMinBodyRatio, "--doclang-link-color")
	withContrast(&style.CodeInlineColor, docxMinBodyRatio, "--doclang-code-inline-color")

	// Pares fondo/texto: se toman los dos del tema o los dos de professional.
	// El texto se mide contra el fondo ya resuelto.
	pair := func(bgDst, fgDst *string, bgVar, fgVar string) {
		bg, okBg := sanitizeThemeColor(vars[bgVar])
		fg, okFg := sanitizeThemeColor(vars[fgVar])
		if okBg && okFg && contrastAtLeast(fg, "#"+bg, docxMinBodyRatio) {
			*bgDst, *fgDst = bg, fg
		}
	}
	pair(&style.CodeBlockBg, &style.CodeBlockColor, "--doclang-code-bg", "--doclang-code-color")
	pair(&style.TableHeaderBg, &style.TableHeaderColor, "--doclang-table-header-bg", "--doclang-table-header-color")

	// Tablas: borde y filas alternas. La fila alterna debe dejar legibles el
	// texto del cuerpo y, si el tema definió un enlace que se aceptó, los
	// enlaces. Con el azul de respaldo de professional no se mide: ninguna
	// franja pasaría nunca.
	//
	// professional ya no alterna filas: la fila alterna sale solo si el tema
	// la define y pasa el filtro.
	proBorder := style.TableBorderColor
	color(&style.TableBorderColor, "--doclang-table-border")
	if stripe, ok := sanitizeThemeColor(vars["--doclang-table-stripe-bg"]); ok &&
		contrastAtLeast(style.TextColor, "#"+stripe, docxMinBodyRatio) &&
		(!linkFromTheme || contrastAtLeast(style.LinkColor, "#"+stripe, docxMinBodyRatio)) {
		style.TableStripeBg = stripe
		style.TableStripeEnabled = true
	}
	// La regla bajo el encabezado: la del tema o, si no la define, su borde
	// (como el CSS); sin ninguno de los dos, la de professional.
	if style.TableBorderColor != proBorder {
		style.TableHeaderRule = style.TableBorderColor
	}
	color(&style.TableHeaderRule, "--doclang-table-header-rule")

	// Cita: barra y texto, con o sin fondo. --doclang-blockquote-* es lo que
	// lee el CSS del documento; --doclang-quote-* lo que definen los temas
	// de antes (el HTML deriva uno del otro, ver html_theme_bindings.go).
	keep := []string{style.LinkColor, style.CodeInlineColor}
	themeSurface(vars, &style.QuoteBg, &style.QuoteColor, &style.QuoteBorderColor, keep,
		[]string{"--doclang-blockquote-bg", "--doclang-quote-bg"},
		[]string{"--doclang-blockquote-color", "--doclang-quote-color"},
		[]string{"--doclang-blockquote-border", "--doclang-quote-border"})

	// Avisos: --doclang-callout-<tipo>-* y, si no, --doclang-alert-<tipo>-*.
	for _, kind := range []struct {
		name string
		dst  *DOCXCallout
	}{
		{"info", &style.CalloutInfo},
		{"warning", &style.CalloutWarning},
		{"danger", &style.CalloutDanger},
		{"success", &style.CalloutSuccess},
		{"tip", &style.CalloutTip},
	} {
		c := kind.dst
		themeSurface(vars, &c.Bg, &c.Ink, &c.Bar, keep,
			[]string{"--doclang-callout-" + kind.name + "-bg", "--doclang-alert-" + kind.name + "-bg"},
			[]string{"--doclang-callout-" + kind.name + "-color", "--doclang-alert-" + kind.name + "-color"},
			[]string{"--doclang-callout-" + kind.name + "-border", "--doclang-alert-" + kind.name + "-border"})
		c.Label = c.Ink
	}

	return style
}

// themeSurface resuelve una superficie con barra (cita o aviso) de un tema
// externo sobre los valores de professional que ya traen bg, fg y bar. Cada
// variable se busca en el orden de su lista y cuenta la primera que trae un
// color válido; "transparent" o cualquier otra cosa no es un color y deja la
// siguiente.
//
//   - Fondo y texto van juntos: el texto se mide contra el fondo que queda,
//     con el mínimo del cuerpo (4.5:1). Si el tema define los dos y se leen,
//     se toman los dos; si define solo uno, se toma si se lee con la otra
//     mitad de professional. Un fondo "" (sin fondo) es el papel blanco.
//   - Dentro del bloque, los vínculos y el código en línea conservan su
//     color (keep): un fondo nuevo se toma solo si también ellos se leen
//     sobre él (4.5:1).
//   - La barra separa la superficie del papel: se toma si llega a 3:1 sobre
//     el blanco, el mínimo de un objeto gráfico.
//
// Así un tema oscuro, cuyo texto claro no se lee en el papel, conserva los
// de professional, y también su fondo oscuro de aviso o de cita, donde los
// vínculos y el código en línea del documento (los de professional, porque
// los suyos no se leen en el papel) no se leerían.
func themeSurface(vars map[string]string, bg, fg, bar *string, keep []string, bgNames, fgNames, barNames []string) {
	first := func(names []string) (string, bool) {
		for _, name := range names {
			if c, ok := sanitizeThemeColor(vars[name]); ok {
				return c, true
			}
		}
		return "", false
	}
	paper := func(b string) string {
		if b == "" {
			return docxPaperColor
		}
		return "#" + b
	}
	// Un fondo "transparent" es sin fondo, y manda sobre los nombres que
	// siguen, como en el CSS.
	newBg, okBg := first(bgNames)
	for _, name := range bgNames {
		if v, ok := vars[name]; ok {
			if strings.EqualFold(strings.TrimSpace(v), "transparent") {
				newBg, okBg = "", true
			}
			break
		}
	}
	newFg, okFg := first(fgNames)
	keepReadable := func(b string) bool {
		for _, k := range keep {
			if !contrastAtLeast(k, paper(b), docxMinBodyRatio) {
				return false
			}
		}
		return true
	}
	switch {
	case okBg && okFg:
		if contrastAtLeast(newFg, paper(newBg), docxMinBodyRatio) && keepReadable(newBg) {
			*bg, *fg = newBg, newFg
		}
	case okBg:
		if contrastAtLeast(*fg, paper(newBg), docxMinBodyRatio) && keepReadable(newBg) {
			*bg = newBg
		}
	case okFg:
		if contrastAtLeast(newFg, paper(*bg), docxMinBodyRatio) {
			*fg = newFg
		}
	}
	if b, ok := first(barNames); ok && contrastAtLeast(b, docxPaperColor, docxMinLargeRatio) {
		*bar = b
	}
}

// resolveDOCXStyle elige el estilo: variables del tema para un tema externo,
// el estilo cableado por nombre para los embebidos.
func resolveDOCXStyle(themeName string, opts GeneratorOptions, logger util.Logger) DOCXStyle {
	if usesThemeVariables(opts) {
		return styleFromThemeVariables(opts.ThemeVariables, logger)
	}
	return GetStyleForTheme(themeName, logger)
}

// usesThemeVariables dice si el DOCX se estiliza desde las variables del tema.
func usesThemeVariables(opts GeneratorOptions) bool {
	return opts.ThemeExternal && len(opts.ThemeVariables) > 0
}
