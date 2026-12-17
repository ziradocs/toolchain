// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// markdownMustContain compila src a Markdown y exige cada línea de want.
func markdownMustContain(t *testing.T, src string, opts GeneratorOptions, want ...string) string {
	t.Helper()
	md := generateMarkdownFromSource(t, src, opts)
	for _, w := range want {
		if !strings.Contains(md, w) {
			t.Errorf("falta %q en:\n%s", w, md)
		}
	}
	return md
}

// Una sección con {{variables}} en el título tiene en el HTML el id del
// título sustituido, que no es el que un lector deriva del {{p}} que deja el
// Markdown: con tabla de contenido lo declara aunque no se repita.
func TestMarkdownTOCDeclaresVariableTitleAnchor(t *testing.T) {
	const src = "---\nvariables:\n  p: Informe\n---\n\n# {{p}}\n\nTexto.\n\n# Otra\n\nTexto.\n"
	markdownMustContain(t, src, GeneratorOptions{TOC: true}, "# {{p}} {#informe}\n", "- [{{p}}](#informe)\n", "# Otra\n")
}

// Un `id:` declarado en strict siempre se escribe, aunque tenga la forma de
// un id de respaldo (seccion-N) y el título no tenga letras latinas.
func TestMarkdownStrictDeclaredFallbackShapedIDIsWritten(t *testing.T) {
	const src = "---\nmode: strict\n---\n\nSECTION \"Intro\"\n  TEXT\n    Texto.\n\nSECTION \"Детали\"\n  level: 2\n  id: seccion-7\n\n  TEXT\n    Fin.\n"
	markdownMustContain(t, src, GeneratorOptions{}, "## Детали {#seccion-7}\n")
}

// Cada forma de vínculo que la recolección reconoce hace que la segunda
// sección Notas declare su id: un <a href> crudo, una definición de
// referencia y un vínculo en el título de una sección.
func TestMarkdownLinkFormsDeclareRepeatedSection(t *testing.T) {
	for name, src := range map[string]string{
		"href":       "# Notas\n\nUno <a href=\"#notas-2\">ir</a>.\n\n# Notas\n\nDos.\n",
		"definición": "# Notas\n\nUno [ir][r].\n\n[r]: #notas-2\n\n# Notas\n\nDos.\n",
		"título":     "# Ver [dos](#notas-2)\n\nTexto.\n\n# Notas\n\nUno.\n\n# Notas\n\nDos.\n",
	} {
		t.Run(name, func(t *testing.T) {
			md := markdownMustContain(t, src, GeneratorOptions{}, "# Notas {#notas-2}\n")
			if strings.Count(md, "{#") != 1 {
				t.Errorf("solo la segunda sección Notas declara su id:\n%s", md)
			}
		})
	}
}

// Dos secciones sin letras ni dígitos con tabla de contenido: la segunda
// declara su id (seccion-2) y la tabla la enlaza; la primera queda como antes.
func TestMarkdownTOCRepeatedSymbolOnlySections(t *testing.T) {
	const src = "# 🚀\n\nUno.\n\n# 🚀\n\nDos.\n"
	md := markdownMustContain(t, src, GeneratorOptions{TOC: true}, "# 🚀 {#seccion-2}\n", "- [🚀](#seccion-2)\n", "- [🚀](#🚀)\n")
	if strings.Contains(md, "{#seccion}") {
		t.Errorf("la primera sección declara {#seccion}:\n%s", md)
	}
}

// Issue #564, caso 1: la repetición cuenta también los encabezados de nivel
// 2-6. Un `## Введение` antes de la sección `# Введение` se queda en Pandoc
// y en GFM con #введение, así que la entrada de la tabla de contenido de la
// sección enlaza su id (seccion-2) y la sección lo declara.
func TestMarkdownTOCRepetitionCountsSubheadings(t *testing.T) {
	const src = "# Intro\n\nTexto.\n\n## Введение\n\nTexto.\n\n# Введение\n\nTexto.\n"
	md := markdownMustContain(t, src, GeneratorOptions{TOC: true}, "- [Введение](#seccion-2)\n", "# Введение {#seccion-2}\n", "## Введение\n")
	if strings.Contains(md, "{#seccion}") {
		t.Errorf("el ## Введение declara {#seccion} sin que nada apunte ahí:\n%s", md)
	}
}

