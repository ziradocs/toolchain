// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"regexp"
	"strings"
	"testing"
)

// Límite conocido de --title con los ids únicos de encabezado (issue #267):
// el parser reparte los ids con el título de la fuente, así que una sección
// `# {{title}}` cuenta como "Notas" aunque --title la dibuje "Otra". Los ids
// siguen siendo únicos y cada enlace del TOC llega a su encabezado; lo que
// no se consigue es que `## Notas` conserve notas, así que un enlace del
// autor a #notas queda sin destino. Esta prueba fija las dos cosas: si
// alguna vez se reparten los ids con el título efectivo, el segundo id pasa
// a notas y hay que actualizarla (y el README y la ayuda de --title).
func TestTitleFlagKeepsHeadingIDsUnique(t *testing.T) {
	const src = "---\ntitle: Notas\n---\n\n# {{title}}\n\nVer [a](#notas).\n\n## Notas\n\nTexto.\n"
	out, err := runTitleBuild(t, src, "html", "--title", "Otra", "--toc")
	if err != nil {
		t.Fatal(err)
	}
	html := string(out)
	body := html[strings.Index(html, "<body"):]
	var ids []string
	seen := map[string]int{}
	for _, m := range regexp.MustCompile(`<h[1-6] id="([^"]*)"`).FindAllStringSubmatch(body, -1) {
		ids = append(ids, m[1])
		seen[m[1]]++
	}
	if strings.Join(ids, " ") != "otra notas-2" {
		t.Errorf("ids = %v, want [otra notas-2]", ids)
	}
	// El límite documentado: el [a](#notas) de la fuente iba a `## Notas`,
	// que ahora es notas-2, y ningún encabezado tiene notas, así que el
	// enlace queda sin destino.
	if !strings.Contains(body, `<a href="#notas">a</a>`) {
		t.Errorf("no está el enlace a #notas de la fuente")
	}
	if seen["notas"] != 0 {
		t.Errorf("un encabezado tiene #notas: el límite cambió, actualiza el README y la ayuda de --title")
	}
	all := map[string]bool{}
	for _, m := range regexp.MustCompile(`\bid="([^"]*)"`).FindAllStringSubmatch(body, -1) {
		if all[m[1]] {
			t.Errorf("id %q repetido", m[1])
		}
		all[m[1]] = true
	}
	// El TOC de --toc en HTML es el de la barra lateral del visor.
	links := regexp.MustCompile(`<a href="#([^"]*)" class="toc-link`).FindAllStringSubmatch(body, -1)
	if len(links) != 2 {
		t.Fatalf("el TOC tiene %d enlaces, want 2", len(links))
	}
	for _, l := range links {
		if seen[l[1]] != 1 {
			t.Errorf("el TOC enlaza #%s, que no es el id de un encabezado", l[1])
		}
	}
}

var (
	wBookmarkRe  = regexp.MustCompile(`<w:bookmarkStart [^>]*w:name="([^"]+)"`)
	wHyperlinkRe = regexp.MustCompile(`(?s)<w:hyperlink [^>]*w:anchor="([^"]+)"[^>]*>(.*?)</w:hyperlink>`)
)

