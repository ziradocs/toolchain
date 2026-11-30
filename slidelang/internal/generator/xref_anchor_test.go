//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// deckHTML compila src como el CLI (parser y xref.Transform) a HTML.
func deckHTML(t *testing.T, src string) string {
	t.Helper()
	doc, err := xref.Transform(parseSlideLang(t, src))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := New(util.NewNoop()).GenerateWithOptions(doc, "html", dir, GeneratorOptions{AssetRoot: dir}, renderer.NewDefaultRenderContext()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "deck.html"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// slideOf es el índice de la lámina en la que html tiene id="id", o -1.
func slideOf(html, id string) int {
	at := strings.Index(html, ` id="`+id+`"`)
	if at < 0 {
		return -1
	}
	slide := -1
	for _, m := range regexp.MustCompile(`id="slidelang-slide-(\d+)"`).FindAllStringSubmatchIndex(html, -1) {
		if m[0] > at {
			break
		}
		n, err := strconv.Atoi(html[m[2]:m[3]])
		if err != nil {
			return -1
		}
		slide = n
	}
	return slide
}

// Un \ref de un deck lleva a la figura, la tabla o la ecuación: el objeto
// numerado lleva el id de su etiqueta, el mismo que el href del \ref. Antes
// el deck no le ponía id y el vínculo no tenía destino.
func TestDeckRefsReachTheirObject(t *testing.T) {
	src := "---\nmode: strict\ntitle: \"Refs\"\n---\n\n" +
		"SLIDE content\n  title: \"Uno\"\n  TEXT\n    Ver \\ref{eq:einstein}, \\ref{fig:logo}, \\ref{fig:bloqueada} y \\ref{tab:datos}.\n\n" +
		"SLIDE content\n  title: \"Dos\"\n  <<math>>\n    E = mc^2\n    caption: \"Masa\"\n    label: \"eq:einstein\"\n  <<end>>\n  <<math>>\n    x = 1\n  <<end>>\n\n" +
		"SLIDE content\n  title: \"Tres\"\n" +
		"  IMAGE \"logo.png\" \"Logo\"\n    caption: \"El logo\"\n    label: \"fig:logo\"\n" +
		"  IMAGE \"javascript:alert(1)\" \"Bloqueada\"\n    label: \"fig:bloqueada\"\n" +
		"  TABLE\n    headers: [\"A\", \"B\"]\n    rows: [\n      [\"1\", \"2\"]\n    ]\n    caption: \"Datos\"\n    label: \"tab:datos\"\n"
	html := deckHTML(t, src)
	for _, tc := range []struct {
		id, element string
		slide       int
	}{
		{"eq-einstein", `<div class="slidelang-math-block" id="eq-einstein">`, 1},
		{"fig-logo", `<img id="fig-logo" src="logo.png"`, 2},
		{"fig-bloqueada", `<div id="fig-bloqueada" class="slidelang-image-blocked"`, 2},
		{"tab-datos", `<table id="tab-datos">`, 2},
	} {
		if !strings.Contains(html, `href="#`+tc.id+`"`) {
			t.Errorf("no \\ref links to #%s", tc.id)
		}
		if n := strings.Count(html, ` id="`+tc.id+`"`); n != 1 {
			t.Errorf("id=%q appears %d times, want 1", tc.id, n)
		}
		if !strings.Contains(html, tc.element) {
			t.Errorf("HTML lacks %s", tc.element)
		}
		if got := slideOf(html, tc.id); got != tc.slide {
			t.Errorf("id=%q is on slide %d, want %d", tc.id, got, tc.slide)
		}
	}
	// La ecuación sin label no lleva id.
	if !strings.Contains(html, `<div class="slidelang-math-block">\[x = 1\]`) {
		t.Errorf("the unlabeled equation changed")
	}
}

// Una ecuación en una columna tipada de grid también lleva su id, y una
// etiqueta sin caracteres para un id no dibuja id="".
func TestDeckRefAnchorsInColumnsAndEmptyAnchors(t *testing.T) {
	src := "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nVer \\ref{eq:b} y \\ref{日本}.\n\n" +
		"::: grid\n::: column typed\n<<math>>\ny = 2\nlabel: \"eq:b\"\n<<end>>\n:::\n::: column\nz\n:::\n:::\n\n" +
		"<<math>>\nw = 3\nlabel: \"日本\"\n<<end>>\n"
	html := deckHTML(t, src)
	if !strings.Contains(html, `<div class="slidelang-math-block" id="eq-b">`) {
		t.Errorf("the equation in a typed column has no id")
	}
	if strings.Contains(html, `id=""`) {
		t.Errorf("a label with no characters for an id drew id=\"\"")
	}
}

// slideOf cuenta láminas de más de un dígito, y una ecuación en la lámina 11
// lleva su id ahí.
func TestDeckRefAnchorPastSlideTen(t *testing.T) {
	var src strings.Builder
	src.WriteString("---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nVer \\ref{eq:once}.\n\n")
	for i := 1; i <= 11; i++ {
		fmt.Fprintf(&src, "# Lámina %d\n\nTexto %d.\n\n", i, i)
	}
	src.WriteString("<<math>>\nx = 11\nlabel: \"eq:once\"\n<<end>>\n")
	html := deckHTML(t, src.String())
	if got := slideOf(html, "eq-once"); got != 11 {
		t.Errorf("id=\"eq-once\" is on slide %d, want 11", got)
	}
}

// Una imagen bleed etiquetada se dibuja en la capa del fondo de su lámina, no
// en el flujo, y lleva su id ahí; sin fuente dibujable lleva el id en una
// marca vacía de esa capa. Con una ecuación más abajo cuya etiqueta da el
// mismo id, el \ref de la ecuación llega a la imagen, que va primero (lo
// que ANCHOR002 avisa).
func TestDeckRefReachesABleedImage(t *testing.T) {
	src := "---\nmode: strict\ntitle: \"Bleed\"\n---\n\n" +
		"SLIDE content\n  title: \"Uno\"\n  TEXT\n    Ver \\ref{fig:bleed}, \\ref{fig:roto} y \\ref{Fig: A!}.\n\n" +
		"SLIDE content\n  title: \"Dos\"\n  IMAGE \"fondo.png\" \"Fondo\"\n    label: \"fig:bleed\"\n    bleed: true\n" +
		"  IMAGE \"javascript:alert(1)\" \"Roto\"\n    label: \"fig:roto\"\n    bleed: true\n" +
		"  IMAGE \"otro.png\" \"Otro\"\n    label: \"fig:a\"\n    bleed: true\n\n" +
		"SLIDE content\n  title: \"Tres\"\n  <<math>>\n    x = 1\n    label: \"Fig: A!\"\n  <<end>>\n"
	html := deckHTML(t, src)
	for _, want := range []string{`<img id="fig-bleed" src="fondo.png"`, `<span id="fig-roto" class="slidelang-slide-bleed-anchor"></span>`, `<img id="fig-a" src="otro.png"`} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML lacks %s", want)
		}
	}
	for id, slide := range map[string]int{"fig-bleed": 1, "fig-roto": 1, "fig-a": 1} {
		if got := slideOf(html, id); got != slide {
			t.Errorf("id=%q is on slide %d, want %d", id, got, slide)
		}
	}
	if n := strings.Count(html, ` id="fig-a"`); n != 2 {
		t.Errorf("id=\"fig-a\" appears %d times, want 2 (the bleed image and the equation)", n)
	}
}

