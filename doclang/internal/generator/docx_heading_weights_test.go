// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/doclang/v2/themes/document"
)

const pesosTituloSource = `---
title: "Informe de pesos"
author: "Ana"
---

# Primera sección

Texto.

## Segundo nivel

### Tercer nivel con **fuerte**

#### Cuarto nivel

| A | B |
|---|---|
| 1 | 2 |
| 3 | 4 |
`

func parsePesosTitulo(t *testing.T) *ast.AST {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(pesosTituloSource, "pesos-titulo.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse: %v", d)
		}
	}
	return doc
}

// docxRunBold dice si el run del document.xml cuyo texto es text lleva
// negrita propia (docxRunRe y docxBoldRe: docx_delimiter_table_test.go).
func docxRunBold(t *testing.T, xml, text string) bool {
	t.Helper()
	for _, r := range docxRunRe.FindAllString(xml, -1) {
		if strings.Contains(r, ">"+text+"<") {
			return docxBoldRe.MatchString(r)
		}
	}
	t.Fatalf("no hay un run con el texto %q", text)
	return false
}

// docxStyleBold dice si el estilo styleID de styles.xml trae negrita.
func docxStyleBold(t *testing.T, styles, styleID string) bool {
	t.Helper()
	m := regexp.MustCompile(`(?s)<w:style [^>]*w:styleId="` + styleID + `".*?</w:style>`).FindString(styles)
	if m == "" {
		t.Fatalf("styles.xml no trae el estilo %s", styleID)
	}
	return docxBoldRe.MatchString(m)
}

// docxTableBottom es el borde de abajo de la tabla de datos (la que trae
// insideH; los avisos y las citas no lo traen).
func docxTableBottom(t *testing.T, xml string) string {
	t.Helper()
	for _, b := range regexp.MustCompile(`(?s)<w:tblBorders>.*?</w:tblBorders>`).FindAllString(xml, -1) {
		if strings.Contains(b, "<w:insideH") {
			return regexp.MustCompile(`<w:bottom [^>]*>`).FindString(b)
		}
	}
	t.Fatal("no hay tabla de datos")
	return ""
}

func TestDocxBoldFromWeight(t *testing.T) {
	for _, tc := range []struct {
		in       string
		bold, ok bool
	}{
		{"400", false, true},
		{"500", false, true},
		{"599", false, true},
		{"600", true, true},
		{" 700 ", true, true},
		{"1000", true, true},
		{"650.5", true, true},
		{"normal", false, true},
		{"Bold", true, true},
		{"bolder", true, true},
		{"lighter", false, true},
		{"+700", true, true},
		{"6e2", true, true},
		// "!important" es la marca de importancia, no parte del valor.
		{"900 !important", true, true},
		{"900 ! IMPORTANT", true, true},
		{"500 !important", false, true},
		// Inválidos en el CSS: el encabezado toma el 400 del cuerpo.
		{"", false, true},
		{"   ", false, true},
		{"600px", false, true},
		{"0", false, true},
		{"1001", false, true},
		{"NaN", false, true},
		{"infinity", false, true},
		{"!important", false, true},
		// El CSS no los escribe (saneador), dejan la variable sin valor
		// (palabras clave) o salen de una cuenta o de otra variable: el var()
		// toma su respaldo y queda la negrita de professional.
		{"700; }", false, false},
		{"url(x", false, false},
		{"var(--x)", false, false},
		{"var(--x, 400)", false, false},
		{"initial", false, false},
		{"inherit", false, false},
		{"Unset", false, false},
		{"revert", false, false},
		{"revert-layer", false, false},
		{"inherit !important", false, false},
		// Un "!" que no es "!important" invalida la declaración de la
		// variable: el var() toma su respaldo (Chromium da 600).
		{"900 !foo", false, false},
		{"300 !foo", false, false},
		{"calc(500 + 200)", false, false},
		{"calc(100 + 100)", false, false},
		{"min(700, 300)", false, false},
	} {
		bold, ok := docxBoldFromWeight("--doclang-h2-weight", tc.in)
		if bold != tc.bold || ok != tc.ok {
			t.Errorf("docxBoldFromWeight(%q) = %v, %v; want %v, %v", tc.in, bold, ok, tc.bold, tc.ok)
		}
	}
}