// El otro lado de --title en el DOCX: la sección `# {{title}}` toma el id
// que deriva el valor de la bandera, en orden de documento con las demás
// secciones (los ids de nivel 2-6 se reservan antes). Con `title: Notas`,
// `# {{title}}`, `## Notas` y `# Otra`, `--title Otra` da otra a la sección
// {{title}}, notas-2 a `## Notas` y otra-2 a `# Otra`, así que [c](#otra)
// llega a la sección {{title}} y no a `# Otra`, igual que en el HTML. Esa
// sección se ve como Otra, igual que en el HTML (issue #565; antes el DOCX
// decía {{title}}). Antes de #267 el DOCX derivaba del título crudo (title) y
// [c](#otra) iba a `# Otra`.
func TestTitleFlagDOCXLinksFollowHeadingIDs(t *testing.T) {
	const src = "---\ntitle: Notas\n---\n\n# {{title}}\n\nVer [a](#notas), [b](#notas-2), [c](#otra).\n\n## Notas\n\nTexto.\n\n# Otra\n\nfin\n"
	doc := docxPart(t, mustTitleBuild(t, src, "docx", "--title", "Otra"), "word/document.xml")
	heading := map[string]string{}
	var order []string
	for _, p := range wParagraphRe.FindAllString(doc, -1) {
		if m := wBookmarkRe.FindStringSubmatch(p); m != nil {
			var text strings.Builder
			for _, tm := range wTextRe.FindAllStringSubmatch(p, -1) {
				text.WriteString(tm[1])
			}
			heading[m[1]] = text.String()
			order = append(order, m[1])
		}
	}
	if len(order) != 3 {
		t.Fatalf("marcadores = %v, want 3 encabezados", order)
	}
	links := map[string]string{}
	for _, m := range wHyperlinkRe.FindAllStringSubmatch(doc, -1) {
		var text strings.Builder
		for _, tm := range wTextRe.FindAllStringSubmatch(m[2], -1) {
			text.WriteString(tm[1])
		}
		links[text.String()] = m[1]
	}
	for text, want := range map[string]string{"b": order[1], "c": order[0]} {
		if links[text] != want {
			t.Errorf("[%s] va a %q (%q), want %q (%q); links: %v", text, links[text], heading[links[text]], want, heading[want], links)
		}
	}
	if heading[order[0]] != "Otra" || heading[order[1]] != "Notas" || !strings.HasSuffix(heading[order[2]], "Otra") {
		t.Errorf("encabezados = %v", heading)
	}
	// [a](#notas): ningún encabezado tiene notas (el límite de
	// TestTitleFlagKeepsHeadingIDsUnique), así que queda como texto.
	if _, ok := links["a"]; ok {
		t.Errorf("[a](#notas) es un hipervínculo a %q, y ningún encabezado tiene notas", links["a"])
	}
}

// Un documento sin letras latinas y sin ids repetidos da en Markdown lo
// mismo que antes de #267, byte a byte: sus encabezados toman ids de
// respaldo (seccion, seccion-N) y ningún vínculo apunta ahí, así que no
// declaran {#id}, que GFM mostraría en el título, y la tabla de contenido
// enlaza el título en minúsculas, que GFM y Pandoc resuelven. Las cadenas
// esperadas son la salida de doclang en main (a1ce36a), salvo los números con
// front matter: la primera sección se numera porque title: dice otra cosa.
func TestMarkdownFallbackAnchorsWithoutLinksMatchMain(t *testing.T) {
	const body = "# Введение\n\nТекст.\n\n## Цели\n\nТекст.\n\n# Результаты\n\nТекст.\n"
	for _, tc := range []struct {
		name, src string
		args      []string
		want      string
	}{
		{"front matter", "---\ntitle: Отчёт\n---\n\n" + body, nil,
			"---\ntitle: Отчёт\n---\n\n# Отчёт\n\n## Tabla de Contenidos\n\n- [1. Введение](#введение)\n- [2. Результаты](#результаты)\n\n## 1. Введение\n\nТекст.\n\n### Цели\n\n\nТекст.\n\n## 2. Результаты\n\nТекст.\n\n"},
		{"sin front matter", body, nil,
			"# Введение\n\nТекст.\n\n## Цели\n\n\nТекст.\n\n# Результаты\n\nТекст.\n\n"},
		{"sin front matter con --toc", body, []string{"--toc"},
			"# Tabla de Contenidos\n\n- [Введение](#введение)\n- [Результаты](#результаты)\n\n# Введение\n\nТекст.\n\n## Цели\n\n\nТекст.\n\n# Результаты\n\nТекст.\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(mustTitleBuild(t, tc.src, "markdown", tc.args...)); got != tc.want {
				t.Errorf("Markdown =\n%q\nwant (main)\n%q", got, tc.want)
			}
		})
	}
}
