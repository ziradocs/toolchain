//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"regexp"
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
		slide = int(html[m[2]] - '0')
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
