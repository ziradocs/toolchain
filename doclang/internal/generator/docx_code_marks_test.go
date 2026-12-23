// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/xref"
)

var (
	docxCodeMarkName = regexp.MustCompile(`^_Code\d+_(.+)$`)
	// docxCodeMarkXML es el marcador completo de un bloque; el w:id se
	// repite en su cierre.
	docxCodeMarkXML = regexp.MustCompile(`(?s)<w:bookmarkStart w:id="(\d+)" w:name="_Code[^"]*"></w:bookmarkStart>(.*?)<w:bookmarkEnd w:id="(\d+)"></w:bookmarkEnd>`)
)

// decodeCodeMark lee el lenguaje del nombre de un marcador como dice la
// documentación: es la codificación por ciento de una URL con _ en vez de %.
func decodeCodeMark(t *testing.T, name string) string {
	t.Helper()
	m := docxCodeMarkName.FindStringSubmatch(name)
	if m == nil {
		t.Fatalf("%q is not a code block bookmark", name)
	}
	lang, err := url.PathUnescape(strings.ReplaceAll(m[1], "_", "%"))
	if err != nil {
		t.Fatalf("%q: %v", name, err)
	}
	return lang
}

// escapedLanguage es la codificación completa del lenguaje, quepa o no.
func escapedLanguage(language string) string {
	return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllStringFunc(language, func(c string) string {
		return strings.Repeat("_XX", len(c))
	})
}

// docxCodeMarks son los marcadores de bloques de código de xml, en orden: el
// nombre y el texto de su párrafo.
func docxCodeMarks(xml string) (names, lines []string) {
	for _, p := range docxParagraphPattern.FindAllString(xml, -1) {
		if m := docxBookmarkPattern.FindStringSubmatch(p); m != nil && strings.HasPrefix(m[1], "_Code") {
			names = append(names, m[1])
			lines = append(lines, docxVisibleText(p))
		}
	}
	return names, lines
}

func TestCodeMarkName(t *testing.T) {
	word := regexp.MustCompile(`^_[A-Za-z0-9_]{0,39}$`)
	for _, tc := range []struct {
		n              int
		language, want string // "" es sin marcador
	}{
		{1, "go", "_Code1_go"},
		{2, "TypeScript", "_Code2_TypeScript"},
		{12, "c++", "_Code12_c_2B_2B"},
		{1, "objective-c", "_Code1_objective_2Dc"},
		{1, "f#", "_Code1_f_23"},
		{1, "a_2Bb", "_Code1_a_5F2Bb"}, // un guion bajo no se confunde con un escape
		{1, "7z", "_Code1_7z"},
		{1, "100%", "_Code1_100_25"},
		{1, "python {1,3-5}", "_Code1_python_20_7B1_2C3_2D5_7D"},
		{1, "español", "_Code1_espa_C3_B1ol"},
		{1, `"<&>`, "_Code1__22_3C_26_3E"},
		{1, "", ""},
		{1, "go\xff", ""},
		{9, strings.Repeat("x", 33), "_Code9_" + strings.Repeat("x", 33)}, // 40 justos
		{10, strings.Repeat("x", 33), ""},
		{1, strings.Repeat("+", 12), ""},
		// Lo que no cabe entero guarda su primera palabra, si esa cabe.
		{1, "python {1,3-5} [app.py]", "_Code1_python"},
		{1, "c++ {1,3-5,8-12,20-31}", "_Code1_c_2B_2B"},
		{1, strings.Repeat("x", 34) + " {1}", ""},
		{1, strings.Repeat(" ", 12), ""},
	} {
		got, ok := codeMarkName(tc.n, tc.language)
		if !ok {
			got = ""
		}
		if got != tc.want {
			t.Errorf("codeMarkName(%d, %q) = %q, want %q", tc.n, tc.language, got, tc.want)
			continue
		}
		if tc.want == "" {
			continue
		}
		if !word.MatchString(got) {
			t.Errorf("%q is not a valid Word bookmark name", got)
		}
		back := decodeCodeMark(t, got)
		if first := strings.Fields(tc.language)[0]; back != tc.language && (back != first || len(escapedLanguage(tc.language)) <= 33) {
			t.Errorf("%q decodes to %q, want %q", got, back, tc.language)
		}
	}
}