func TestDocxThemeRuleColor(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"#1f2937", "1F2937"},
		{"#123", "112233"},
		{"navy", "000080"},
		{"rgb(31 41 55)", "1F2937"},
		{"hsl(0 100% 50%)", "FF0000"},
		{"hsl(0, 100%, 50%)", "FF0000"},
		{"RGB(255 0 0 / 1)", "FF0000"},
		{"hwb(0 0% 0%)", "FF0000"},
		{"lab(50 40 30)", "BF5846"},
		// Lo que el CSS del documento descarta tampoco da regla en Word:
		// funciones que CSS no tiene y formas que el navegador no lee.
		{"hsv(0 100% 100%)", ""},
		{"hsva(0 100% 100% 1)", ""},
		{"rgb(0 0 0 0)", ""},
		{"rgb(255 0 0 1)", ""},
		{"hwb(0, 0%, 0%)", ""},
		{"rgb(0 0 0) inset", ""},
		{"red !important", ""},
		// Sin regla en Word: vacío, listas de sombra, saneador, y lo que
		// Word no puede pintar (alfa, currentcolor, var()).
		{"", ""},
		{"4px red", ""},
		{"red inset", ""},
		{"red, 0 0 9px blue", ""},
		{"red; }", ""},
		{"transparent", ""},
		{"rgba(31, 41, 55, 0.5)", ""},
		{"currentColor", ""},
		{"var(--doclang-text-color)", ""},
		{"var(--x, #333)", ""},
	} {
		got, ok := docxThemeRuleColor("--doclang-table-bottom-rule", tc.in)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("docxThemeRuleColor(%q) = %q, %v; want %q", tc.in, got, ok, tc.want)
		}
	}
}

// Un tema externo fija el peso de cada nivel. En Word, 600 o más es negrita
// y menos no; el estilo HeadingN pierde la negrita de docxgo cuando su nivel
// no la lleva, y un **fuerte** dentro del encabezado la conserva.
func TestDOCXExternalTheme_HeadingWeights(t *testing.T) {
	vars := externalThemeVars()
	vars["--doclang-title-weight"] = "400"
	vars["--doclang-h1-weight"] = "500" // h1 más ligero que h2
	vars["--doclang-h2-weight"] = "600"
	vars["--doclang-h3-weight"] = "normal"
	vars["--doclang-h4-weight"] = "bold"
	parts := docxXMLParts(t, parsePesosTitulo(t), externalOpts(vars))
	xml, styles := parts["word/document.xml"], parts["word/styles.xml"]

	for _, tc := range []struct {
		text string
		bold bool
	}{
		{"Informe de pesos", false},
		{"Primera sección", false},
		{"Segundo nivel", true},
		{"Tercer nivel con ", false},
		{"fuerte", true},
		{"Cuarto nivel", true},
	} {
		if got := docxRunBold(t, xml, tc.text); got != tc.bold {
			t.Errorf("run %q: negrita %v, want %v", tc.text, got, tc.bold)
		}
	}
	for id, want := range map[string]bool{"Heading1": false, "Heading2": true, "Heading3": false, "Heading4": true} {
		if got := docxStyleBold(t, styles, id); got != want {
			t.Errorf("estilo %s: negrita %v, want %v", id, got, want)
		}
	}
}