// Issue #564, caso 2: Pandoc numera los repetidos sin {#id} con -1, -2… y a
// un encabezado sin letras le da "section". Cuando así se queda con el id al
// que apunta un vínculo o la tabla de contenido, el encabezado que lo toma
// declara su propio id; un {#id} en el destino no bastaría, porque Pandoc
// lleva el vínculo al primero con ese id.
func TestMarkdownPandocNumberingDoesNotTakeLinkedID(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		opts GeneratorOptions
		want []string
		decl int
	}{
		{"anexo-1", "# Anexo\n\nVer [x](#anexo-1).\n\n# Anexo\n\nDos.\n\n# Anexo 1\n\nTres.\n", GeneratorOptions{},
			[]string{"# Anexo {#anexo-2}\n", "# Anexo 1\n"}, 1},
		// Declarar el segundo Anexo deja anexo-1 al tercero: también declara.
		{"tres anexos", "# Anexo\n\nVer [x](#anexo-1).\n\n# Anexo\n\nDos.\n\n# Anexo\n\nTres.\n\n# Anexo 1\n\nCuatro.\n", GeneratorOptions{},
			[]string{"# Anexo {#anexo-2}\n", "# Anexo {#anexo-3}\n", "# Anexo 1\n"}, 2},
		{"emoji", "# Intro\n\nVer [x](#section).\n\n## 🚀\n\nUno.\n\n## Section\n\nDos.\n", GeneratorOptions{},
			[]string{"## 🚀 {#seccion}\n", "## Section {#section}\n"}, 2},
		{"emoji con tabla", "# 🚀\n\nUno.\n\n# Section\n\nDos.\n", GeneratorOptions{TOC: true},
			[]string{"# 🚀 {#seccion}\n", "- [🚀](#seccion)\n", "- [Section](#section)\n", "# Section\n"}, 1},
		{"dígitos", "# 2024\n\nVer [x](#section).\n\n# Section\n\nDos.\n", GeneratorOptions{},
			[]string{"# 2024 {#2024}\n", "# Section\n"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			md := markdownMustContain(t, tc.src, tc.opts, tc.want...)
			if got := strings.Count(md, "{#"); got != tc.decl {
				t.Errorf("%d {#id}, want %d:\n%s", got, tc.decl, md)
			}
		})
	}
	// Sin vínculo ni tabla de contenido, nada cambia.
	const plain = "# Anexo\n\nUno.\n\n# Anexo\n\nDos.\n\n# Anexo 1\n\nTres.\n"
	if got := generateMarkdownFromSource(t, plain, GeneratorOptions{}); strings.Contains(got, "{#") {
		t.Errorf("sin nada que apunte, un encabezado declara su id:\n%s", got)
	}
}

// Issue #564, caso 3: un vínculo dentro de un bloque de código, de un code
// span o de un comentario HTML no es vínculo en el Markdown, así que no hace
// declarar {#id}. Sin cierre (un backtick o un comentario que no cierran) sí
// cuenta, y también tras un backtick escapado.
func TestMarkdownLinksInCodeOrCommentsDoNotDeclare(t *testing.T) {
	const doc = "# Notas\n\nUno.\n\n# Notas\n\n%s\n"
	for name, body := range map[string]string{
		"cerca":      "```\n[x](#notas-2)\n```",
		"code span":  "Código `[y](#notas-2)` aquí.",
		"doble":      "Código ``a ` [y](#notas-2)`` aquí.",
		"comentario": "<!-- [z](#notas-2) -->",
		"multilínea": "<!--\n[z](#notas-2)\n-->",
		"href":       "`<a href=\"#notas-2\">c</a>`",
	} {
		t.Run(name, func(t *testing.T) {
			if md := generateMarkdownFromSource(t, fmt.Sprintf(doc, body), GeneratorOptions{}); strings.Contains(md, "{#") {
				t.Errorf("un vínculo en código o comentario declara {#id}:\n%s", md)
			}
		})
	}
	for name, body := range map[string]string{
		"backtick sin cierre":   "Un ` suelto y [y](#notas-2).",
		"backtick escapado":     "Un \\`no es código [y](#notas-2)`.",
		"comentario sin cierre": "Un <!-- abierto y [z](#notas-2).",
		"tras el code span":     "`código` y [y](#notas-2).",
	} {
		t.Run(name, func(t *testing.T) {
			markdownMustContain(t, fmt.Sprintf(doc, body), GeneratorOptions{}, "# Notas {#notas-2}\n")
		})
	}
}

