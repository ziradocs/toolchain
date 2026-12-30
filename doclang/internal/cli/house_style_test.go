// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// houseFile escribe el JSON de --house-style en una carpeta aparte.
func houseFile(t *testing.T, data string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "casa.json")
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const houseDoc = "# Introducción\n\nTexto.\n"

// houseBuild da los encabezados y los pies de source en DOCX.
func houseBuild(t *testing.T, source string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	doc := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(doc, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := NewBuildCommand(nil, nil, nil, nil, nil)
	cmd.SetArgs(append([]string{doc, "--format", "docx", "--output", dir, "--log-level", "error"}, args...))
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for name, data := range readDOCXParts(t, filepath.Join(dir, "doc.docx")) {
		if strings.HasPrefix(name, "word/header") || strings.HasPrefix(name, "word/footer") {
			out.WriteString(data)
		}
	}
	return out.String()
}

func TestBuild_HouseStyle(t *testing.T) {
	one := houseFile(t, `{"header":{"text":{"left":"Casa uno","right":"{{title}}"}},"footer":{"notice":"Aviso uno"}}`)
	two := houseFile(t, `{"header":{"text":{"left":"Casa dos"}}}`)

	out := houseBuild(t, houseDoc, "--house-style", one)
	for _, want := range []string{"Casa uno", "Aviso uno"} {
		if !strings.Contains(out, want) {
			t.Errorf("the DOCX lacks %q", want)
		}
	}
	// Repetida, vale la última, como las demás banderas.
	out = houseBuild(t, houseDoc, "--house-style", one, "--house-style", two)
	if strings.Contains(out, "Casa uno") || !strings.Contains(out, "Casa dos") {
		t.Error("the last --house-style must win")
	}
	// {{title}} es el título efectivo, y se sustituye una sola vez.
	out = houseBuild(t, "---\ntitle: Otro\nauthor: Ana\n---\n"+houseDoc, "--house-style", one, "--title", "Contrato {{author}}")
	if !strings.Contains(out, ">Contrato {{author}}<") {
		t.Error("the header lacks the title of --title as written")
	}
}

func TestBuild_HouseStyleErrors(t *testing.T) {
	good := houseFile(t, `{"footer":{"notice":"x"}}`)
	for _, tt := range []struct {
		format string
		args   []string
		want   string
	}{
		{"docx", []string{"--house-style", ""}, "is empty"},
		{"docx", []string{"--house-style", filepath.Join(t.TempDir(), "falta.json")}, "cannot read"},
		{"docx", []string{"--house-style", t.TempDir()}, "not a regular file"},
		{"pdf", []string{"--house-style", houseFile(t, `{"pie":{}}`)}, `unknown key "pie"`},
		{"docx", []string{"--house-style", houseFile(t, `{"footer":{"notice":3}}`)}, "footer.notice"},
		{"html", []string{"--house-style", good}, "--format html"},
		{"markdown", []string{"--house-style", good}, "--format markdown"},
		// --lint-only valida el archivo y no el formato, que nadie eligió.
		{"html", []string{"--lint-only", "--house-style", houseFile(t, `{"pie":{}}`)}, `unknown key "pie"`},
	} {
		_, err := langBuild(t, houseDoc, tt.format, tt.args...)
		if err == nil || !strings.Contains(err.Error(), "--house-style") || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s %q: got %v, want %q", tt.format, tt.args, err, tt.want)
		}
	}
}

