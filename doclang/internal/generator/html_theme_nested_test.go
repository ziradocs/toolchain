// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/a11y"
	"go.ziradocs.com/doclang/v2/internal/inks"
	"go.ziradocs.com/doclang/v2/themes/document"
)

// nestedDarkVars es un tema externo oscuro con la forma de los que reportaron
// el defecto: tintas claras para la página, alertas warning/danger/success con
// su fondo claro literal (definido por el tema, sin color propio), tip sin
// definir, y el fondo del encabezado de la tabla igual al color de vínculo.
func nestedDarkVars() map[string]string {
	return map[string]string{
		"--doclang-page-bg":            "#0f172a",
		"--doclang-font-main":          "Arial",
		"--doclang-h1-color":           "#f1f5f9",
		"--doclang-text-color":         "#e2e8f0",
		"--doclang-text-light":         "#94a3b8",
		"--doclang-code-bg":            "#131d33",
		"--doclang-code-color":         "#e2e8f0",
		"--doclang-code-inline-bg":     "#131d33",
		"--doclang-code-inline-color":  "#93c5fd",
		"--doclang-table-border":       "#334155",
		"--doclang-table-stripe-bg":    "#131d33",
		"--doclang-table-header-bg":    "#8b7fff",
		"--doclang-table-header-color": "#0b0b10",
		"--doclang-link-color":         "#8b7fff",
		"--doclang-quote-bg":           "#131d33",
		"--doclang-quote-color":        "#e2e8f0",
		"--doclang-alert-info-bg":      "#131d33",
		"--doclang-alert-info-color":   "#e2e8f0",
		"--doclang-alert-warning-bg":   "#fffaf0",
		"--doclang-alert-danger-bg":    "#fff5f5",
		"--doclang-alert-success-bg":   "#f0fff4",
		"--doclang-danger-color":       "#fca5a5",
		"--doclang-info-color":         "#93c5fd",
		"--doclang-success-color":      "#6ee7b7",
		"--doclang-warning-color":      "#fcd34d",
		"--doclang-accent-color":       "#8b7fff",
	}
}

// Las alertas que el tema dejó claras siguen claras (es lo que el tema pidió),
// pero las tintas claras del tema no se leen ahí: cada alerta lleva las suyas.
func TestHTMLThemeVariables_InksInsideLightAlertsOfDarkTheme(t *testing.T) {
	in := nestedDarkVars()
	got := htmlThemeVariables(in, true)
	for kind, bg := range map[string]string{"warning": "#fffaf0", "danger": "#fff5f5", "success": "#f0fff4"} {
		if got["--doclang-callout-"+kind+"-bg"] != bg {
			t.Errorf("callout-%s-bg = %q, want el fondo claro del tema %s", kind, got["--doclang-callout-"+kind+"-bg"], bg)
		}
	}
	for _, kind := range []string{"warning", "danger", "success", "tip"} {
		bg := resolve(got, []string{"--doclang-callout-" + kind + "-bg", cssFallbacks["callout-"+kind+"-bg"]})
		for _, ink := range inks.Names {
			name := inks.Variable("callout-"+kind, ink)
			c, ok := got[name]
			if !ok {
				t.Errorf("%s no se derivó: %s del tema no se lee sobre %s", name, in["--doclang-"+ink+"-color"], bg)
				continue
			}
			if !reads(c, minTextContrast, bg) {
				t.Errorf("%s = %s no se lee sobre %s", name, c, bg)
			}
		}
	}
	// La alerta info es oscura: las tintas del tema se leen y no se tocan.
	for _, ink := range inks.Names {
		if v, ok := got[inks.Variable("callout-info", ink)]; ok {
			t.Errorf("callout-info-%s-color = %q: la tinta del tema ya se lee sobre #131d33", ink, v)
		}
	}
	checkPairs(t, "oscuro con alertas claras", in, true)
}

// Un vínculo en el encabezado de la tabla cuyo fondo es el color de vínculo
// del tema (1.00:1) toma un color que se lea ahí: aquí, el texto del
// encabezado, porque ni el del tema ni los azules de respaldo se leen.
func TestHTMLThemeVariables_TableHeaderLink(t *testing.T) {
	got := htmlThemeVariables(nestedDarkVars(), true)
	if got["--doclang-table-header-link-color"] != "#0b0b10" {
		t.Errorf("table-header-link-color = %q, want #0b0b10", got["--doclang-table-header-link-color"])
	}
	for _, ink := range inks.Names {
		if c := got[inks.Variable("table-header", ink)]; !reads(c, minTextContrast, "#8b7fff") {
			t.Errorf("table-header-%s-color = %q no se lee sobre #8b7fff", ink, c)
		}
	}
	// Si el vínculo del cuerpo se lee sobre el encabezado, no hace falta uno
	// propio.
	vars := nestedDarkVars()
	vars["--doclang-table-header-bg"] = "#1e293b"
	vars["--doclang-table-header-color"] = "#f1f5f9"
	if v, ok := htmlThemeVariables(vars, true)["--doclang-table-header-link-color"]; ok {
		t.Errorf("el vínculo del cuerpo se lee sobre #1e293b, salió table-header-link-color = %q", v)
	}
	// Con un degradado del tema (no se puede medir) no se deriva nada del
	// encabezado.
	vars["--doclang-table-header-bg"] = "linear-gradient(135deg, #1e293b 0%, #334155 100%)"
	got = htmlThemeVariables(vars, true)
	for k, v := range got {
		if strings.HasPrefix(k, "--doclang-table-header-") && vars[k] == "" {
			t.Errorf("sin fondo medible del encabezado se derivó %s = %q", k, v)
		}
	}
}

