// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// defaultLangStrict tiene front matter sin lang:, una tabla etiquetada y un
// \ref a ella: en strict, label: es alcanzable para tablas (en flex no).
const defaultLangStrict = `---
mode: strict
title: "Report"
---

SECTION "Results"

  TABLE
    headers: ["A", "B"]
    rows: [["1", "2"]]
    caption: "Measured throughput"
    label: tbl-throughput

  TEXT
    See \ref{tbl-throughput} for the numbers.
`

// defaultLangPlain no tiene front matter (el .md que más llega desde un
// editor): una ecuación etiquetada, un \ref a ella y una imagen que no
// existe, que queda como marcador de "no disponible" en el DOCX.
const defaultLangPlain = "# Notes\n\n" +
	"See \\ref{eq:euler} below.\n\n" +
	"<<math>>\n" +
	"e^{i\\pi} + 1 = 0\n" +
	`label: "eq:euler"` + "\n" +
	"<<end>>\n\n" +
	"![Diagram](missing.png)\n"

// defaultLangMissingImage es una imagen que no existe: en HTML
// offline-inline queda como marcador de "no disponible" (en modo browser el
// HTML no lee imágenes).
const defaultLangMissingImage = "# Notes\n\n![Diagram](missing.png)\n"

// langBuild escribe source como doc.md, corre `doclang build` con args y
// devuelve la salida (el error de Execute si falla).
func langBuild(t *testing.T, source, format string, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(docPath, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(dir, "out")
	cmd := NewBuildCommand(nil, nil, nil, nil, nil)
	cmd.SetArgs(append([]string{docPath, "--format", format, "--output", outDir, "--log-level", "error"}, args...))
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err != nil {
		return "", err
	}
	outFile, err := OutputFileName(outDir, docPath, format)
	if err != nil {
		t.Fatal(err)
	}
	if format == "docx" {
		return langDOCXParts(t, outFile), nil
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), nil
}

// langDOCXParts concatena las partes XML del DOCX que pueden llevar idioma o
// texto (document, styles, settings), cada una precedida de su nombre. Las
// líneas de styles.xml van ordenadas: docxgo escribe los estilos en el orden
// de un mapa, distinto en cada build.
func langDOCXParts(t *testing.T, path string) string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	var b strings.Builder
	for _, f := range r.File {
		if f.Name != "word/document.xml" && f.Name != "word/styles.xml" && f.Name != "word/settings.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		b.WriteString("== " + f.Name + "\n")
		if f.Name == "word/styles.xml" {
			lines := strings.Split(string(data), "\n")
			sort.Strings(lines)
			data = []byte(strings.Join(lines, "\n"))
		}
		b.Write(data)
		b.WriteString("\n")
	}
	return b.String()
}

func langMustBuild(t *testing.T, source, format string, args ...string) string {
	t.Helper()
	out, err := langBuild(t, source, format, args...)
	if err != nil {
		t.Fatalf("build %s %v: %v", format, args, err)
	}
	return out
}

// langCSPNonce cambia en cada build; se quita para comparar dos HTML.
var langCSPNonce = regexp.MustCompile(`nonce(=|-)"?[A-Za-z0-9+/=_-]+"?`)

func langWithoutNonce(s string) string { return langCSPNonce.ReplaceAllString(s, "nonce") }

// TestBuild_DefaultLangValidTags: los tags que manda VS Code
// (vscode.env.language) y uno con región en mayúsculas se aceptan, y el
// <html lang> de un documento sin lang: es el de la bandera.
func TestBuild_DefaultLangValidTags(t *testing.T) {
	for _, tag := range []string{"en", "en-US", "pt-br", "zh-cn"} {
		html := langMustBuild(t, defaultLangPlain, "html", "--default-lang", tag)
		if !strings.Contains(html, `<html lang="`+tag+`"`) {
			t.Errorf("--default-lang %s: want <html lang=%q>, got %s", tag, tag, langFirstLine(html, "<html"))
		}
	}
}

// TestBuild_DefaultLangInvalid: un tag mal formado es un error de uso, con
// un mensaje que nombra la bandera y el valor, antes de leer la fuente
// (también con --lint-only) y sin escribir salida.
func TestBuild_DefaultLangInvalid(t *testing.T) {
	for _, args := range [][]string{{"--default-lang", "pt_BR"}, {"--default-lang", "e"}, {"--default-lang", "en-"}, {"--default-lang", "pt_BR", "--lint-only"}} {
		_, err := langBuild(t, defaultLangPlain, "html", args...)
		if err == nil {
			t.Fatalf("%v: want an error", args)
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "--default-lang: invalid language") || !strings.Contains(msg, "BCP 47") {
			t.Errorf("%v: unclear error: %q", args, msg)
		}
	}
}