// Issue #564, caso 4: un destino con %XX cuenta decodificado (el navegador y
// el DOCX lo buscan así), y un href crudo se reconoce con la sintaxis de un
// atributo HTML.
func TestMarkdownLinkTargetsReadLikeHTML(t *testing.T) {
	const doc = "# Notas\n\nUno %s.\n\n# Notas\n\nDos.\n"
	for name, link := range map[string]string{
		"codificado":      "[b](#notas%2D2)",
		"sin comillas":    "<a href=#notas-2>c</a>",
		"mayúsculas":      "<a HREF=\"#notas-2\">d</a>",
		"espacios":        "<a href = \"#notas-2\">e</a>",
		"comillas simple": "<a href='#notas-2'>f</a>",
	} {
		t.Run(name, func(t *testing.T) {
			markdownMustContain(t, fmt.Sprintf(doc, link), GeneratorOptions{}, "# Notas {#notas-2}\n")
		})
	}
}

// pandocIdentifier sigue a `pandoc -f markdown` (3.7) en estos títulos.
func TestPandocIdentifier(t *testing.T) {
	for text, want := range map[string]string{
		"Notas":                    "notas",
		"Acción!":                  "acción",
		"v1.2 Notas":               "v1.2-notas",
		"2024":                     "section",
		"🚀":                        "section",
		"1. Intro":                 "intro",
		"Ver [dos](#notas-2)":      "ver-dos",
		"Введение":                 "введение",
		"A  &amp;  B":              "a-b",
		"_x_ y":                    "x-y",
		"snake_case":               "snake_case",
		"Título `código`":          "título-código",
		"Hola <span>mundo</span>":  "hola-mundo",
		"3.5 Ñandú":                "ñandú",
		"Ver `<a href=\"#v12\">`":  "ver-a-hrefv12",
		"Ver `[ir](#x)` y [b](#y)": "ver-irx-y-b",
		"Wait... what":             "wait-what",
		"A---B":                    "ab",
		"x -- y":                   "x-y",
		"a.b...c":                  "a.bc",
		"a_b_":                     "a_b_",
		"x_ y":                     "x_-y",
		"Foo\\_":                   "foo_",
		"__init__":                 "init",
		"\\_x\\_":                  "x_",
		"_a b_":                    "a-b",
	} {
		if got := pandocIdentifier(text); got != want {
			t.Errorf("pandocIdentifier(%q) = %q, want %q", text, got, want)
		}
	}
}

// collectMarkdownLinkTargets sobre Markdown escrito a mano: cercas de ~ y de
// backticks con cierre más largo, y una cerca sin cierre, que no tapa nada.
func TestCollectMarkdownLinkTargetsSkipsFences(t *testing.T) {
	for md, want := range map[string]bool{
		"~~~~\n[x](#a)\n~~~~\n":     false,
		"```go\n[x](#a)\n`````\n":   false,
		"   ```\n[x](#a)\n   ```\n": false,
		"```\n[x](#a)\n":            true,
		"Texto:\n\n    [x](#a)\n":   true,
		// Una cerca de backticks no lleva backticks en el info string: esta
		// línea no abre código y el vínculo de abajo cuenta.
		"``` a`b\n[x](#a)\n```\n":          true,
		"Texto.\n\n```\nuno\n```\n[x](#a)": true,
		// Un backtick suelto en un item no abre un code span que llegue al
		// siguiente: los items son bloques distintos.
		"- un ` suelto\n- [x](#a) ``a ` b``\n": true,
		"- `[x](#a)` y ``a ` b``\n":            false,
		"Uno <!-- en línea\n[x](#a) -->\n":     true,
		"<!--\n\n[x](#a)\n\n-->\n":             false,
	} {
		got := map[string]bool{}
		collectMarkdownLinkTargets(md, got)
		if got["a"] != want {
			t.Errorf("%q: cuenta #a = %v, want %v", md, got["a"], want)
		}
	}
}