// El encabezado literal es gris claro con texto oscuro (antes, un degradado
// oscuro con texto blanco). Un tema que define solo una mitad del par y
// contaba con la otra no queda ilegible: se completa la que falta.
func TestHTMLThemeVariables_TableHeaderHalfPair(t *testing.T) {
	// Solo el texto, claro: sobre el gris literal no se lee.
	vars := nestedDarkVars()
	delete(vars, "--doclang-table-header-bg")
	vars["--doclang-table-header-color"] = "#f1f5f9"
	got := htmlThemeVariables(vars, true)
	if bg := got["--doclang-table-header-bg"]; !reads("#f1f5f9", minTextContrast, bg) {
		t.Errorf("table-header-bg = %q: el texto del tema #f1f5f9 no se lee ahí", bg)
	}
	// Solo el fondo, oscuro y medible: el texto es el blanco de antes.
	light := map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111", "--doclang-table-header-bg": "#1e3a8a"}
	if c := htmlThemeVariables(light, true)["--doclang-table-header-color"]; c != "#ffffff" {
		t.Errorf("table-header-color = %q, want #ffffff sobre #1e3a8a", c)
	}
	// Solo el fondo, un degradado: tampoco se puede medir el texto literal
	// oscuro, así que queda el blanco de antes.
	light["--doclang-table-header-bg"] = "linear-gradient(135deg, #667eea 0%, #764ba2 100%)"
	if c := htmlThemeVariables(light, true)["--doclang-table-header-color"]; c != "#ffffff" {
		t.Errorf("table-header-color = %q, want #ffffff sobre un degradado", c)
	}
	// Solo el fondo, claro: el texto literal oscuro se lee y no se toca.
	light["--doclang-table-header-bg"] = "#e0f2fe"
	if c, ok := htmlThemeVariables(light, true)["--doclang-table-header-color"]; ok {
		t.Errorf("table-header-color = %q: el literal #111827 se lee sobre #e0f2fe", c)
	}
}

// Un tema que define solo el texto del encabezado nunca queda ilegible: el
// fondo que resulta (el derivado o, si no se deriva ninguno, el gris literal)
// deja leer ese texto a 4.5:1, sea cual sea la paleta. Con un vínculo que no
// lo deja leer (#3498db con blanco da 3.2:1) el fondo es el texto del cuerpo,
// y sin ningún color del tema que sirva, el negro o el blanco.
func TestHTMLThemeVariables_TableHeaderTextOnlyAlwaysReads(t *testing.T) {
	palettes := map[string]map[string]string{
		"clara":             {"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#2c3e50", "--doclang-link-color": "#3498db"},
		"clara sin texto":   {"--doclang-page-bg": "#ffffff", "--doclang-link-color": "#3498db"},
		"clara, texto gris": {"--doclang-page-bg": "#fafafa", "--doclang-text-color": "#6b7280", "--doclang-link-color": "#60a5fa"},
		"oscura":            {"--doclang-page-bg": "#0f172a", "--doclang-text-color": "#e2e8f0", "--doclang-link-color": "#93c5fd"},
		"sin nada":          {},
	}
	fgs := []string{"#ffffff", "#f1f5f9", "#cbd5e1", "#9ca3af", "#777777", "#6b7280", "#374151", "#111827", "#000000"}
	for name, palette := range palettes {
		for _, fg := range fgs {
			vars := map[string]string{"--doclang-table-header-color": fg}
			for k, v := range palette {
				vars[k] = v
			}
			got := htmlThemeVariables(vars, true)
			if c := got["--doclang-table-header-color"]; c != fg {
				t.Errorf("%s, texto %s: table-header-color = %q, el del tema no se toca", name, fg, c)
			}
			bg := got["--doclang-table-header-bg"]
			if bg == "" {
				bg = tableHeaderBgLiteral
			}
			if !reads(fg, minTextContrast, bg) {
				t.Errorf("%s: el texto %s no se lee sobre el fondo del encabezado %s", name, fg, bg)
			}
		}
	}
	// El caso que lo destapó: blanco, hoja blanca y un vínculo que no deja
	// leerlo. El fondo sale del tema (su texto), no un negro ajeno.
	vars := map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#2c3e50", "--doclang-link-color": "#3498db", "--doclang-table-header-color": "#ffffff"}
	if bg := htmlThemeVariables(vars, true)["--doclang-table-header-bg"]; bg != "#2c3e50" {
		t.Errorf("table-header-bg = %q, want el texto del tema #2c3e50", bg)
	}
}

