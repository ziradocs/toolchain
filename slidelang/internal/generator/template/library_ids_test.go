// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package template

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/renderer"
)

// bundle lee un archivo de core/renderer/chromium/third_party desde la raíz
// del repo. Fuera del repo (el módulo descargado solo) no está, y la prueba
// se salta: la versión se sigue comprobando contra core.
func bundle(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "core", "renderer", "chromium", "third_party", rel))
	if err != nil {
		t.Skipf("no está el build de %s del repo: %v", rel, err)
	}
	return string(b)
}

// anchorShape es lo que xref.AnchorID puede dar.
var anchorShape = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Las listas de library_ids.go salen del build de mermaid que carga la
// plantilla: si cambia la versión, o si el build trae otro id fijo u otra
// familia attr("id","<prefijo>"+n) que una etiqueta pueda dar, esta prueba
// falla y hay que volver a sacarlas.
func TestLibraryIDsMatchTheBundles(t *testing.T) {
	if !strings.Contains(renderer.MermaidCDNScriptTag, "mermaid@"+mermaidIDsVersion+"/") {
		t.Fatalf("the template loads %s, the ids are from mermaid %s", renderer.MermaidCDNScriptTag, mermaidIDsVersion)
	}
	if !strings.Contains(renderer.MathCDNScriptTag, "mathjax@"+mathJaxIDsVersion+"/") {
		t.Fatalf("the template loads %s, the ids were checked against MathJax %s", renderer.MathCDNScriptTag, mathJaxIDsVersion)
	}
	mermaid := bundle(t, "mermaid/mermaid.min.js")
	fixed := map[string]bool{}
	for _, m := range regexp.MustCompile(`attr\("id","([^"]+)"\)`).FindAllStringSubmatch(mermaid, -1) {
		if anchorShape.MatchString(m[1]) {
			fixed[m[1]] = true
		}
	}
	var got []string
	for id := range fixed {
		got = append(got, id)
	}
	sort.Strings(got)
	if strings.Join(got, " ") != strings.Join(mermaidFixedIDs, " ") {
		t.Errorf("mermaid's fixed ids a label can give are %v, library_ids.go lists %v", got, mermaidFixedIDs)
	}
	listed := map[string]bool{}
	for _, f := range libraryIDFamilies {
		listed[f.evidence] = true
		src := mermaid
		if f.mathjax {
			src = bundle(t, "mathjax/tex-svg.js")
		}
		if !strings.Contains(src, f.evidence) {
			t.Errorf("family %s: the bundle no longer has %q", f.name, f.evidence)
		}
	}
	for _, m := range regexp.MustCompile(`attr\("id","([a-z][a-z0-9-]*)"\+`).FindAllStringSubmatch(mermaid, -1) {
		if !listed[m[0]] {
			t.Errorf("mermaid builds ids %s<…> (%s), which library_ids.go does not list", m[1], m[0])
		}
	}
	// MathJax: sus ids fijos llevan mayúsculas, así que una etiqueta no los
	// da.
	mathjax := bundle(t, "mathjax/tex-svg.js")
	for _, m := range regexp.MustCompile(`"(MJX-[^"]*|MathJax_[^"]*)"`).FindAllStringSubmatch(mathjax, -1) {
		if anchorShape.MatchString(m[1]) {
			t.Errorf("MathJax id %q is one a label can give", m[1])
		}
	}
}