// TestBuild_DefaultLangWithoutFlagIsSpanish: sin la bandera, y con la
// bandera vacía, todo sigue en español.
func TestBuild_DefaultLangWithoutFlagIsSpanish(t *testing.T) {
	for _, args := range [][]string{nil, {"--default-lang", ""}} {
		html := langMustBuild(t, defaultLangStrict, "html", args...)
		for _, want := range []string{`<html lang="es"`, "Tabla 1: ", ">Tabla 1</a>"} {
			if !strings.Contains(html, want) {
				t.Errorf("%v: want %q in html", args, want)
			}
		}
		if strings.Contains(html, "Table 1") {
			t.Errorf("%v: English label without the flag", args)
		}
	}
}

// TestBuild_DefaultLangFrontMatterWins: con lang: en el front matter la
// bandera no cambia nada.
func TestBuild_DefaultLangFrontMatterWins(t *testing.T) {
	src := strings.Replace(defaultLangStrict, "title: \"Report\"\n", "title: \"Report\"\nlang: es-MX\n", 1)
	without := langMustBuild(t, src, "html")
	with := langMustBuild(t, src, "html", "--default-lang", "en")
	if langWithoutNonce(without) != langWithoutNonce(with) {
		t.Error("--default-lang changed the html of a document that declares lang:")
	}
	if !strings.Contains(with, `<html lang="es-MX"`) || !strings.Contains(with, "Tabla 1: ") {
		t.Errorf("front matter lang lost: %s", langFirstLine(with, "<html"))
	}
	docxWithout := langMustBuild(t, src, "docx")
	docxWith := langMustBuild(t, src, "docx", "--default-lang", "en")
	if docxWithout != docxWith {
		t.Error("--default-lang changed the docx of a document that declares lang:")
	}
	mdWith := langMustBuild(t, src, "markdown", "--default-lang", "en")
	if !strings.Contains(mdWith, "lang: es-MX\n") && !strings.Contains(mdWith, "lang: \"es-MX\"\n") {
		t.Errorf("markdown lost the declared lang:\n%s", mdWith)
	}
}

// TestBuild_DefaultLangEqualsDeclaredLang: con front matter sin lang:, la
// bandera da exactamente la misma salida que escribir ese lang: en el front
// matter (HTML sin el nonce, y DOCX); el Markdown, la misma salida menos la
// línea lang:.
func TestBuild_DefaultLangEqualsDeclaredLang(t *testing.T) {
	declared := strings.Replace(defaultLangStrict, "title: \"Report\"\n", "title: \"Report\"\nlang: en\n", 1)
	for _, format := range []string{"html", "docx"} {
		viaFlag := langMustBuild(t, defaultLangStrict, format, "--default-lang", "en", "--toc")
		viaFM := langMustBuild(t, declared, format, "--toc")
		if format == "html" {
			viaFlag, viaFM = langWithoutNonce(viaFlag), langWithoutNonce(viaFM)
		}
		if viaFlag != viaFM {
			t.Errorf("%s: --default-lang en differs from lang: en in the front matter", format)
		}
	}
	// El Markdown es la excepción: la bandera es un valor del entorno, no un
	// cambio del documento, así que no escribe lang: en el front matter. El
	// texto del \ref sí sigue el idioma, igual que con lang: en declarado.
	for _, lang := range []string{"en", "es"} {
		md := langMustBuild(t, defaultLangStrict, "markdown", "--default-lang", lang)
		if strings.Contains(md, "lang:") {
			t.Errorf("markdown with --default-lang %s wrote a lang: the source never declared:\n%s", lang, md)
		}
	}
	md := langMustBuild(t, defaultLangStrict, "markdown", "--default-lang", "en")
	mdFM := langMustBuild(t, declared, "markdown")
	if want := strings.Replace(mdFM, "lang: \"en\"\n", "", 1); md != want {
		t.Errorf("markdown: --default-lang en differs from lang: en (without its lang: line)\nflag:\n%s\nfront matter:\n%s", md, mdFM)
	}
	if !strings.Contains(md, "[Table 1]") {
		t.Errorf("markdown: \\ref text not in English:\n%s", md)
	}
	if es := langMustBuild(t, defaultLangStrict, "markdown", "--default-lang", "es"); es != langMustBuild(t, defaultLangStrict, "markdown") {
		t.Error("markdown: --default-lang es differs from no flag")
	}
}