// Un texto de encabezado con transparencia o escrito como var() también
// recibe un fondo donde se lea. Antes a11y no podía medirlo, ningún candidato
// pasaba y no se fijaba fondo: un rgba(255,255,255,0.95) quedaba sobre el gris
// claro del CSS a 1.1:1. La prueba compone el texto como lo pinta el
// navegador, con el color efectivo escrito a mano (no con el código que lo
// resuelve), y exige 4.5:1 sobre el fondo que resulta: el derivado o, si no
// se fijó ninguno, el gris literal.
func TestHTMLThemeVariables_TableHeaderTextTranslucentOrVarReads(t *testing.T) {
	type rgba struct {
		r, g, b uint8
		a       float64
	}
	white := rgba{255, 255, 255, 1}
	// El texto literal del CSS (#111827): el que pinta el navegador cuando el
	// var() queda inválido (sin variable ni respaldo, o un ciclo).
	literal := rgba{0x11, 0x18, 0x27, 1}
	cases := []struct {
		name string
		fg   string
		vars map[string]string
		eff  rgba
	}{
		{"rgba blanco", "rgba(255,255,255,0.95)", nil, rgba{255, 255, 255, 0.95}},
		{"rgba negro", "rgba(0,0,0,0.85)", nil, rgba{0, 0, 0, 0.85}},
		{"hex de 8 dígitos", "#ffffffee", nil, rgba{255, 255, 255, float64(0xee) / 255}},
		{"hsla", "hsla(0, 0%, 100%, 0.9)", nil, rgba{255, 255, 255, 0.9}},
		{"rgb con barra", "rgb(255 255 255 / 90%)", nil, rgba{255, 255, 255, 0.9}},
		{"var de la hoja blanca", "var(--doclang-page-bg)", map[string]string{"--doclang-page-bg": "#ffffff"}, white},
		{"var del texto claro", "var(--doclang-text-color)", map[string]string{"--doclang-text-color": "#f8fafc"}, rgba{0xf8, 0xfa, 0xfc, 1}},
		{"var del texto oscuro", "var(--doclang-text-color)", map[string]string{"--doclang-text-color": "#1f2937"}, rgba{0x1f, 0x29, 0x37, 1}},
		{"var que no existe, con respaldo", "var(--no-existe, #ffffff)", nil, white},
		{"var con respaldo translúcido", "var(--no-existe, rgba(255, 255, 255, 0.9))", nil, rgba{255, 255, 255, 0.9}},
		{"cadena de dos var", "var(--doclang-th-ink)", map[string]string{"--doclang-th-ink": "var(--doclang-th-base)", "--doclang-th-base": "#ffffff"}, white},
		{"var que apunta a uno inválido cae a su respaldo", "var(--doclang-th-ink, #ffffff)", map[string]string{"--doclang-th-ink": "var(--no-existe)"}, white},
		{"ciclo", "var(--doclang-ciclo-a)", map[string]string{"--doclang-ciclo-a": "var(--doclang-ciclo-b)", "--doclang-ciclo-b": "var(--doclang-ciclo-a)"}, literal},
		{"ciclo por un respaldo", "var(--doclang-ciclo-a, #ffffff)", map[string]string{"--doclang-ciclo-a": "var(--doclang-ciclo-b, #000000)", "--doclang-ciclo-b": "var(--doclang-ciclo-a)"}, white},
		{"var que no existe, sin respaldo", "var(--no-existe)", nil, literal},
		{"negro translúcido sobre hoja oscura", "rgba(0, 0, 0, 0.9)", map[string]string{"--doclang-page-bg": "#0f172a"}, rgba{0, 0, 0, 0.9}},
	}
	palettes := map[string]map[string]string{
		"clara":             {"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#2c3e50", "--doclang-link-color": "#3498db"},
		"clara sin texto":   {"--doclang-page-bg": "#ffffff", "--doclang-link-color": "#3498db"},
		"clara, texto gris": {"--doclang-page-bg": "#fafafa", "--doclang-text-color": "#6b7280", "--doclang-link-color": "#60a5fa"},
		"oscura":            {"--doclang-page-bg": "#0f172a", "--doclang-text-color": "#e2e8f0", "--doclang-link-color": "#93c5fd"},
		"sin nada":          {},
	}
	over := func(fg rgba, bg string) string {
		r, g, b, ok := a11y.ParseColor(bg)
		if !ok {
			t.Fatalf("el fondo del encabezado %q no es un color opaco", bg)
		}
		mix := func(f, b uint8) uint8 { return uint8(fg.a*float64(f) + (1-fg.a)*float64(b) + 0.5) }
		return fmt.Sprintf("#%02x%02x%02x", mix(fg.r, r), mix(fg.g, g), mix(fg.b, b))
	}
	for pname, palette := range palettes {
		for _, c := range cases {
			vars := map[string]string{"--doclang-table-header-color": c.fg}
			for k, v := range palette {
				vars[k] = v
			}
			for k, v := range c.vars {
				vars[k] = v
			}
			got := htmlThemeVariables(vars, true)
			if v := got["--doclang-table-header-color"]; v != c.fg {
				t.Errorf("%s, %s: table-header-color = %q, el del tema no se toca", pname, c.name, v)
			}
			bg := got["--doclang-table-header-bg"]
			if bg == "" {
				bg = tableHeaderBgLiteral
			}
			ink := over(c.eff, bg)
			if r, _ := a11y.ContrastRatio(ink, bg); r < minTextContrast {
				t.Errorf("%s, %s: el texto %s se ve %s sobre el fondo del encabezado %s, %.2f:1", pname, c.name, c.fg, ink, bg, r)
			}
		}
	}
	// Un texto oscuro translúcido ya se lee sobre el gris: no se fija fondo.
	// Lo mismo uno que no se puede medir (inherit) y uno del todo
	// transparente, que ningún fondo arregla: quedan como hoy.
	for _, fg := range []string{"rgba(0,0,0,0.85)", "inherit", "color-mix(in srgb, white 50%, black)", "rgba(0,0,0,0)", "#ffffff00", "transparent"} {
		vars := map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-table-header-color": fg}
		if bg, ok := htmlThemeVariables(vars, true)["--doclang-table-header-bg"]; ok {
			t.Errorf("texto %s: se fijó table-header-bg = %q", fg, bg)
		}
	}
}

