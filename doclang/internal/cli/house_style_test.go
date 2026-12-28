// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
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
