//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Una imagen inline con un destino que el HTML bloquea sale como su texto
// alternativo, como en el HTML; antes salía como su Markdown. Y un
// encabezado ### escribe una imagen inline igual que la prosa (su Markdown,
// o su alt si está bloqueada): antes la borraba, y una imagen-vínculo
// dejaba "Sub [](https://b.com) fin." con el vínculo vacío en Markdown.
func TestPPTXInlineImagesLikeTheProse(t *testing.T) {
	src := "---\ntitle: Imágenes\nmode: flex\n---\n\n# Uno\n\n" +
		"Prosa ![a](img.png) y bloqueada ![b](javascript:alert(1)) fin.\n\n" +
		"Vínculo [![i](img.png)](https://b.com) y [![*q*](javascript:x)](https://q.com) fin.\n\n" +
		"### Sub [![i](img.png)](https://b.com) fin.\n\n" +
		"### Con ![c](img.png) y bloqueada ![d](javascript:alert(1)) fin.\n\n" +
		"- Viñeta ![e](javascript:x) fin.\n\n" +
		"| A | B |\n|---|---|\n| ![f](javascript:x) | [![g](img.png)](https://g.com) |\n"
	dir := t.TempDir()
	if err := New(util.NewNoop()).GenerateWithOptions(parseSlideLang(t, src), "pptx", dir, GeneratorOptions{AssetRoot: dir}, renderer.NewDefaultRenderContext()); err != nil {
		t.Fatalf("pptx: %v", err)
	}
	parts := pptxZipParts(t, filepath.Join(dir, "deck.pptx"))
	xml := string(parts["ppt/slides/slide1.xml"])
	var all []string
	for _, shape := range pptxSlideTexts(t, parts["ppt/slides/slide1.xml"]) {
		all = append(all, shape...)
	}
	joined := strings.Join(all, "\n")
	for _, want := range []string{
		"Prosa ![a](img.png) y bloqueada b fin.",
		"Vínculo ![i](img.png) y q fin.",
		"Sub ![i](img.png) fin.",
		"Con ![c](img.png) y bloqueada d fin.",
		"Viñeta e fin.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in\n%s", want, joined)
		}
	}
	for _, wrong := range []string{"javascript:", "[](", "![b]", "![d]", "![e]", "![f]"} {
		if strings.Contains(joined, wrong) {
			t.Errorf("the slide shows %q:\n%s", wrong, joined)
		}
	}
	// "q" (el alt de la imagen bloqueada dentro del vínculo) es el
	// hipervínculo, en cursiva; "Sub ![i](img.png)" lleva el suyo.
	if n := len(regexp.MustCompile(`<a:hlinkClick `).FindAllString(xml, -1)); n < 4 {
		t.Errorf("got %d hyperlinked runs, want at least 4 (b.com twice, q.com, g.com)", n)
	}
}