// Un tema externo que no define ninguna mitad del encabezado de la tabla lo
// recibe de su propia paleta (el fondo de la tabla con un poco de su texto, y
// su texto), claro u oscuro; antes recibía siempre el gris claro literal, una
// franja clara con texto oscuro dentro de una tabla oscura.
func TestHTMLThemeVariables_TableHeaderFromPalette(t *testing.T) {
	cases := []struct {
		name   string
		vars   map[string]string
		bg, fg string
	}{
		{"claro", map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111"}, "#f1f1f1", "#111111"},
		{"claro con tabla propia", map[string]string{"--doclang-page-bg": "#fbfaf5", "--doclang-text-color": "#2b2a26", "--doclang-table-bg": "#fbfaf5"}, "#efeee9", "#2b2a26"},
		// Sin --doclang-table-bg, la tabla oscura es la hoja derivada.
		{"oscuro", map[string]string{"--doclang-page-bg": "#1f2329", "--doclang-text-color": "#d8dee9"}, "#2a2e35", "#d8dee9"},
	}
	for _, c := range cases {
		got := htmlThemeVariables(c.vars, true)
		bg, fg := got["--doclang-table-header-bg"], got["--doclang-table-header-color"]
		if bg != c.bg || fg != c.fg {
			t.Errorf("%s: encabezado %s / %s, want %s / %s", c.name, bg, fg, c.bg, c.fg)
		}
		if !reads(fg, minTextContrast, bg) {
			t.Errorf("%s: el texto del encabezado %s no se lee sobre %s", c.name, fg, bg)
		}
	}
	// Sin texto del tema, o con una tabla que no se puede medir y sin hoja
	// medible, queda el par literal.
	for _, vars := range []map[string]string{
		{"--doclang-page-bg": "#ffffff"},
		{"--doclang-text-color": "#111111", "--doclang-table-bg": "linear-gradient(#fff, #eee)", "--doclang-page-surface-bg": "linear-gradient(#fff, #eee)"},
	} {
		for k, v := range htmlThemeVariables(vars, true) {
			if k == "--doclang-table-header-bg" || k == "--doclang-table-header-color" {
				t.Errorf("%v: se derivó %s = %q", vars, k, v)
			}
		}
	}
}

// La tecla hereda el texto de donde esté. Con un tema claro cuyo encabezado de
// tabla tiene texto claro, la tecla del encabezado quedaba claro sobre
// #f7f7f7 (1.02:1): lleva el texto del cuerpo.
func TestHTMLThemeVariables_KbdColorWhenAnInheritedTextFails(t *testing.T) {
	light := map[string]string{
		"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#0f172a",
		"--doclang-table-header-bg": "#0f172a", "--doclang-table-header-color": "#f1f5f9",
	}
	got := htmlThemeVariables(light, true)
	if got["--doclang-kbd-color"] != "#0f172a" {
		t.Errorf("kbd-color = %q, want el texto del cuerpo #0f172a", got["--doclang-kbd-color"])
	}
	if _, ok := got["--doclang-kbd-bg"]; ok {
		t.Error("el fondo literal de la tecla se lee con el texto del cuerpo: no se deriva")
	}
	// Si todos los textos que hereda se leen sobre su fondo, la tecla sigue
	// heredando.
	light["--doclang-table-header-color"] = "#0f172a"
	light["--doclang-table-header-bg"] = "#e2e8f0"
	if v, ok := htmlThemeVariables(light, true)["--doclang-kbd-color"]; ok {
		t.Errorf("kbd-color = %q: todos los textos heredados se leen sobre #f7f7f7", v)
	}
}

// Un color de tecla propio del tema cuenta al derivar el fondo: con texto
// oscuro en la tecla, el fondo literal claro se queda.
func TestHTMLThemeVariables_KbdBgFollowsThemeKbdColor(t *testing.T) {
	vars := minimalDarkVars()
	vars["--doclang-kbd-color"] = "#1a1a1a"
	if v, ok := htmlThemeVariables(vars, true)["--doclang-kbd-bg"]; ok {
		t.Errorf("kbd-bg = %q: el #1a1a1a del tema se lee sobre el literal #f7f7f7", v)
	}
	if got := htmlThemeVariables(minimalDarkVars(), true)["--doclang-kbd-bg"]; got != "#0f172a" {
		t.Errorf("sin color de tecla, kbd-bg = %q, want la hoja", got)
	}
}

// El código en línea pinta su propio fondo: se conserva la mitad del par que
// puso el tema y se ajusta la otra.
func TestHTMLThemeVariables_CodeInlinePair(t *testing.T) {
	onlyColor := minimalDarkVars()
	onlyColor["--doclang-code-inline-color"] = "#93c5fd"
	got := htmlThemeVariables(onlyColor, true)
	if bg := got["--doclang-code-inline-bg"]; !reads("#93c5fd", minTextContrast, bg) {
		t.Errorf("solo color: code-inline-bg = %q no deja leer #93c5fd", bg)
	}
	if _, ok := got["--doclang-code-inline-color"]; ok && got["--doclang-code-inline-color"] != "#93c5fd" {
		t.Error("se pisó el color del tema")
	}

	// Solo el fondo: el texto del tema, como referencia para que en el modo
	// oscuro del viewer (que cambia el fondo del código a #2d2d2d) siga al
	// texto claro de ese modo.
	onlyBg := minimalDarkVars()
	onlyBg["--doclang-code-inline-bg"] = "#1e293b"
	if c := htmlThemeVariables(onlyBg, true)["--doclang-code-inline-color"]; c != textColorRef {
		t.Errorf("solo fondo: code-inline-color = %q, want %s", c, textColorRef)
	}

	// Ninguna mitad: el rosa literal da 3.59:1 sobre su gris y 3.61:1 sobre
	// el fondo del modo oscuro. Un tema claro toma el texto del tema (como
	// referencia) sobre el gris; uno oscuro, el par completo: la hoja de
	// fondo y el texto del tema.
	light := map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#2c3e50"}
	got = htmlThemeVariables(light, true)
	if got["--doclang-code-inline-color"] != textColorRef {
		t.Errorf("sin par, tema claro: code-inline-color = %q, want %s", got["--doclang-code-inline-color"], textColorRef)
	}
	if v, ok := got["--doclang-code-inline-bg"]; ok {
		t.Errorf("sin par, tema claro: code-inline-bg = %q, debe quedar el gris literal", v)
	}
	got = htmlThemeVariables(minimalDarkVars(), true)
	if got["--doclang-code-inline-bg"] != "#0f172a" || got["--doclang-code-inline-color"] != textColorRef {
		t.Errorf("sin par, tema oscuro: bg=%q color=%q, want #0f172a y %s",
			got["--doclang-code-inline-bg"], got["--doclang-code-inline-color"], textColorRef)
	}
	// En el modo oscuro del viewer el fondo pasa a #2d2d2d y el texto a
	// #e0e0e0: se lee.
	if !reads(viewerDarkText, minTextContrast, viewerDarkCodeBg) {
		t.Error("el texto del modo oscuro no se lee sobre su fondo de código")
	}
	// El rosa oscuro (#c2185b) daría 2.34:1 en el modo oscuro: no se usa.
	for _, v := range []map[string]string{light, minimalDarkVars()} {
		if c := htmlThemeVariables(v, true)["--doclang-code-inline-color"]; c == codeInlineDeepColor {
			t.Error("el rosa oscuro empeora el modo oscuro del viewer")
		}
	}

	// Un par completo del tema no se toca, aunque no se lea.
	both := minimalDarkVars()
	both["--doclang-code-inline-bg"] = "#f6f8fa"
	both["--doclang-code-inline-color"] = "#e83e8c"
	got = htmlThemeVariables(both, true)
	if got["--doclang-code-inline-bg"] != "#f6f8fa" || got["--doclang-code-inline-color"] != "#e83e8c" {
		t.Error("se cambió un par de código en línea que el tema definió completo")
	}
}

// El bloque de código también pinta su fondo: un tema que lo aclara sin dar
// color dejaba el gris claro literal encima (1.09:1 sobre #f5f5f5).
func TestHTMLThemeVariables_CodeBlockPair(t *testing.T) {
	vars := map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#2c3e50", "--doclang-code-bg": "#f5f5f5"}
	if got := htmlThemeVariables(vars, true)["--doclang-code-color"]; got != textColorRef {
		t.Errorf("code-color = %q, want %s (sigue al modo oscuro del viewer)", got, textColorRef)
	}
	// Con el fondo oscuro literal el gris claro se lee: nada que derivar.
	if v, ok := htmlThemeVariables(minimalDarkVars(), true)["--doclang-code-color"]; ok {
		t.Errorf("code-color = %q: #d4d4d4 se lee sobre #1e293b", v)
	}
}

// Un tema oscuro sin tintas propias: los literales no se leen sobre su página
// y toma los respaldos claros.
func TestHTMLThemeVariables_DocumentInksOnDarkPage(t *testing.T) {
	got := htmlThemeVariables(minimalDarkVars(), true)
	for _, ink := range inks.Names {
		if got["--doclang-"+ink+"-color"] != inkLight[ink] {
			t.Errorf("%s-color = %q, want %s", ink, got["--doclang-"+ink+"-color"], inkLight[ink])
		}
	}
	// Las del tema mandan, aunque no se lean.
	vars := minimalDarkVars()
	vars["--doclang-danger-color"] = "#dc2626"
	if got := htmlThemeVariables(vars, true)["--doclang-danger-color"]; got != "#dc2626" {
		t.Errorf("se pisó la tinta del tema: %q", got)
	}
}

// Toda tinta que se deriva (--doclang-...-<tinta>-color) está en el
// vocabulario documentado (document.StandardVariables); las de superficie,
// además, son las que TestCSSFallbacksMatchCore busca en el CSS del core.
func TestHTMLThemeVariables_DerivedInksAreDocumented(t *testing.T) {
	known := map[string]bool{}
	for _, v := range document.StandardVariables {
		known[v] = true
	}
	for _, theme := range []map[string]string{nestedDarkVars(), darkExternalVars(), minimalDarkVars(), document.GetProfessionalTheme().Variables} {
		for k := range htmlThemeVariables(theme, true) {
			isInk := strings.HasSuffix(k, "-link-color")
			for _, ink := range inks.Names {
				isInk = isInk || strings.HasSuffix(k, "-"+ink+"-color")
			}
			if _, own := theme[k]; isInk && !own && !known[k] {
				t.Errorf("se derivó %s, que no está en document.StandardVariables", k)
			}
		}
	}
}

// Una tabla dentro de una alerta que conserva su fondo claro: con fondo del
// tema, la tabla ya no hereda el texto oscuro de la alerta (1.57:1 sobre la
// tabla oscura de un tema tipo Nord), y su vínculo se mide sobre la tabla.
func TestHTMLThemeVariables_TableInsideLightAlert(t *testing.T) {
	nord := map[string]string{
		"--doclang-page-bg": "#2e3440", "--doclang-text-color": "#d8dee9", "--doclang-h1-color": "#88c0d0",
		"--doclang-link-color": "#88c0d0", "--doclang-table-border": "#888888", "--doclang-font-main": "sans-serif",
		"--doclang-table-header-bg": "#3b4252", "--doclang-table-header-color": "#eceff4",
		"--doclang-code-bg": "#3b4252", "--doclang-code-color": "#e5e9f0",
	}
	got := htmlThemeVariables(nord, true)
	if got["--doclang-table-color"] != "#d8dee9" {
		t.Errorf("table-color = %q, want el texto del tema", got["--doclang-table-color"])
	}
	tableBg := resolve(got, []string{"--doclang-table-bg", "white"})
	stripe := resolve(got, []string{"--doclang-table-stripe-bg", "#f8fafc"})
	link := resolve(got, []string{"--doclang-table-link-color", "--doclang-body-link-color", "#0000ee"})
	if !reads(link, minTextContrast, tableBg, stripe) {
		t.Errorf("vínculo de la tabla %s no se lee sobre %s/%s", link, tableBg, stripe)
	}
	// Un tema claro sin fondo de tabla propio sigue heredando.
	if v, ok := htmlThemeVariables(map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111"}, true)["--doclang-table-color"]; ok {
		t.Errorf("table-color = %q sin fondo de tabla del tema", v)
	}
	checkPairs(t, "nord", nord, true)
}

// Un tema claro cuya fila alterna no deja leer su vínculo: la tabla lleva el
// suyo y el resto del documento conserva el vínculo del tema.
func TestHTMLThemeVariables_TableLinkInsteadOfLoweringBodyLink(t *testing.T) {
	midgray := map[string]string{
		"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111", "--doclang-h1-color": "#111111",
		"--doclang-link-color": "#1d4ed8", "--doclang-table-border": "#888888", "--doclang-font-main": "sans-serif",
		"--doclang-table-stripe-bg": "#9ca3af", "--doclang-code-bg": "#1e1e1e",
	}
	got := htmlThemeVariables(midgray, true)
	if got["--doclang-body-link-color"] != "#1d4ed8" {
		t.Errorf("body-link-color = %q, want el del tema #1d4ed8", got["--doclang-body-link-color"])
	}
	// La tabla es blanca: ahí se lee el del tema. Solo la fila alterna gris
	// lleva el suyo.
	if v, ok := got["--doclang-table-link-color"]; ok {
		t.Errorf("table-link-color = %q: #1d4ed8 se lee sobre la tabla blanca", v)
	}
	if c := got["--doclang-table-stripe-link-color"]; !reads(c, minTextContrast, "#9ca3af") {
		t.Errorf("table-stripe-link-color = %q no se lee sobre la fila alterna #9ca3af", c)
	}
	checkPairs(t, "midgray", midgray, true)
}

// La tecla pinta su propio fondo (medible) aunque el encabezado tenga un
// degradado del tema, y hereda su texto blanco: blanco sobre #f7f7f7 (1.07:1)
// cuenta para decidir el color de la tecla.
func TestHTMLThemeVariables_KbdInsideUnmeasurableHeader(t *testing.T) {
	light := map[string]string{
		"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#0f172a",
		"--doclang-table-header-bg": "linear-gradient(135deg, #667eea 0%, #764ba2 100%)",
	}
	if c := htmlThemeVariables(light, true)["--doclang-kbd-color"]; c != "#0f172a" {
		t.Errorf("kbd-color = %q, want el texto del cuerpo #0f172a", c)
	}
}

// Si ni las tintas de respaldo ni el texto de la superficie se leen, la
// tinta es el negro o el blanco, el que más contraste dé.
func TestHTMLThemeVariables_InkLastResortBlackOrWhite(t *testing.T) {
	vars := map[string]string{
		"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111",
		"--doclang-table-header-bg": "#767676", "--doclang-table-header-color": "#7a7a7a",
	}
	got := htmlThemeVariables(vars, true)
	want := blackOrWhite("#767676")
	if c := got[inks.Variable("table-header", "danger")]; c != want {
		t.Errorf("table-header-ink-danger = %q, want %s", c, want)
	}
}

// El código en línea con solo un color claro en un tema claro: ningún fondo
// claro lo deja leer, así que toma un fondo oscuro.
func TestHTMLThemeVariables_CodeInlineDarkBackgroundCandidate(t *testing.T) {
	vars := map[string]string{
		"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111",
		"--doclang-code-bg": "#f5f5f5", "--doclang-code-inline-color": "#f8fafc",
	}
	if bg := htmlThemeVariables(vars, true)["--doclang-code-inline-bg"]; !reads("#f8fafc", minTextContrast, bg) {
		t.Errorf("code-inline-bg = %q no deja leer #f8fafc", bg)
	}
}

// Un encabezado donde ni el vínculo del tema, ni los azules, ni el texto del
// propio encabezado llegan a 4.5:1 (#f8f8f2 sobre #6272a4 da 4.41:1): el
// vínculo toma el blanco o el negro.
func TestHTMLThemeVariables_TableHeaderLinkBlackOrWhite(t *testing.T) {
	vars := map[string]string{
		"--doclang-page-bg": "#282a36", "--doclang-text-color": "#f8f8f2", "--doclang-link-color": "#8be9fd",
		"--doclang-table-header-bg": "#6272a4", "--doclang-table-header-color": "#f8f8f2",
	}
	if c := htmlThemeVariables(vars, true)["--doclang-table-header-link-color"]; !reads(c, minTextContrast, "#6272a4") {
		t.Errorf("table-header-link-color = %q no se lee sobre #6272a4", c)
	}
}

// El índice estático va sin relleno; un tema externo cuyo índice tiene un
// fondo que se distingue de la página lo recibe (sin él, el texto tocaba el
// borde de la caja). Con el fondo igual a la página, transparente o sin
// medir, no; tampoco si el tema fija el relleno.
func TestHTMLThemeVariables_TOCPaddingWhenBackgroundShows(t *testing.T) {
	cases := []struct {
		vars map[string]string
		want string
	}{
		{map[string]string{"--doclang-page-bg": "#fbfaf5", "--doclang-text-color": "#2b2a26", "--doclang-toc-bg": "#f3f1e8"}, tocPaddingBoxed},
		{map[string]string{"--doclang-page-bg": "#1f2329", "--doclang-text-color": "#d8dee9", "--doclang-toc-bg": "#2b303b"}, tocPaddingBoxed},
		// Sin --doclang-toc-bg se pinta el literal #f8f9fa, que se distingue
		// de una página blanca.
		{map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111"}, tocPaddingBoxed},
		{map[string]string{"--doclang-page-bg": "#fbfaf5", "--doclang-text-color": "#2b2a26", "--doclang-toc-bg": "#fbfaf5"}, ""},
		{map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111", "--doclang-toc-bg": "transparent"}, ""},
		{map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111", "--doclang-toc-bg": "#eeeeee", "--doclang-toc-padding": "1em"}, ""},
	}
	for _, c := range cases {
		// Sin derivación queda lo que el tema define (o nada).
		want := c.want
		if want == "" {
			want = c.vars["--doclang-toc-padding"]
		}
		if got := htmlThemeVariables(c.vars, true)["--doclang-toc-padding"]; got != want {
			t.Errorf("%v: toc-padding = %q, want %q", c.vars, got, want)
		}
	}
}

// La marca de un aviso es un gráfico: 3:1 sobre su fondo. Con el borde del
// professional de antes (#ed8936 sobre #fffaf0, 2.45:1) la marca de
// warning toma el texto del aviso; las que llegan no se tocan.
func TestHTMLThemeVariables_AlertMarkReadsAsGraphic(t *testing.T) {
	got := htmlThemeVariables(legacyProfessionalVars(), true)
	if m := got["--doclang-callout-warning-mark"]; m == "" || !reads(m, minLargeContrast, got["--doclang-callout-warning-bg"]) {
		t.Errorf("callout-warning-mark = %q sobre %q, want un color a 3:1 o más", m, got["--doclang-callout-warning-bg"])
	}
	for _, kind := range []string{"info", "warning", "danger", "success", "tip"} {
		bg := got["--doclang-callout-"+kind+"-bg"]
		if bg == "" {
			bg = cssFallbacks["callout-"+kind+"-bg"]
		}
		mark := got["--doclang-callout-"+kind+"-mark"]
		if mark == "" {
			mark = got["--doclang-callout-"+kind+"-border"]
		}
		if mark == "" {
			mark = alertMarkLiterals[kind]
		}
		if !reads(mark, minLargeContrast, bg) {
			t.Errorf("%s: la marca %s no llega a 3:1 sobre %s", kind, mark, bg)
		}
		if _, set := got["--doclang-callout-"+kind+"-mark"]; set && reads(got["--doclang-callout-"+kind+"-border"], minLargeContrast, bg) {
			t.Errorf("%s: se derivó la marca aunque el borde ya llega a 3:1", kind)
		}
	}
	// Un tema que fija la marca gana.
	vars := legacyProfessionalVars()
	vars["--doclang-callout-warning-mark"] = "#ed8936"
	if got := htmlThemeVariables(vars, true)["--doclang-callout-warning-mark"]; got != "#ed8936" {
		t.Errorf("callout-warning-mark del tema = %q, want #ed8936", got)
	}
}

// La línea de autor y fecha del bloque de título es texto: 4.5:1 sobre la
// página. Con el gris del professional de antes (#718096 sobre blanco,
// 4.02:1) toma el texto del tema; con uno que se lee, no se toca.
func TestHTMLThemeVariables_TitleMetaReadable(t *testing.T) {
	got := htmlThemeVariables(legacyProfessionalVars(), true)
	if c := got["--doclang-title-meta-color"]; c != "#2c3e50" {
		t.Errorf("title-meta-color = %q, want el texto del tema #2c3e50", c)
	}
	// Sin --doclang-text-light se pinta el literal, que tampoco llega.
	if c := htmlThemeVariables(map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111"}, true)["--doclang-title-meta-color"]; c != "#111111" {
		t.Errorf("sin text-light: title-meta-color = %q, want #111111", c)
	}
	// En page-view el bloque va sobre el lienzo: se mide contra él también.
	pv := map[string]string{"--doclang-page-bg": "#d0d0d0", "--doclang-page-surface-bg": "#ffffff", "--doclang-text-color": "#111111", "--doclang-text-light": "#666666"}
	if c := htmlThemeVariables(pv, true)["--doclang-title-meta-color"]; c != "#111111" {
		t.Errorf("lienzo gris: title-meta-color = %q, want #111111 (#666666 da 3.72:1 sobre #d0d0d0 y 5.74:1 sobre la hoja)", c)
	}
	ok := map[string]string{"--doclang-page-bg": "#ffffff", "--doclang-text-color": "#111111", "--doclang-text-light": "#4b5563"}
	if c, set := htmlThemeVariables(ok, true)["--doclang-title-meta-color"]; set {
		t.Errorf("text-light legible: se derivó title-meta-color = %q", c)
	}
}