// TestDOCXCodeMarks_LanguageOfEachBlock: cada bloque con lenguaje, suelto o de
// un grupo, lleva su marcador en su primera línea; uno sin lenguaje o con uno
// que no cabe no lleva, y no gasta número.
func TestDOCXCodeMarks_LanguageOfEachBlock(t *testing.T) {
	pos := diagnostics.NewPosition(6, 1)
	code := func(lang, content string) ast.Element { return ast.NewCodeElement(pos, lang, content) }
	callout := ast.NewSpecialBlockElement(pos, "info", "")
	callout.Elements = []ast.Element{code("f#", "en aviso\notra")}

	xml := buildDOCXXML(t, astWithElements(
		code("go", "uno\ndos\n"),
		code("", "sin lenguaje"),
		code("go", "tres"),
		code(strings.Repeat("largo", 9), "no cabe"),
		codeGroup(
			ast.CodeBlock{Language: "c++", Content: "cuatro\ncinco"},
			ast.CodeBlock{Label: "Salida", Content: "sin lenguaje"},
			ast.CodeBlock{Language: "objective-c", Label: "iOS", Content: "seis"},
		),
		callout,
		code("sql", ""),
		code("python {1,3-5} [app.py]", "siete"),
	), GeneratorOptions{})

	names, lines := docxCodeMarks(xml)
	if want := []string{"_Code1_go", "_Code2_go", "_Code3_c_2B_2B", "_Code4_objective_2Dc", "_Code5_f_23", "_Code6_sql", "_Code7_python"}; !reflect.DeepEqual(names, want) {
		t.Errorf("bookmarks = %q, want %q", names, want)
	}
	if want := []string{"uno", "tres", "cuatro", "seis", "en aviso", "", "siete"}; !reflect.DeepEqual(lines, want) {
		t.Errorf("bookmarked lines = %q, want %q", lines, want)
	}
}

// TestDOCXCodeMarks_NothingElseChanges: quitando los marcadores, el documento
// es el mismo que el de los bloques sin lenguaje.
func TestDOCXCodeMarks_NothingElseChanges(t *testing.T) {
	pos := diagnostics.NewPosition(6, 1)
	build := func(lang string) string {
		return buildDOCXXML(t, astWithElements(
			ast.NewCodeElement(pos, lang, "uno\ndos"),
			codeGroup(ast.CodeBlock{Language: lang, Label: "Etiqueta", Content: "tres"}),
			ast.NewCodeElement(pos, lang, "cuatro"),
		), GeneratorOptions{TOC: true, Numbering: true})
	}
	blanks := regexp.MustCompile(`\n\s*`)
	marked, plain := build("go"), build("")
	if n := len(docxCodeMarkXML.FindAllString(marked, -1)); n != 3 {
		t.Fatalf("want 3 code block bookmarks, got %d", n)
	}
	for _, m := range docxCodeMarkXML.FindAllStringSubmatch(marked, -1) {
		if m[1] != m[3] {
			t.Errorf("bookmark opens with w:id %s and closes with %s", m[1], m[3])
		}
	}
	got := blanks.ReplaceAllString(docxCodeMarkXML.ReplaceAllString(marked, "$2"), "")
	if want := blanks.ReplaceAllString(plain, ""); got != want {
		t.Errorf("without the bookmarks:\n%s\nwant:\n%s", got, want)
	}
}

const docxCodeMarksSource = `---
title: "Guía"
---

# Inicio

Ver [pasos](#pasos), [el aviso](#dentro) y \ref{eq:uno}.

` + "```go\na := 1\n```" + `

:::info
### Dentro

Texto.
:::

<<math>>
x = 1
label: "eq:uno"
<<end>>

## Pasos

:::code-group
` + "```bash\nnpm run build\n```\n\n```bash [Otra]\nnpm test\n```" + `
:::

` + "```bash\necho listo\n```" + `

# Fin

Texto.
`

