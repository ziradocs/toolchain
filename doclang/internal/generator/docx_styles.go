// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"

	"github.com/mmonterroca/docxgo/v2/domain"
	"go.ziradocs.com/core/v2/util"
)

// DOCXStyle representa los estilos aplicables a documentos DOCX
type DOCXStyle struct {
	// Typography
	FontFamily     string
	FontSize       string // e.g., "20" (half-points, so 20 = 10pt)
	FontSizeBase   string
	FontSizeCode   string
	CodeFontFamily string

	// Título del front matter (medios puntos). Va arriba de la línea de
	// autor y fecha, como el bloque de título del HTML y el PDF.
	TitleSize string
	// TitleBold es el peso del título: aparte de H1Bold, como en el HTML
	// (--doclang-title-weight y --doclang-h1-weight).
	TitleBold bool

	// Headings
	H1Size        string
	H1Color       string
	H1Bold        bool
	H1SpaceBefore string // Espaciado antes en puntos (1pt = 20 twips)
	H1SpaceAfter  string // Espaciado después en puntos
	H2Size        string
	H2Color       string
	H2Bold        bool
	H2SpaceBefore string
	H2SpaceAfter  string
	H3Size        string
	H3Color       string
	H3Bold        bool
	H3SpaceBefore string
	H3SpaceAfter  string
	H4Size        string
	H4Color       string
	H4Bold        bool
	H4SpaceBefore string
	H4SpaceAfter  string

	// Text
	TextColor       string
	TextLightColor  string
	LinkColor       string
	CodeInlineColor string
	CodeBlockColor  string
	CodeBlockBg     string // Color de fondo para código
	TextSpaceAfter  string // Espaciado después de párrafos normales
	ListIndent      string // Indentación para listas (en twips, 720 = 0.5")

	// Table
	TableHeaderColor   string
	TableHeaderBg      string
	TableHeaderRule    string // regla bajo la fila de encabezado, más marcada que el borde
	TableBottomRule    string // regla que cierra la tabla bajo su última fila ("" es el borde)
	TableBorderColor   string
	TableStripeEnabled bool
	TableStripeBg      string // Fondo de las filas pares cuando TableStripeEnabled

	// Cita: barra izquierda, texto y fondo ("" es sin fondo).
	QuoteBorderColor string
	QuoteColor       string
	QuoteBg          string

	// Tipografía, márgenes e índice del tema (applyThemeTypography; los
	// valores de arriba de un tema embebido son el punto de partida).
	//
	// BodySizePt y los *SizePt son los tamaños sin redondear a medios
	// puntos, para calcular de ellos los interlineados.
	BodySizePt  float64
	TitleSizePt float64
	H1SizePt    float64
	H2SizePt    float64
	H3SizePt    float64
	H4SizePt    float64
	// HeadingFontFamily es la fuente de los títulos (--doclang-font-heading
	// o, sin ella, la del cuerpo).
	HeadingFontFamily string
	// Las pilas CSS completas de cada fuente, para describirlas en
	// fontTable.xml (docx_fonts.go).
	BodyFontStack    string
	HeadingFontStack string
	CodeFontStack    string
	// BodyLineTwips es el interlineado mínimo del cuerpo en twips
	// (lineRule="atLeast", ver docxLineTwips); 0 es el sencillo de Word.
	BodyLineTwips int
	// PageSize son las dimensiones de la hoja en twips.
	PageSize domain.PageSize
	// PageMargins son los márgenes de la hoja en twips: arriba, derecha,
	// abajo, izquierda. Ceros: los de docxgo.
	PageMargins [4]int
	// Colores del índice: su título, el primer nivel y los demás.
	TOCTitleColor string
	TOCLinkColor  string
	TOCSubColor   string
	// TOCBreakAfter es el salto de página después del índice: sin
	// --doclang-toc-break-after, sí; con ella, solo con page, always, left,
	// right, recto o verso.
	TOCBreakAfter bool
	// H1Rule es la regla bajo cada h1 (--doclang-h1-border y
	// --doclang-h1-border-color, ver themeH1Rule); Sz 0 es sin regla.
	H1Rule docxRule

	// Avisos (bloques especiales), uno por tipo. Un tipo desconocido usa
	// el de info.
	CalloutInfo    DOCXCallout
	CalloutWarning DOCXCallout
	CalloutDanger  DOCXCallout
	CalloutSuccess DOCXCallout
	CalloutTip     DOCXCallout
}

