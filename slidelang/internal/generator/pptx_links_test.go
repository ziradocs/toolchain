//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
	"go.ziradocs.com/core/v2/xref"
)

// Un vínculo del PPTX es su texto, sin su Markdown: con destino externo es un
// hipervínculo de PowerPoint (a:hlinkClick y una relación External en el
// .rels de la lámina); uno interno (#id, también el que deja un \ref), uno
// relativo y uno bloqueado son texto plano. Antes todo vínculo salía como
// Markdown literal: "[Ecuación 1](#eq-e)", "[web](https://example.com)". Vale
// para el título, la prosa, las viñetas, las celdas, un encabezado ### y una
// cita.
func TestPPTXLinksAreTextOrHyperlinks(t *testing.T) {
	src := "---\ntitle: Links\nmode: flex\n---\n\n" +
		"## Uno [web](https://example.com)\n\n" +
		"Texto con [web](https://example.com/a?b=1&c=2) y [interno](#dos) y **[neg](https://e.com)**.\n\n" +
		"- Viñeta [v](https://example.org)\n- Ref \\ref{eq-e}\n\n" +
		"### Sub [h](https://h.com)\n\n" +
		"| A | B |\n|---|---|\n| [c](https://c.com) | [i](#uno) |\n\n" +
		"> Cita [q](mailto:a@b.c)\n\n" +
		"<<math>>\nE = mc^2\nlabel: eq-e\n<<end>>\n\n---\n\n" +
		"## Dos\n\nVer \\ref{eq-e} y [mal](javascript:alert(1)) y [rel](docs/a.pdf).\n"
	doc := parseSlideLang(t, src)
	doc, err := xref.Transform(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := New(util.NewNoop()).GenerateWithOptions(doc, "pptx", dir, GeneratorOptions{AssetRoot: dir}, renderer.NewDefaultRenderContext()); err != nil {
		t.Fatalf("pptx: %v", err)
	}
	parts := pptxZipParts(t, filepath.Join(dir, "deck.pptx"))
	_ = os.RemoveAll(dir)

	rel := regexp.MustCompile(`<Relationship Id="([^"]+)" Type="[^"]*/hyperlink" Target="([^"]*)" TargetMode="External"`)
	click := regexp.MustCompile(`<a:hlinkClick [^>]*r:id="([^"]+)"`)
	for slide, want := range map[string]struct {
		texts   []string
		targets []string
	}{
		"slide1": {
			texts:   []string{"Uno web", "Texto con web y interno y neg.", "Viñeta v", "Ref Ecuación 1", "Sub h", "c", "i", "Cita q"},
			targets: []string{"https://c.com", "https://e.com", "https://example.com", "https://example.com/a?b=1&amp;c=2", "https://example.org", "https://h.com", "mailto:a@b.c"},
		},
		"slide2": {
			texts: []string{"Ver Ecuación 1 y mal y rel."},
		},
	} {
		xml := parts["ppt/slides/"+slide+".xml"]
		var all []string
		for _, shape := range pptxSlideTexts(t, xml) {
			all = append(all, shape...)
		}
		joined := strings.Join(all, "\n")
		if strings.Contains(joined, "](") {
			t.Errorf("%s: a link is still written as Markdown:\n%s", slide, joined)
		}
		for _, text := range want.texts {
			if !strings.Contains(joined, text) {
				t.Errorf("%s: missing %q in\n%s", slide, text, joined)
			}
		}
		targets := map[string]string{}
		for _, m := range rel.FindAllStringSubmatch(string(parts["ppt/slides/_rels/"+slide+".xml.rels"]), -1) {
			targets[m[1]] = m[2]
		}
		var got []string
		for _, m := range click.FindAllStringSubmatch(string(xml), -1) {
			target, ok := targets[m[1]]
			if !ok {
				t.Errorf("%s: hlinkClick %s has no hyperlink relationship", slide, m[1])
			}
			got = append(got, target)
		}
		sort.Strings(got)
		if strings.Join(got, " ") != strings.Join(want.targets, " ") {
			t.Errorf("%s: hyperlinks %q, want %q", slide, got, want.targets)
		}
	}
}