// TestDOCXCodeMarks_DoNotCollide: con encabezados, un encabezado dentro de un
// aviso y un objeto etiquetado, ningún w:id ni nombre de marcador se repite,
// cada link llega a su marcador y los _Toc son los mismos que sin lenguajes.
// Sin links, resolveAnchorLinks termina antes y los w:id tampoco se repiten.
func TestDOCXCodeMarks_DoNotCollide(t *testing.T) {
	noLinks := strings.Replace(docxCodeMarksSource, `Ver [pasos](#pasos), [el aviso](#dentro) y \ref{eq:uno}.`, "Texto.", 1)
	if noLinks == docxCodeMarksSource {
		t.Fatal("the source has no line with links")
	}
	for name, src := range map[string]string{"with links": docxCodeMarksSource, "without links": noLinks} {
		for optsName, opts := range map[string]GeneratorOptions{"plain": {}, "toc and numbering": {TOC: true, Numbering: true}} {
			t.Run(name+", "+optsName, func(t *testing.T) {
				dir := t.TempDir()
				opts.AssetRoot, opts.ChromiumPath = dir, filepath.Join(dir, "no-chromium")
				doc, err := xref.Transform(parseDocLang(t, src))
				if err != nil {
					t.Fatal(err)
				}
				xml := buildDOCXXML(t, doc, opts)

				names, _ := docxCodeMarks(xml)
				if want := []string{"_Code1_go", "_Code2_bash", "_Code3_bash", "_Code4_bash"}; !reflect.DeepEqual(names, want) {
					t.Errorf("code bookmarks = %q, want %q", names, want)
				}
				ids, all := map[string]bool{}, map[string]bool{}
				var labels int
				for _, m := range docxBookmarkStartPattern.FindAllStringSubmatch(xml, -1) {
					if ids[m[1]] || all[m[2]] {
						t.Errorf("repeated bookmark w:id %q or name %q", m[1], m[2])
					}
					ids[m[1]], all[m[2]] = true, true
					if strings.HasPrefix(m[2], "_Lbl") {
						labels++
					}
				}
				headings := docxBookmarkHeadings(xml)
				for _, want := range []string{"Inicio", "Pasos", "Dentro", "Fin"} {
					found := false
					for bookmark, text := range headings {
						found = found || strings.HasPrefix(bookmark, "_Toc") && strings.HasSuffix(text, want)
					}
					if !found {
						t.Errorf("heading %q has no _Toc bookmark: %v", want, headings)
					}
				}
				if name == "without links" {
					return
				}
				if labels != 1 {
					t.Errorf("got %d label bookmarks, want 1", labels)
				}
				links := docxLinks(xml)
				for _, l := range links {
					if a := l.attrs["w:anchor"]; a != "" && !all[a] {
						t.Errorf("%q: no bookmark %q", l.text, a)
					}
					if want, ok := map[string]string{"pasos": "Pasos", "el aviso": "Dentro"}[l.text]; ok {
						if got := headings[l.attrs["w:anchor"]]; !strings.HasSuffix(got, want) {
							t.Errorf("%q links to %q, want %q", l.text, got, want)
						}
					}
				}
				if len(links) < 3 {
					t.Errorf("got %d links, want 3: %v", len(links), links)
				}
			})
		}
	}
}

// TestDOCXCodeMarks_Reproducible: el mismo documento da los mismos bytes,
// también con el mismo generador, que no arrastra los bloques del anterior.
func TestDOCXCodeMarks_Reproducible(t *testing.T) {
	dir := t.TempDir()
	opts := GeneratorOptions{Format: "docx", TOC: true, AssetRoot: dir, ChromiumPath: filepath.Join(dir, "no-chromium")}
	gen := NewDOCXGenerator(newTestLogger(), dir)
	var first []byte
	for i := range 5 {
		doc, err := xref.Transform(parseDocLang(t, docxCodeMarksSource))
		if err != nil {
			t.Fatal(err)
		}
		output := filepath.Join(dir, "out.docx")
		if err := gen.Generate(doc, output, opts); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = got
			if names, _ := docxCodeMarks(docxDocumentXML(t, output)); len(names) != 4 {
				t.Fatalf("want 4 code block bookmarks, got %q", names)
			}
		} else if !bytes.Equal(got, first) {
			t.Fatalf("build %d differs from the first", i+1)
		}
	}
}

// TestDOCXCodeMarks_WhereThereIsNoBlock: los dos casos que el README deja
// fuera: una cerca en una columna de grid sin typed es texto, y un bloque
// vacío al final de un aviso no deja párrafo.
func TestDOCXCodeMarks_WhereThereIsNoBlock(t *testing.T) {
	bg := GetStyleForTheme("professional", newTestLogger()).CodeBlockBg
	for name, tc := range map[string]struct {
		src, text string
		bands     int
	}{
		"untyped column":              {"# S\n\n::: grid\n::: column\n```go\na := 1\n```\n:::\n:::\n", "```goa := 1```", 0},
		"empty block ends a callout":  {"# S\n\n:::info\nHola.\n\n```go\n```\n:::\n", "Hola.", 0},
		"empty block inside callout":  {"# S\n\n:::info\n```go\n```\n\nHola.\n:::\n", "Hola.", 1},
		"block with code ends it too": {"# S\n\n:::info\nHola.\n\n```go\na := 1\n```\n:::\n", "Hola.a := 1", 1},
	} {
		t.Run(name, func(t *testing.T) {
			xml, _ := generateDocxFromSource(t, tc.src, GeneratorOptions{})
			if bands := docxCodeBands(xml, bg); len(bands) != tc.bands {
				t.Errorf("code blocks = %q, want %d", bands, tc.bands)
			}
			if names, _ := docxCodeMarks(xml); len(names) != tc.bands {
				t.Errorf("bookmarks = %q, want %d", names, tc.bands)
			}
			if text := docxVisibleText(xml); !strings.Contains(text, tc.text) {
				t.Errorf("text %q, want it to contain %q", text, tc.text)
			}
		})
	}
}