// DOCXCallout son los colores de un tipo de aviso: la barra izquierda, el
// fondo, el texto del cuerpo ("" es el TextColor del tema) y el de su título
// o etiqueta.
type DOCXCallout struct {
	Bar   string
	Bg    string
	Ink   string
	Label string
}

// legacyCallouts son los colores que los avisos del DOCX tenían fijos para
// todos los temas (el color del título y un fondo que no se pintaba).
// academic, technical y page-view los conservan en la barra: solo cambia la
// estructura del aviso (barra, fondo y etiqueta en negritas, sin emoji). La
// etiqueta va sobre el fondo del aviso, donde el color de la barra no se lee
// (FF9800 da 1.97:1 sobre FFF3E0), así que toma el mismo tono oscurecido
// (legacyCallout).
var legacyCallouts = struct{ info, warning, danger, success, tip DOCXCallout }{
	info:    legacyCallout("1F77B4", "E6F4FF"),
	warning: legacyCallout("FF9800", "FFF3E0"),
	danger:  legacyCallout("F44336", "FFEBEE"),
	success: legacyCallout("4CAF50", "E8F5E9"),
	tip:     legacyCallout("9C27B0", "F3E5F5"),
}

// legacyCallout es un aviso con barra bar sobre el fondo bg y la etiqueta en
// el tono de la barra, oscurecido hasta leerse sobre bg.
func legacyCallout(bar, bg string) DOCXCallout {
	return DOCXCallout{Bar: bar, Bg: bg, Label: docxReadableShade(bar, bg)}
}

// docxReadableShade es color oscurecido con su mismo tono (los tres canales
// por el mismo factor, de 1% en 1%) hasta llegar a 4.5:1 sobre bg, el mínimo
// del cuerpo; color tal cual si ya llega. Así 1F77B4 queda 1E73AF, FF9800
// A16000, F44336 C8372C y 4CAF50 367C39 sobre sus fondos.
func docxReadableShade(color, bg string) string {
	var r, g, b int
	if _, err := fmt.Sscanf(color, "%02x%02x%02x", &r, &g, &b); err != nil {
		return color
	}
	for step := 100; step >= 0; step-- {
		f := float64(step) / 100
		c := fmt.Sprintf("%02X%02X%02X", int(float64(r)*f+0.5), int(float64(g)*f+0.5), int(float64(b)*f+0.5))
		if contrastAtLeast(c, "#"+bg, docxMinBodyRatio) {
			return c
		}
	}
	return "000000"
}

