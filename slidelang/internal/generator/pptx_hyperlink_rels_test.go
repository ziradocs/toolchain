//go:build !js

// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"path/filepath"
	"regexp"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Un vínculo con formatos mezclados se escribe como varias corridas, y cada
// una llevaba su propia relación al mismo destino: cinco para
// [**neg** y *it* y `cod`](https://marcas.com). Ahora hay una relación por
// destino en cada lámina, cada a:hlinkClick apunta a una que existe y no
// queda ninguna sin a:hlinkClick.
func TestPPTXOneHyperlinkRelationshipPerTarget(t *testing.T) {
	src := "---\ntitle: Rels\nmode: flex\n---\n\n# Uno\n\n" +
		"Marcas [**neg** y *it* y `cod`](https://marcas.com) y otra vez [aquí](https://marcas.com).\n\n" +
		"- Viñeta [v](https://b.com)\n- Otra [**v**](https://b.com)\n\n" +
		"# Dos\n\nDe nuevo [m](https://marcas.com) y [*m*](https://marcas.com).\n"
	dir := t.TempDir()
	if err := New(util.NewNoop()).GenerateWithOptions(parseSlideLang(t, src), "pptx", dir, GeneratorOptions{AssetRoot: dir}, renderer.NewDefaultRenderContext()); err != nil {
		t.Fatalf("pptx: %v", err)
	}
	parts := pptxZipParts(t, filepath.Join(dir, "deck.pptx"))
	rel := regexp.MustCompile(`<Relationship Id="([^"]+)" Type="[^"]*/hyperlink" Target="([^"]*)"`)
	click := regexp.MustCompile(`<a:hlinkClick [^>]*r:id="([^"]+)"`)
	for slide, want := range map[string]map[string]bool{
		"slide1": {"https://marcas.com": true, "https://b.com": true},
		"slide2": {"https://marcas.com": true},
	} {
		targets := map[string]string{}
		for _, m := range rel.FindAllStringSubmatch(string(parts["ppt/slides/_rels/"+slide+".xml.rels"]), -1) {
			for id, target := range targets {
				if target == m[2] {
					t.Errorf("%s: %s and %s both point to %s", slide, id, m[1], target)
				}
			}
			targets[m[1]] = m[2]
		}
		if len(targets) != len(want) {
			t.Errorf("%s: hyperlink relationships %v, want one for each of %v", slide, targets, want)
		}
		used := map[string]bool{}
		runs := 0
		for _, m := range click.FindAllStringSubmatch(string(parts["ppt/slides/"+slide+".xml"]), -1) {
			runs++
			if _, ok := targets[m[1]]; !ok {
				t.Errorf("%s: a:hlinkClick r:id=%q has no relationship", slide, m[1])
			}
			used[m[1]] = true
		}
		for id := range targets {
			if !used[id] {
				t.Errorf("%s: relationship %s is not used by any a:hlinkClick", slide, id)
			}
		}
		if runs <= len(targets) {
			t.Errorf("%s: %d hyperlinked runs, want more runs than relationships (the case is runs sharing one)", slide, runs)
		}
	}
}