// El peso del título no cae en el de h1: con el título sin negrita, el
// título elevado al bloque de título (Heading1, como h1) sale sin negrita y
// el h1 de la sección siguiente la conserva aunque el estilo Heading1 ya no
// la traiga.
func TestDOCXExternalTheme_TitleWeightApartFromH1(t *testing.T) {
	doc := astSingleSection("Proyecto", "Proyecto")
	second := ast.NewContentBlock(doc.ContentBlocks[0].Position, "content")
	second.Title = "Siguiente"
	doc.ContentBlocks = append(doc.ContentBlocks, *second)

	vars := externalThemeVars()
	vars["--doclang-title-weight"] = "400"
	parts := docxXMLParts(t, doc, externalOpts(vars))
	xml := parts["word/document.xml"]

	if docxRunBold(t, xml, "Proyecto") {
		t.Error("el título elevado salió en negrita con --doclang-title-weight: 400")
	}
	if !docxRunBold(t, xml, "Siguiente") {
		t.Error("el h1 perdió la negrita: --doclang-title-weight no debe tocarlo")
	}
	if docxStyleBold(t, parts["word/styles.xml"], "Heading1") {
		t.Error("Heading1 conserva la negrita del estilo: el título elevado la heredaría")
	}
}

// Un peso que el CSS no escribe o que depende de otra variable deja la
// negrita de professional; uno vacío o inválido, como en el CSS, el peso del
// cuerpo (sin negrita).
func TestDOCXExternalTheme_RejectedOrEmptyWeight(t *testing.T) {
	vars := externalThemeVars()
	vars["--doclang-title-weight"] = "var(--x)"
	vars["--doclang-h1-weight"] = "700; } h1 { color: red"
	vars["--doclang-h2-weight"] = ""
	vars["--doclang-h3-weight"] = "600px"
	style := resolveDOCXStyle("mi-tema-externo", externalOpts(vars), newTestLogger())
	if !style.TitleBold || !style.H1Bold {
		t.Errorf("TitleBold=%v H1Bold=%v, want true, true", style.TitleBold, style.H1Bold)
	}
	if style.H2Bold || style.H3Bold {
		t.Errorf("H2Bold=%v H3Bold=%v, want false, false", style.H2Bold, style.H3Bold)
	}
	if !style.H4Bold {
		t.Error("H4Bold cambió sin la variable")
	}
}

// Palabras clave de CSS y cuentas: en el CSS el var() toma su respaldo, y en
// Word queda la negrita de professional. "!important" no es parte del valor.
func TestDOCXExternalTheme_KeywordAndImportantWeight(t *testing.T) {
	vars := externalThemeVars()
	vars["--doclang-title-weight"] = "revert"
	vars["--doclang-h1-weight"] = "calc(500 + 200)"
	vars["--doclang-h2-weight"] = "unset"
	vars["--doclang-h3-weight"] = "300 !important"
	vars["--doclang-h4-weight"] = "900 !important"
	style := resolveDOCXStyle("mi-tema-externo", externalOpts(vars), newTestLogger())
	if !style.TitleBold || !style.H1Bold || !style.H2Bold {
		t.Errorf("TitleBold=%v H1Bold=%v H2Bold=%v, want true (respaldo)", style.TitleBold, style.H1Bold, style.H2Bold)
	}
	if style.H3Bold || !style.H4Bold {
		t.Errorf("H3Bold=%v H4Bold=%v, want false, true", style.H3Bold, style.H4Bold)
	}
}

// El caso inverso del anterior: h1 sin negrita, título por omisión y sin
// elevar (distinto del primer encabezado). El título conserva la negrita
// aunque el estilo Heading1 ya no la traiga.
func TestDOCXExternalTheme_H1LightTitleDefault(t *testing.T) {
	vars := externalThemeVars()
	vars["--doclang-h1-weight"] = "400"
	parts := docxXMLParts(t, parsePesosTitulo(t), externalOpts(vars))
	xml := parts["word/document.xml"]
	if !docxRunBold(t, xml, "Informe de pesos") {
		t.Error("el título perdió la negrita")
	}
	if docxRunBold(t, xml, "Primera sección") {
		t.Error("h1 salió en negrita con --doclang-h1-weight: 400")
	}
	if docxStyleBold(t, parts["word/styles.xml"], "Heading1") {
		t.Error("Heading1 conserva la negrita del estilo: h1 la heredaría")
	}
}