// TestBuild_HouseStyleErrorWritesNothing: un archivo inválido no deja salida.
func TestBuild_HouseStyleErrorWritesNothing(t *testing.T) {
	dir := t.TempDir()
	doc, out := filepath.Join(dir, "doc.md"), filepath.Join(dir, "out")
	if err := os.WriteFile(doc, []byte(houseDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := NewBuildCommand(nil, nil, nil, nil, nil)
	cmd.SetArgs([]string{doc, "--format", "docx", "--output", out, "--house-style", houseFile(t, `{`)})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	if err := cmd.Execute(); err == nil {
		t.Fatal("an invalid file must fail")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("the output folder exists: %v", err)
	}
}

// TestBuild_HouseStyleLogoPath: el JSON puede estar en cualquier carpeta; su
// logo es relativo al documento y no sale de --asset-root.
func TestBuild_HouseStyleLogoPath(t *testing.T) {
	base := t.TempDir()
	root, other := filepath.Join(base, "docs"), filepath.Join(base, "casa")
	var logo bytes.Buffer
	if err := png.Encode(&logo, image.NewRGBA(image.Rect(0, 0, 30, 10))); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{
		filepath.Join(root, "doc.md"):    []byte(houseDoc),
		filepath.Join(root, "logo.png"):  logo.Bytes(),
		filepath.Join(other, "casa.png"): logo.Bytes(),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for source, want := range map[string]bool{"logo.png": true, "casa.png": false, "../casa/casa.png": false, filepath.Join(other, "casa.png"): false} {
		style := filepath.Join(other, "estilo.json")
		if err := os.WriteFile(style, []byte(`{"header":{"logo":{"source":"`+filepath.ToSlash(source)+`"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(base, "out")
		cmd := NewBuildCommand(nil, nil, nil, nil, nil)
		cmd.SetArgs([]string{filepath.Join(root, "doc.md"), "--format", "docx", "--output", out, "--asset-root", root, "--fail-on-unavailable", "--log-level", "error", "--house-style", style})
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		got := false
		for name := range readDOCXParts(t, filepath.Join(out, "doc.docx")) {
			got = got || strings.HasPrefix(name, "word/media/")
		}
		if got != want {
			t.Errorf("%s: logo in the file %v, want %v", source, got, want)
		}
	}
}

const houseCompany = `{"header":{"text":{"left":"CasaEnc"}},"footer":{"text":{"center":"CasaPie"},"notice":"CasaAviso","page_numbers":{"enabled":true,"format":"Hoja {{current}}"}}}`

// houseSections son los front matter de TestBuild_HouseStyleEnabled, con lo que
// lleva la portada y lo que llevan las demás hojas.
var houseSections = []struct{ name, yaml, cover, body string }{
	{"falta la llave", "header: {text: {left: DocEnc}}\nfooter: {border: {enabled: true}}\n",
		"DocEnc CasaPie CasaAviso Hoja", "DocEnc CasaPie CasaAviso Hoja"},
	{"falta y sin textos", "header: {height: 20mm}\nfooter: {text: {right: DocPie}}\n",
		"CasaEnc DocPie CasaAviso Hoja", "CasaEnc DocPie CasaAviso Hoja"},
	{"false escrito", "header: {enabled: false, text: {left: DocEnc}}\nfooter: {enabled: false, text: {right: DocPie}}\n",
		"CasaAviso", "CasaAviso"},
	{"portada apagada", "header: {text: {left: DocEnc}}\nfooter: {text: {right: DocPie}}\nlayout_defaults:\n  title: {header: {enabled: false}, footer: {enabled: false}}\n",
		"CasaAviso", "DocEnc DocPie CasaAviso Hoja"},
	{"portada con lo suyo", "footer: {enabled: false}\nlayout_defaults:\n  title: {header: {text: {left: DocEnc}}, footer: {text: {right: DocPie}}}\n",
		"DocEnc DocPie CasaAviso Hoja", "CasaEnc CasaAviso"},
}

var houseMark = regexp.MustCompile(`DocEnc|CasaEnc|DocPie|CasaPie|CasaAviso|Hoja`)

func checkHouseMarks(t *testing.T, name, text, want string) {
	t.Helper()
	got := map[string]bool{}
	for _, m := range houseMark.FindAllString(text, -1) {
		got[m] = true
	}
	for _, w := range strings.Fields(want) {
		if !got[w] {
			t.Errorf("%s: lacks %s", name, w)
		}
		delete(got, w)
	}
	for m := range got {
		t.Errorf("%s: has %s", name, m)
	}
}

// TestBuild_HouseStyleEnabled: solo un enabled: false escrito apaga los textos
// y el número. Vale también con un filtro, que recibe enabled: false en los dos
// casos, y sin la opción la llave que falta sigue apagando.
func TestBuild_HouseStyleEnabled(t *testing.T) {
	const body = "---\n# Portada\n\nUno.\n\n# Alcance\n\nDos.\n"
	style := houseFile(t, houseCompany)
	filters := [][]string{nil}
	if runtime.GOOS != "windows" {
		filter := filepath.Join(t.TempDir(), "igual.sh")
		if err := os.WriteFile(filter, []byte("#!/bin/sh\ncat\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		filters = append(filters, []string{"--filter", filter})
	}
	build := func(source, format string, args ...string) string {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := NewBuildCommand(nil, nil, nil, nil, nil)
		cmd.SetArgs(append([]string{filepath.Join(dir, "doc.md"), "--format", format, "--output", dir, "--toc=false", "--log-level", "error"}, args...))
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.Execute(); err != nil {
			if format == "pdf" && strings.Contains(err.Error(), "hromium") {
				t.Skipf("no Chromium: %v", err)
			}
			t.Fatal(err)
		}
		return filepath.Join(dir, "doc."+format)
	}
	reference := regexp.MustCompile(`<w:(?:header|footer)Reference [^>]*r:id="([^"]+)"`)
	target := regexp.MustCompile(`<Relationship [^>]*>`)
	docx := func(path string) (sections []string) {
		parts := readDOCXParts(t, path)
		files := map[string]string{}
		for _, r := range target.FindAllString(parts["word/_rels/document.xml.rels"], -1) {
			id, file := regexp.MustCompile(`Id="([^"]+)"`).FindStringSubmatch(r), regexp.MustCompile(`Target="([^"]+)"`).FindStringSubmatch(r)
			files[id[1]] = parts["word/"+file[1]]
		}
		for _, s := range strings.SplitAfter(parts["word/document.xml"], "</w:sectPr>") {
			text := ""
			for _, m := range reference.FindAllStringSubmatch(s, -1) {
				text += files[m[1]]
			}
			if text != "" {
				sections = append(sections, text)
			}
		}
		return sections
	}

	for _, tt := range houseSections {
		for _, filter := range filters {
			sections := docx(build("---\ntitle: Portada\nmode: auto\n"+tt.yaml+body, "docx", append([]string{"--house-style", style}, filter...)...))
			if len(sections) == 0 {
				t.Fatalf("%s: no headers", tt.name)
			}
			name := fmt.Sprintf("docx, %s %q", tt.name, filter)
			checkHouseMarks(t, name+" cover", sections[0], tt.cover)
			checkHouseMarks(t, name+" body", sections[len(sections)-1], tt.body)
		}
	}
	if s := docx(build("---\ntitle: Portada\nmode: auto\n"+houseSections[0].yaml+body, "docx")); len(s) != 0 {
		t.Errorf("without the option a header without enabled is drawn: %q", s)
	}

	if testing.Short() {
		return
	}
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("needs pdftotext")
	}
	for _, tt := range houseSections {
		out, err := exec.Command(pdftotext, "-layout", build("---\ntitle: Portada\nmode: auto\n"+tt.yaml+body, "pdf", "--house-style", style), "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		pages := strings.Split(strings.TrimSuffix(string(out), "\f"), "\f")
		checkHouseMarks(t, "pdf, "+tt.name+" cover", pages[0], tt.cover)
		checkHouseMarks(t, "pdf, "+tt.name+" body", pages[len(pages)-1], tt.body)
	}
}

// TestBuild_HouseStyleCover: la portada sale con los datos del documento,
// antes del índice, y toc: false quita el índice.
func TestBuild_HouseStyleCover(t *testing.T) {
	house := houseFile(t, `{"cover":{"eyebrow":"{{tipo}}","fields":[{"label":"Cliente","value":"{{cliente}}"},{"label":"Título","value":"{{title}}"},{"label":"Desde","value":"{{desde}}"}]}}`)
	body := func(front string, args ...string) string {
		dir := t.TempDir()
		doc := filepath.Join(dir, "doc.doclang")
		if err := os.WriteFile(doc, []byte(front+houseDoc), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := NewBuildCommand(nil, nil, nil, nil, nil)
		cmd.SetArgs(append([]string{doc, "--format", "docx", "--output", dir, "--log-level", "error"}, args...))
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return readDOCXParts(t, filepath.Join(dir, "doc.docx"))["word/document.xml"]
	}
	const front = "---\nmode: flex\ntitle: Otro\nvariables:\n  cliente: Valle Alto\n  desde: 2027-01-12\n---\n\n"
	noTOC := strings.Replace(front, "title:", "toc: false\ntitle:", 1)

	out := body(front, "--house-style", house, "--title", "Informe {{cliente}}")
	cover, rest, ok := strings.Cut(out, `<w:br w:type="page"`)
	if !ok || !strings.Contains(cover, ">Valle Alto<") || !strings.Contains(cover, ">Informe {{cliente}}<") || !strings.Contains(cover, ">2027-01-12<") {
		t.Errorf("cover: %s", cover)
	}
	if strings.Contains(cover, "TOC ") || !strings.Contains(rest, "TOC ") {
		t.Error("the table of contents must be after the cover")
	}
	if out := body(noTOC, "--house-style", house); strings.Contains(out, "TOC ") || !strings.Contains(out, ">Valle Alto<") {
		t.Error("toc: false must leave the cover without a table of contents")
	}
	// Con page: auto manda si el documento sale con índice: --toc le gana al
	// front matter y, sin decir nada, un documento con front matter lo lleva.
	auto := houseFile(t, `{"cover":{"page":"auto","eyebrow":"{{cliente}}"}}`)
	for _, tt := range []struct {
		front   string
		args    []string
		ownPage bool
	}{
		{front, nil, true},
		{noTOC, nil, false},
		{noTOC, []string{"--toc"}, true},
		{front, []string{"--toc=false"}, false},
	} {
		out := body(tt.front, append(tt.args, "--house-style", auto)...)
		if strings.Contains(out, `<w:br w:type="page"`) != tt.ownPage || strings.Contains(out, "TOC ") != tt.ownPage {
			t.Errorf("page: auto, %v: want its own page %v", tt.args, tt.ownPage)
		}
	}
	for _, front := range []string{"", "---\ntitle: Otro\n---\n\n"} {
		if body(front, "--house-style", house) != body(front) {
			t.Errorf("the document without data changed: %q", front)
		}
	}
}