// La repetición del caso 1 cuenta también un encabezado de nivel 2-6 sin
// letras: `## 🚀` y `# 🚀` tienen en Pandoc section y section-1, y la entrada
// #🚀 de la tabla no llegaría a ninguno, así que la sección declara su id.
func TestMarkdownTOCRepetitionCountsSymbolOnlySubheading(t *testing.T) {
	const src = "# Intro\n\n## 🚀\n\nUno.\n\n# 🚀\n\nDos.\n"
	md := markdownMustContain(t, src, GeneratorOptions{TOC: true}, "# 🚀 {#seccion-2}\n", "- [🚀](#seccion-2)\n")
	if strings.Count(md, "{#") != 1 {
		t.Errorf("solo la sección declara su id:\n%s", md)
	}
	// Si el encabezado de nivel 2 declara su id (un vínculo apunta ahí), en
	// Pandoc no se queda con el texto y la sección no repite: sale como antes.
	const linked = "# Intro\n\nVer [x](#seccion).\n\n## Детали\n\nUno.\n\n# Детали\n\nDos.\n"
	md = markdownMustContain(t, linked, GeneratorOptions{TOC: true}, "## Детали {#seccion}\n", "# Детали\n", "- [Детали](#детали)\n")
	if strings.Count(md, "{#") != 1 {
		t.Errorf("la sección declara su id aunque el ## lo declare:\n%s", md)
	}
}

// El título del documento es el primer encabezado del Markdown y en Pandoc
// toma el id de su texto: con `title: Anexo`, `# Anexo` queda anexo-1 y se
// llevaría el vínculo a #anexo-1, así que declara {#anexo}. Que el título se
// quede con un id (la entrada de la tabla que va a #anexo) no se arregla: el
// título no tiene id en el HTML.
func TestMarkdownDocumentTitleCountsInPandocNumbering(t *testing.T) {
	const src = "---\ntitle: Anexo\n---\n\n# Anexo\n\nVer [x](#anexo-1).\n\n# Anexo 1\n\nDos.\n"
	md := markdownMustContain(t, src, GeneratorOptions{}, "## Anexo {#anexo}\n", "## Anexo 1\n")
	if strings.Count(md, "{#") != 1 {
		t.Errorf("solo la primera sección declara su id:\n%s", md)
	}
	// Sin el vínculo, el título que repite la primera sección no cambia nada,
	// con y sin tabla de contenido.
	const plain = "---\ntitle: Notas\n---\n\n# Notas\n\nUno.\n\n# Otra\n\nDos.\n"
	for _, toc := range []bool{false, true} {
		if got := generateMarkdownFromSource(t, plain, GeneratorOptions{TOC: toc}); strings.Contains(got, "{#") {
			t.Errorf("toc=%v: el título repetido hace declarar un id:\n%s", toc, got)
		}
	}
}

// Un backtick dentro del título de un vínculo o de un atributo HTML no abre un
// code span: en CommonMark y en Pandoc el vínculo y la etiqueta ganan, así que
// el vínculo que sigue cuenta.
func TestMarkdownBacktickInLinkTitleOrAttributeIsNotCode(t *testing.T) {
	const doc = "# Notas\n\nUno.\n\n# Notas\n\n%s\n"
	for name, body := range map[string]string{
		"título":   "Ver [a](#notas \"el `\"), luego [b](#notas-2) y `z`.",
		"atributo": "Un <span title=\"`\">raro</span> y <a href=\"#notas-2\">ir</a> y `code` fin.",
	} {
		t.Run(name, func(t *testing.T) {
			markdownMustContain(t, fmt.Sprintf(doc, body), GeneratorOptions{}, "# Notas {#notas-2}\n")
		})
	}
}

// El título generado cuenta como un encabezado para Pandoc. Si una sección
// tiene el mismo título, debe conservar su ancla explícita.
func TestMarkdownTOCHeadingCountsInPandocNumbering(t *testing.T) {
	for _, tc := range []struct {
		lang, title, anchor string
	}{
		{"", "Tabla de Contenidos", "tabla-de-contenidos"},
		{"en-GB", "Table of Contents", "table-of-contents"},
		{"de-DE", "Inhaltsverzeichnis", "inhaltsverzeichnis"},
	} {
		src := fmt.Sprintf("# %s\n\nVer [x](#%s-1).\n\n# %s 1\n\nDos.\n", tc.title, tc.anchor, tc.title)
		md := markdownMustContain(t, src, GeneratorOptions{TOC: true, DefaultLang: tc.lang},
			"# "+tc.title+" {#"+tc.anchor+"}\n", "# "+tc.title+" 1\n")
		if strings.Count(md, "{#") != 1 {
			t.Errorf("%q: solo la primera sección declara su id:\n%s", tc.lang, md)
		}
	}
}