// Una etiqueta con el id de un elemento del visor no se lo quita al visor:
// el objeto sale sin id, y el contador y el botón Siguiente siguen siendo los
// únicos con el suyo.
func TestDeckLabelDoesNotTakeAViewerID(t *testing.T) {
	src := "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nVer \\ref{slidelang-current-slide} y \\ref{next-slide-btn}.\n\n" +
		"# Dos\n\n<<math>>\nx = 1\nlabel: \"slidelang-current-slide\"\n<<end>>\n\n<<math>>\ny = 2\nlabel: \"next-slide-btn\"\n<<end>>\n\n" +
		"<<math>>\nz = 3\nlabel: \"slidelang-slide-0\"\n<<end>>\n\n<<math>>\nw = 4\nlabel: \"eq:bien\"\n<<end>>\n"
	html := deckHTML(t, src)
	for _, id := range []string{"slidelang-current-slide", "slidelang-slide-0"} {
		if n := strings.Count(html, ` id="`+id+`"`); n != 1 {
			t.Errorf("id=%q appears %d times, want only the viewer's", id, n)
		}
	}
	if strings.Contains(html, `id="next-slide-btn"`) {
		t.Errorf("the equation took the id the viewer gives its Next button")
	}
	if !strings.Contains(html, `<div class="slidelang-math-block" id="eq-bien">`) {
		t.Errorf("an ordinary label lost its id")
	}
}