// TestBuild_DefaultLangWithoutFrontMatter: un .md sin front matter con la
// bandera usa su idioma en cada consumidor y no gana front matter.
func TestBuild_DefaultLangWithoutFrontMatter(t *testing.T) {
	html := langMustBuild(t, defaultLangPlain, "html", "--default-lang", "en")
	for _, want := range []string{`<html lang="en"`, ">Equation 1</a>"} {
		if !strings.Contains(html, want) {
			t.Errorf("html: want %q", want)
		}
	}
	for _, unwanted := range []string{"Ecuación 1", "Imagen no disponible"} {
		if strings.Contains(html, unwanted) {
			t.Errorf("html: Spanish %q with --default-lang en", unwanted)
		}
	}
	// Sin la bandera, el mismo documento sigue en español.
	es := langMustBuild(t, defaultLangPlain, "html")
	for _, want := range []string{`<html lang="es"`, ">Ecuación 1</a>"} {
		if !strings.Contains(es, want) {
			t.Errorf("html without the flag: want %q", want)
		}
	}
	marker := langMustBuild(t, defaultLangMissingImage, "html", "--render-mode", "offline-inline", "--default-lang", "en")
	if !strings.Contains(marker, "Image not available") || strings.Contains(marker, "Imagen no disponible") {
		t.Error("html: the missing image marker is not in English with --default-lang en")
	}
	marker = langMustBuild(t, defaultLangMissingImage, "html", "--render-mode", "offline-inline")
	if !strings.Contains(marker, "Imagen no disponible") {
		t.Error("html: the missing image marker is not in Spanish without the flag")
	}

	docx := langMustBuild(t, defaultLangPlain, "docx", "--default-lang", "en", "--toc")
	for _, want := range []string{`w:val="en"`, "<w:t>Table of Contents</w:t>", "Equation 1", "Image not available"} {
		if !strings.Contains(docx, want) {
			t.Errorf("docx: want %q", want)
		}
	}
	if strings.Contains(docx, "Tabla de Contenidos") || strings.Contains(docx, "Ecuación 1") || strings.Contains(docx, "no disponible") {
		t.Error("docx: Spanish text with --default-lang en")
	}
	docxES := langMustBuild(t, defaultLangPlain, "docx", "--toc")
	if strings.Contains(docxES, "<w:lang ") {
		t.Error("docx without the flag declares a language (it never did for a document without lang:)")
	}

	md := langMustBuild(t, defaultLangPlain, "markdown", "--default-lang", "en")
	if strings.HasPrefix(md, "---") || strings.Contains(md, "lang:") {
		t.Errorf("markdown of a document without front matter gained a front matter:\n%s", md)
	}
	if !strings.Contains(md, "[Equation 1]") || !strings.Contains(md, "*Equation 1") {
		t.Errorf("markdown: \\ref and caption must agree on the English label:\n%s", md)
	}
}

// TestBuild_DefaultLangWithoutOwnLabels covers an unsupported tag. The
// document retains its language and generated labels fall back to Spanish.
func TestBuild_DefaultLangWithoutOwnLabels(t *testing.T) {
	html := langMustBuild(t, defaultLangStrict, "html", "--default-lang", "ja-JP")
	if !strings.Contains(html, `<html lang="ja-JP"`) || !strings.Contains(html, "Tabla 1: ") {
		t.Errorf("ja-JP: want declared HTML language and Spanish labels")
	}
	docx := langMustBuild(t, defaultLangStrict, "docx", "--default-lang", "ja-JP", "--toc")
	if !strings.Contains(docx, "Tabla de Contenidos") || !strings.Contains(docx, `w:val="ja-JP"`) {
		t.Error("ja-JP: DOCX missing the Spanish TOC title or declared language")
	}
}

func TestBuild_DefaultLangFrenchTOC(t *testing.T) {
	html := langMustBuild(t, defaultLangStrict, "html", "--default-lang", "fr", "--toc")
	if !strings.Contains(html, `<html lang="fr"`) || !strings.Contains(html, "Sommaire") || !strings.Contains(html, "Tableau 1: ") {
		t.Error("fr: HTML missing the French index panel, table label or declared language")
	}
	docx := langMustBuild(t, defaultLangStrict, "docx", "--default-lang", "fr", "--toc")
	if !strings.Contains(docx, "Table des matières") || !strings.Contains(docx, `w:val="fr"`) {
		t.Error("fr: DOCX missing the French TOC title or declared language")
	}
}

func TestBuild_MarkdownFixedLabelsFollowDocumentLanguage(t *testing.T) {
	const body = `
# Notes 日本語

<<quiz>>
question: "¿Qué dice **el autor**?"
options: ["Opción A", "Opción B"]
answer: 0
explanation: "Café 日本語"
responses: 0
<<end>>

<<poll>>
question: "Encuesta"
options: ["A", "B"]
responses: 1
<<end>>

<<poll>>
question: "Selección"
options: ["C", "D"]
responses: 2
<<end>>
`
	for _, tc := range []struct {
		lang string
		want []string
	}{
		{"fr-CA", []string{"Table des matières", "**Question:**", "**Réponse:**", "**Explication:**", "*0 réponse*", "*1 réponse*", "*2 réponses*"}},
		{"ja-JP", []string{"Tabla de Contenidos", "**Pregunta:**", "**Respuesta:**", "**Explicación:**", "*0 respuestas*", "*1 respuesta*", "*2 respuestas*"}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			source := "---\nlang: " + tc.lang + "\n---\n" + body
			md := langMustBuild(t, source, "markdown", "--default-lang", "en", "--toc")
			for _, want := range append(tc.want, "¿Qué dice **el autor**?", "Opción A", "Café 日本語") {
				if !strings.Contains(md, want) {
					t.Errorf("Markdown missing %q:\n%s", want, md)
				}
			}
		})
	}
}

func langFirstLine(s, prefix string) string {
	i := strings.Index(s, prefix)
	if i < 0 {
		return "(not found)"
	}
	j := strings.IndexByte(s[i:], '\n')
	if j < 0 {
		return s[i:]
	}
	return s[i : i+j]
}