// GetStyleForTheme retorna los estilos DOCX basados en el tema HTML
func GetStyleForTheme(themeName string, logger util.Logger) DOCXStyle {
	switch themeName {
	case "professional":
		// Los mismos valores que el tema professional de
		// themes/document/themes.go (grises neutros con acento azul). Los
		// tamaños siguen la escala del PDF (título 2.5em, h1 1.9em, h2
		// 1.42em, h3 1.16em) sobre el cuerpo de 11 pt.
		return DOCXStyle{
			// Typography - Segoe UI modern
			FontFamily:     "Segoe UI",
			FontSize:       "22", // 11pt
			FontSizeBase:   "22", // 11pt for content
			FontSizeCode:   "20", // 10pt for code
			CodeFontFamily: "Consolas",

			TitleSize: "52", // 26pt
			TitleBold: true,

			H1Size:        "40", // 20pt
			H1Color:       "111827",
			H1Bold:        true,
			H1SpaceBefore: "440", // 22pt
			H1SpaceAfter:  "160", // 8pt
			H2Size:        "30",  // 15pt
			H2Color:       "111827",
			H2Bold:        true,
			H2SpaceBefore: "320", // 16pt
			H2SpaceAfter:  "100", // 5pt
			H3Size:        "25",  // 12.5pt
			H3Color:       "1F2937",
			H3Bold:        true,
			H3SpaceBefore: "260", // 13pt
			H3SpaceAfter:  "80",  // 4pt
			H4Size:        "22",  // 11pt
			H4Color:       "374151",
			H4Bold:        true,
			H4SpaceBefore: "200", // 10pt
			H4SpaceAfter:  "60",  // 3pt

			// Text
			TextColor:       "1F2937",
			TextLightColor:  "4B5563",
			LinkColor:       "1E4FA3",
			TextSpaceAfter:  "120", // 6pt después de párrafos
			ListIndent:      "720", // 0.5" indentación para listas
			CodeInlineColor: "1F2937",
			CodeBlockColor:  "1F2937",
			CodeBlockBg:     "F5F7F9",

			// Tabla: encabezado plano, sin filas alternas.
			TableHeaderColor:   "111827",
			TableHeaderBg:      "F1F3F6",
			TableHeaderRule:    "9AA3AF",
			TableBorderColor:   "D9DEE5",
			TableStripeEnabled: false,
			TableStripeBg:      "FFFFFF",

			// Cita con barra y sin fondo.
			QuoteBorderColor: "9AA3AF",
			QuoteColor:       "4B5563",

			// Avisos: --doclang-callout-<tipo>-{border,bg,color}.
			CalloutInfo:    DOCXCallout{Bar: "1E4FA3", Bg: "F1F6FD", Ink: "1B3A6B", Label: "1B3A6B"},
			CalloutWarning: DOCXCallout{Bar: "B7791F", Bg: "FDF7EC", Ink: "6B4410", Label: "6B4410"},
			CalloutDanger:  DOCXCallout{Bar: "C0392B", Bg: "FDF3F2", Ink: "7A1F16", Label: "7A1F16"},
			CalloutSuccess: DOCXCallout{Bar: "2F7D4F", Bg: "F1F8F3", Ink: "1F4D33", Label: "1F4D33"},
			CalloutTip:     DOCXCallout{Bar: "6B4FB3", Bg: "F6F4FB", Ink: "3F2F73", Label: "3F2F73"},
		}

	case "academic":
		return DOCXStyle{
			// Typography - Classic serif
			FontFamily:     "Georgia",
			FontSize:       "22", // 11pt
			FontSizeBase:   "22", // 11pt for content
			FontSizeCode:   "20", // 10pt for code
			CodeFontFamily: "Courier New",

			TitleSize: "44", // el tamaño de H1, como antes
			TitleBold: true,

			// Headings - Classic black
			H1Size:        "44", // 22pt
			H1Color:       "000000",
			H1Bold:        true,
			H1SpaceBefore: "360", // 18pt
			H1SpaceAfter:  "180", // 9pt
			H2Size:        "36",  // 18pt
			H2Color:       "1A1A1A",
			H2Bold:        true,
			H2SpaceBefore: "240", // 12pt
			H2SpaceAfter:  "120", // 6pt
			H3Size:        "28",  // 14pt
			H3Color:       "333333",
			H3Bold:        true,
			H3SpaceBefore: "180", // 9pt
			H3SpaceAfter:  "100", // 5pt
			H4Size:        "24",  // 12pt
			H4Color:       "4A4A4A",
			H4Bold:        true,
			H4SpaceBefore: "120", // 6pt
			H4SpaceAfter:  "80",  // 4pt

			// Text - High contrast
			TextColor:       "333333",
			TextLightColor:  "666666",
			LinkColor:       "0066CC",
			TextSpaceAfter:  "120", // 6pt
			ListIndent:      "720", // 0.5"
			CodeInlineColor: "C7254E",
			CodeBlockColor:  "000000",
			CodeBlockBg:     "F5F5F5",

			// Table - Classic black
			TableHeaderColor:   "FFFFFF",
			TableHeaderBg:      "333333",
			TableHeaderRule:    "CCCCCC",
			TableBorderColor:   "CCCCCC",
			TableStripeEnabled: true,
			TableStripeBg:      "F5F5F5",

			// Cita: la barra del --doclang-quote-border del tema; el texto,
			// el de siempre.
			QuoteBorderColor: "666666",
			QuoteColor:       "333333",

			CalloutInfo:    legacyCallouts.info,
			CalloutWarning: legacyCallouts.warning,
			CalloutDanger:  legacyCallouts.danger,
			CalloutSuccess: legacyCallouts.success,
			CalloutTip:     legacyCallouts.tip,
		}

	case "technical":
		return DOCXStyle{
			// Typography - Monospace
			FontFamily:     "Courier New",
			FontSize:       "22", // 11pt
			FontSizeBase:   "22", // 11pt for content
			FontSizeCode:   "22", // 11pt for code (same)
			CodeFontFamily: "Courier New",

			TitleSize: "36", // el tamaño de H1, como antes
			TitleBold: true,

			// Headings - Minimal
			H1Size:        "36", // 18pt
			H1Color:       "000000",
			H1Bold:        true,
			H1SpaceBefore: "240", // 12pt
			H1SpaceAfter:  "120", // 6pt
			H2Size:        "30",  // 15pt
			H2Color:       "1A1A1A",
			H2Bold:        true,
			H2SpaceBefore: "180", // 9pt
			H2SpaceAfter:  "100", // 5pt
			H3Size:        "26",  // 13pt
			H3Color:       "333333",
			H3Bold:        true,
			H3SpaceBefore: "120", // 6pt
			H3SpaceAfter:  "80",  // 4pt
			H4Size:        "22",  // 11pt
			H4Color:       "4A4A4A",
			H4Bold:        true,
			H4SpaceBefore: "100", // 5pt
			H4SpaceAfter:  "60",  // 3pt

			// Text - Monochrome
			TextColor:       "1A1A1A",
			TextLightColor:  "4A4A4A",
			LinkColor:       "0000EE", // Classic link blue
			TextSpaceAfter:  "100",    // 5pt
			ListIndent:      "720",    // 0.5"
			CodeInlineColor: "000000",
			CodeBlockColor:  "000000",
			CodeBlockBg:     "F0F0F0",

			// Table - Terminal style
			TableHeaderColor:   "00FF00", // Green terminal
			TableHeaderBg:      "000000",
			TableHeaderRule:    "333333",
			TableBorderColor:   "333333",
			TableStripeEnabled: true,
			TableStripeBg:      "F0F0F0",

			QuoteBorderColor: "666666",
			QuoteColor:       "1A1A1A",

			CalloutInfo:    legacyCallouts.info,
			CalloutWarning: legacyCallouts.warning,
			CalloutDanger:  legacyCallouts.danger,
			CalloutSuccess: legacyCallouts.success,
			CalloutTip:     legacyCallouts.tip,
		}

	case "page-view":
		return DOCXStyle{
			// Typography - Calibri (Word default)
			FontFamily:     "Calibri",
			FontSize:       "22", // 11pt
			FontSizeBase:   "22", // 11pt for content
			FontSizeCode:   "20", // 10pt for code
			CodeFontFamily: "Consolas",

			TitleSize: "44", // el tamaño de H1, como antes
			TitleBold: true,

			// Headings - Word blue
			H1Size:        "44",     // 22pt
			H1Color:       "1F4788", // Word blue
			H1Bold:        true,
			H1SpaceBefore: "360", // 18pt
			H1SpaceAfter:  "180", // 9pt
			H2Size:        "36",  // 18pt
			H2Color:       "2E5D9E",
			H2Bold:        true,
			H2SpaceBefore: "240", // 12pt
			H2SpaceAfter:  "120", // 6pt
			H3Size:        "30",  // 15pt
			H3Color:       "4472C4",
			H3Bold:        true,
			H3SpaceBefore: "180", // 9pt
			H3SpaceAfter:  "100", // 5pt
			H4Size:        "24",  // 12pt
			H4Color:       "5B9BD5",
			H4SpaceBefore: "120", // 6pt
			H4SpaceAfter:  "80",  // 4pt
			H4Bold:        true,

			// Text - Office style
			TextColor:       "000000",
			TextLightColor:  "595959",
			LinkColor:       "0563C1", // Word link blue
			TextSpaceAfter:  "120",    // 6pt
			ListIndent:      "720",    // 0.5"
			CodeInlineColor: "C7254E",
			CodeBlockColor:  "000000",
			CodeBlockBg:     "F2F2F2",

			// Table - Office blue
			TableHeaderColor:   "FFFFFF",
			TableHeaderBg:      "2F5597", // Office blue, un tono más oscuro (4472C4 queda en 4.4:1 con blanco)
			TableHeaderRule:    "8EAADB",
			TableBorderColor:   "8EAADB",
			TableStripeEnabled: true,
			TableStripeBg:      "D9E2F3",

			QuoteBorderColor: "0563C1",
			QuoteColor:       "000000",

			CalloutInfo:    legacyCallouts.info,
			CalloutWarning: legacyCallouts.warning,
			CalloutDanger:  legacyCallouts.danger,
			CalloutSuccess: legacyCallouts.success,
			CalloutTip:     legacyCallouts.tip,
		}

	default:
		logger.Warn("DOCX_STYLES", "Unknown theme '%s', using professional", themeName)
		return GetStyleForTheme("professional", logger)
	}
}

// callout son los colores del aviso de tipo kind (un details es neutro y
// un tipo desconocido usa los de info).
func (s DOCXStyle) callout(kind string) DOCXCallout {
	switch kind {
	case "details":
		// Un details no tiene colores propios en el CSS: .alert sin regla
		// de tipo, con la barra en el color del texto (currentColor), sin
		// fondo y el texto del cuerpo.
		return DOCXCallout{Bar: s.TextColor, Label: s.TextColor}
	case "warning":
		return s.CalloutWarning
	case "danger":
		return s.CalloutDanger
	case "success":
		return s.CalloutSuccess
	case "tip":
		return s.CalloutTip
	default:
		return s.CalloutInfo
	}
}