// Un id que mete mermaid al dibujar (el marcador #arrowhead de un
// sequenceDiagram) tampoco se lo gana una etiqueta: con una tabla
// label: "arrowhead" en la lámina del diagrama, la tabla sale sin id y
// marker-end="url(#arrowhead)" sigue llegando al marcador. Una etiqueta que
// solo empieza como un id del visor ("code block ejemplo") sí lleva el suyo.
func TestDeckLabelDoesNotTakeALibraryID(t *testing.T) {
	src := "---\nmode: strict\ntitle: \"Diagrama\"\n---\n\n" +
		"SLIDE content\n  title: \"Uno\"\n  TABLE\n    headers: [\"A\", \"B\"]\n    rows: [\n      [\"1\", \"2\"]\n    ]\n    label: \"arrowhead\"\n" +
		"  <<math>>\n    x = 1\n    label: \"code block ejemplo\"\n  <<end>>\n" +
		"  <<mermaid>>\n    sequenceDiagram\n      A->>B: hola\n  <<end>>\n"
	html := deckHTML(t, src)
	if strings.Contains(html, `id="arrowhead"`) {
		t.Errorf("the table took mermaid's arrowhead id")
	}
	if !strings.Contains(html, `<div class="slidelang-math-block" id="code-block-ejemplo">`) {
		t.Errorf("a label that only starts like a viewer id lost its id")
	}
}

// Un id de mermaid solo se reserva si el deck tiene un diagrama de mermaid,
// y flowchart-<nodo>-<n> solo para un nodo de sus flowcharts: sin diagramas,
// label: "database" lleva su id; con un flowchart de nodo login,
// flowchart:login-1 lo pierde y flowchart:otro-1 lo conserva.
func TestDeckLibraryIDsOnlyWithTheLibrary(t *testing.T) {
	math := func(label string) string {
		return "<<math>>\nx = 1\nlabel: \"" + label + "\"\n<<end>>\n\n"
	}
	front := "---\ntitle: Deck\nmode: flex\n---\n\n# Uno\n\nTexto.\n\n"
	plain := deckHTML(t, front+math("database")+math("edge1"))
	for _, id := range []string{"database", "edge1"} {
		if !strings.Contains(plain, `<div class="slidelang-math-block" id="`+id+`">`) {
			t.Errorf("a deck with no diagram dropped id=%q", id)
		}
	}
	diagram := deckHTML(t, front+math("database")+math("flowchart:login-1")+math("flowchart:otro-1")+
		"```mermaid\nflowchart LR\n  login --> panel\n```\n")
	for id, kept := range map[string]bool{"database": false, "flowchart-login-1": false, "flowchart-otro-1": true} {
		if got := strings.Contains(diagram, `<div class="slidelang-math-block" id="`+id+`">`); got != kept {
			t.Errorf("with a flowchart of node login, id=%q drawn = %v, want %v", id, got, kept)
		}
	}
}