// Un # dentro de una cita es un encabezado para Pandoc aunque no tenga id en
// el HTML: `> ## Notas` se queda con notas-1, así que la segunda sección Notas
// ya no lo toma y no hace falta que declare su id.
func TestMarkdownQuotedHeadingCountsInPandocNumbering(t *testing.T) {
	const src = "# Notas\n\nUno [x](#notas-1).\n\n> ## Notas\n> t\n\n# Notas\n\nDos.\n\n# Notas 1\n\nTres.\n"
	if md := generateMarkdownFromSource(t, src, GeneratorOptions{}); strings.Contains(md, "{#") {
		t.Errorf("la cita no cuenta en la numeración de Pandoc:\n%s", md)
	}
}

// La decisión de qué encabezados declaran {#id} es lineal en el número de
// encabezados. Con `# Intro`, n veces `## 🚀`, `# Section` y `# Section 1` …
// `# Section n-1` y tabla de contenido, cada 🚀 se queda en Pandoc con el id
// de una sección y tiene que declarar el suyo; antes cada vuelta declaraba uno
// y volvía a contar todo, y n = 1000 tardaba decenas de segundos.
func TestMarkdownAnchorPlanScales(t *testing.T) {
	const n = 1000
	var src strings.Builder
	src.WriteString("# Intro\n\n")
	for range n {
		src.WriteString("## 🚀\n\nx\n\n")
	}
	src.WriteString("# Section\n\ny\n\n")
	for k := 1; k < n; k++ {
		fmt.Fprintf(&src, "# Section %d\n\ny\n\n", k)
	}
	start := time.Now()
	md := generateMarkdownFromSource(t, src.String(), GeneratorOptions{TOC: true})
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("%d encabezados tardan %v", 2*n+1, elapsed)
	}
	if got := strings.Count(md, "## 🚀 {#seccion"); got != n {
		t.Errorf("%d 🚀 declaran su id, want %d", got, n)
	}
	if !strings.Contains(md, "- [Section](#section)\n") || !strings.Contains(md, "- [Section 999](#section-999)\n") {
		t.Errorf("la tabla no enlaza las secciones por su título")
	}
}

// Una entrada de la tabla de contenido también cuenta para la regla del
// encabezado que se queda con un id ajeno. `## Введение!` y `# Введение` no
// repiten título en minúsculas, pero en Pandoc los dos son введение: la
// sección declara su id (seccion-2). Si ese id ya lo tiene en Pandoc un
// encabezado anterior (`# 1 Seccion 2`, que Pandoc deriva seccion-2 al
// saltarse el número), ese también declara el suyo, aunque esté antes del
// encabezado que hizo declarar a la sección.
func TestMarkdownTOCEntryTakenByEarlierHeading(t *testing.T) {
	const src = "# Intro\n\nTexto.\n\n## Введение!\n\nUno.\n\n# Введение\n\nTres.\n"
	md := markdownMustContain(t, src, GeneratorOptions{TOC: true}, "# Введение {#seccion-2}\n", "- [Введение](#seccion-2)\n")
	if strings.Count(md, "{#") != 1 {
		t.Errorf("solo la sección declara su id:\n%s", md)
	}
	const held = "# 1 Seccion 2\n\nDos.\n\n## Введение!\n\nUno.\n\n# Введение\n\nTres.\n"
	markdownMustContain(t, held, GeneratorOptions{TOC: true}, "# 1 Seccion 2 {#1-seccion-2}\n", "# Введение {#seccion-2}\n", "- [Введение](#seccion-2)\n")
}

// Cuando una sección declara su id porque un encabezado se queda con su
// entrada de la tabla, ese id pasa a ser un destino que defender en el resto
// de la pasada: `# 3 Seccion`, que Pandoc deriva seccion (se salta el
// número) y numera seccion-2, viene después del `## Введение!` que hizo
// declarar a la sección y se quedaría con su seccion-2, así que también
// declara el suyo.
func TestMarkdownTOCDeclaredSectionIDIsDefendedLater(t *testing.T) {
	const src = "# Intro\n\nx\n\n## Введение!\n\ny\n\n# 1 Seccion\n\na\n\n# 2 Seccion\n\nb\n\n# 3 Seccion\n\nc\n\n# Введение\n\nd\n"
	md := markdownMustContain(t, src, GeneratorOptions{TOC: true},
		"# 3 Seccion {#3-seccion}\n", "# Введение {#seccion-2}\n", "- [Введение](#seccion-2)\n", "# 1 Seccion\n", "# 2 Seccion\n")
	if strings.Count(md, "{#") != 2 {
		t.Errorf("solo `3 Seccion` y la sección declaran su id:\n%s", md)
	}
}