// --doclang-table-bottom-rule es el borde de abajo de la tabla, del grueso
// de la regla del encabezado. Sin la variable, el borde de siempre.
func TestDOCXExternalTheme_TableBottomRule(t *testing.T) {
	vars := externalThemeVars()
	if got := docxTableBottom(t, buildDOCXXML(t, parsePesosTitulo(t), externalOpts(vars))); got != `<w:bottom w:val="single" w:sz="4" w:color="ABCDEF">` {
		t.Errorf("sin la variable: %s", got)
	}
	vars["--doclang-table-bottom-rule"] = "#1f2937"
	if got := docxTableBottom(t, buildDOCXXML(t, parsePesosTitulo(t), externalOpts(vars))); got != `<w:bottom w:val="single" w:sz="12" w:color="1F2937">` {
		t.Errorf("con la variable: %s", got)
	}
	for _, v := range []string{"", "4px red", "red inset", "red; }", "transparent", "var(--x)", "hsv(0 100% 100%)", "rgb(255 0 0 1)"} {
		vars["--doclang-table-bottom-rule"] = v
		if got := docxTableBottom(t, buildDOCXXML(t, parsePesosTitulo(t), externalOpts(vars))); got != `<w:bottom w:val="single" w:sz="4" w:color="ABCDEF">` {
			t.Errorf("con %q: %s", v, got)
		}
	}
	vars["--doclang-table-bottom-rule"] = "navy"
	if got := docxTableBottom(t, buildDOCXXML(t, parsePesosTitulo(t), externalOpts(vars))); got != `<w:bottom w:val="single" w:sz="12" w:color="000080">` {
		t.Errorf("con navy: %s", got)
	}
}

// Una tabla con solo encabezado también se cierra con la regla: la fila de
// encabezado lleva su regla abajo y la tabla su borde de cierre.
func TestDOCXExternalTheme_TableBottomRuleHeaderOnly(t *testing.T) {
	doc, diags := parser.New(util.NewNoop()).ParseDocument("# Tabla\n\n| A | B |\n|---|---|\n", "solo-encabezado.doclang")
	for _, d := range diags {
		if d.IsError() {
			t.Fatalf("parse: %v", d)
		}
	}
	vars := externalThemeVars()
	vars["--doclang-table-bottom-rule"] = "#1f2937"
	xml := buildDOCXXML(t, doc, externalOpts(vars))
	if n := strings.Count(xml, "<w:tr>") + strings.Count(xml, "<w:tr "); n != 1 {
		t.Fatalf("la tabla tiene %d filas, want 1 (solo encabezado)", n)
	}
	if got := docxTableBottom(t, xml); got != `<w:bottom w:val="single" w:sz="12" w:color="1F2937">` {
		t.Errorf("tabla con solo encabezado: %s", got)
	}
}

// Los temas de fábrica (y uno externo sin las variables nuevas) no cambian:
// todos los niveles en negrita, los estilos de docxgo sin tocar y la tabla
// cerrada con su borde.
func TestDOCXHeadingWeights_BuiltinsUnchanged(t *testing.T) {
	cases := map[string]GeneratorOptions{"externo sin pesos": externalOpts(externalThemeVars())}
	for _, name := range embeddedDOCXThemes {
		theme := document.GetTheme(name)
		cases[name] = GeneratorOptions{Theme: name, ThemeVariables: theme.Variables, ThemeExternal: theme.IsExternal}
	}
	for label, opts := range cases {
		style := resolveDOCXStyle(opts.Theme, opts, newTestLogger())
		if !style.TitleBold || !style.H1Bold || !style.H2Bold || !style.H3Bold || !style.H4Bold || style.TableBottomRule != "" {
			t.Errorf("%s: %+v", label, style)
		}
		parts := docxXMLParts(t, parsePesosTitulo(t), opts)
		for _, id := range []string{"Heading1", "Heading2", "Heading3", "Heading4"} {
			if !docxStyleBold(t, parts["word/styles.xml"], id) {
				t.Errorf("%s: el estilo %s perdió la negrita", label, id)
			}
		}
		for _, text := range []string{"Informe de pesos", "Primera sección", "Segundo nivel", "Cuarto nivel"} {
			if !docxRunBold(t, parts["word/document.xml"], text) {
				t.Errorf("%s: %q sin negrita", label, text)
			}
		}
	}
}
