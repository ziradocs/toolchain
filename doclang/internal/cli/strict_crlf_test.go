// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Issue #561: `doclang build` de un documento strict con CRLF fallaba con
// "SECTION must start at column 1". El mismo archivo con LF compilaba.

const strictCRLFFixture = `---
mode: strict
title: "Política"
---

SECTION "Política"

  TEXT
    Hola **mundo**, ver \ref{tbl-a}.

  TABLE
    headers: ["A", "B"]
    rows: [["1", "2"]]
    caption: "Tabla A"
    label: tbl-a

SECTION "Detalle"
  level: 2
  id: detalle

  CODE go
    x := 1

  POINTS
    - uno
    - dos
`

var cliNonce = regexp.MustCompile(`nonce-[A-Za-z0-9+/=]+|nonce="[A-Za-z0-9+/=]+"`)

// buildCRLF corre `doclang build` sobre files[root] (con los demás archivos
// al lado) y devuelve la salida, o el error de build.
func buildCRLF(t *testing.T, files map[string]string, root, format string) ([]byte, error) {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outDir := filepath.Join(dir, "out")
	cmd := NewBuildCommand(nil, nil, nil, nil, nil)
	cmd.SetArgs([]string{filepath.Join(dir, root), "--format", format, "--output", outDir, "--log-level", "error"})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err != nil {
		return nil, err
	}
	ext := map[string]string{"markdown": "md"}[format]
	if ext == "" {
		ext = format
	}
	return os.ReadFile(filepath.Join(outDir, strings.TrimSuffix(root, ".doclang")+"."+ext))
}

// docxBody devuelve word/document.xml sin los "\r" del CODE, que el DOCX
// escribe como "&#xD;". Las demás partes no se comparan: el orden de sus
// entradas cambia de un build a otro también con LF.
func docxBody(t *testing.T, data []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("&#xD;", "", "\r", "").Replace(string(b))
}

func TestBuild_StrictDocumentWithCRLF(t *testing.T) {
	crlf := strings.ReplaceAll(strictCRLFFixture, "\n", "\r\n")
	for _, format := range []string{"html", "markdown", "docx"} {
		t.Run(format, func(t *testing.T) {
			want, err := buildCRLF(t, map[string]string{"doc.doclang": strictCRLFFixture}, "doc.doclang", format)
			if err != nil {
				t.Fatalf("la versión LF debe compilar: %v", err)
			}
			got, err := buildCRLF(t, map[string]string{"doc.doclang": crlf}, "doc.doclang", format)
			if err != nil {
				t.Fatalf("un documento strict con CRLF debe compilar como su versión LF: %v", err)
			}
			if format == "docx" {
				if docxBody(t, got) != docxBody(t, want) {
					t.Errorf("el cuerpo del DOCX con CRLF difiere del de LF")
				}
				return
			}
			// Sin los "\r" del bloque CODE, que se conserva tal cual.
			g := cliNonce.ReplaceAllString(strings.ReplaceAll(string(got), "\r", ""), "nonce-N")
			w := cliNonce.ReplaceAllString(string(want), "nonce-N")
			if g != w {
				t.Errorf("la salida %s con CRLF difiere de la de LF", format)
			}
		})
	}
}

// Un documento LF que incluye un archivo strict escrito con CRLF.
func TestBuild_StrictDocumentIncludesCRLFFile(t *testing.T) {
	root := "---\nmode: strict\n---\n\nSECTION \"Raíz\"\n\n  TEXT\n    raíz\n\n@include parte.doclang\n"
	part := "SECTION \"Parte\"\n\n  TEXT\n    parte\n"
	want, err := buildCRLF(t, map[string]string{"doc.doclang": root, "parte.doclang": part}, "doc.doclang", "markdown")
	if err != nil {
		t.Fatalf("la versión LF debe compilar: %v", err)
	}
	got, err := buildCRLF(t, map[string]string{"doc.doclang": root, "parte.doclang": strings.ReplaceAll(part, "\n", "\r\n")}, "doc.doclang", "markdown")
	if err != nil {
		t.Fatalf("incluir un archivo strict con CRLF debe compilar: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("con el archivo incluido en CRLF la salida difiere:\n got %q\nwant %q", got, want)
	}
}

// `doclang fmt` y `fmt --strict` de un documento strict con CRLF escriben
// LF, como `slidelang fmt`; las líneas de un CODE conservan su "\r".
func TestFmt_StrictDocumentWithCRLF(t *testing.T) {
	crlf := strings.ReplaceAll(strictCRLFFixture, "\n", "\r\n")
	for _, args := range [][]string{nil, {"--strict"}} {
		t.Run(strings.Join(append([]string{"fmt"}, args...), " "), func(t *testing.T) {
			dir := t.TempDir()
			run := func(src string) string {
				t.Helper()
				in := filepath.Join(dir, "in.doclang")
				out := filepath.Join(dir, "out.doclang")
				if err := os.WriteFile(in, []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
				cmd := NewFmtCommand()
				cmd.SetArgs(append([]string{in, "--output", out}, args...))
				cmd.SetOut(io.Discard)
				cmd.SetErr(io.Discard)
				cmd.SilenceUsage = true
				cmd.SilenceErrors = true
				if err := cmd.Execute(); err != nil {
					t.Fatalf("fmt %v: %v", args, err)
				}
				b, err := os.ReadFile(out)
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			lf := run(strictCRLFFixture)
			got := run(crlf)
			if strings.ReplaceAll(got, "\r", "") != lf {
				t.Errorf("sin los \\r, fmt con CRLF difiere de fmt con LF:\n got %q\nwant %q", got, lf)
			}
			if want := strings.Replace(lf, "    x := 1\n", "    x := 1\r\n", 1); got != want {
				t.Errorf("fmt debe escribir LF salvo en la línea del CODE:\n got %q\nwant %q", got, want)
			}
			if again := run(got); again != got {
				t.Errorf("fmt no es idempotente sobre su salida:\n got %q\nwant %q", again, got)
			}
		})
	}
}

// Una línea en blanco dentro de un :::code-group o de un <<column>> sin typed
// sale igual que con LF: el DOCX no lleva un <w:t>&#xD;</w:t> de más y fmt
// la escribe vacía, sin sangría ni "\r".
func TestBuild_StrictDocumentWithCRLFBlankLinesInVerbatimBlocks(t *testing.T) {
	const lf = "---\nmode: strict\n---\n\nSECTION \"A\"\n\n" +
		"  :::code-group\n  ```go\n  a\n\n  b\n  ```\n  :::\n\n" +
		"  <<grid>>\n  <<column>>\n  Uno.\n\n  Dos.\n  <<column>>\n  Tres.\n  <<end>>\n"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	want, err := buildCRLF(t, map[string]string{"doc.doclang": lf}, "doc.doclang", "docx")
	if err != nil {
		t.Fatalf("la versión LF debe compilar: %v", err)
	}
	got, err := buildCRLF(t, map[string]string{"doc.doclang": crlf}, "doc.doclang", "docx")
	if err != nil {
		t.Fatalf("la versión CRLF debe compilar: %v", err)
	}
	if docxBody(t, got) != docxBody(t, want) {
		t.Errorf("el cuerpo del DOCX con CRLF difiere del de LF")
	}
	raw := func(data []byte) string {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open("word/document.xml")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if strings.Count(raw(got), "<w:t>&#xD;</w:t>") != strings.Count(raw(want), "<w:t>&#xD;</w:t>") {
		t.Errorf("el DOCX con CRLF tiene una línea en blanco como <w:t>&#xD;</w:t>")
	}

	dir := t.TempDir()
	in, out := filepath.Join(dir, "in.doclang"), filepath.Join(dir, "out.doclang")
	if err := os.WriteFile(in, []byte(crlf), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := NewFmtCommand()
	cmd.SetArgs([]string{in, "--output", out})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	formatted, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(formatted), "\n") {
		if strings.TrimSpace(line) == "" && line != "" {
			t.Errorf("fmt línea %d: una línea en blanco sale como %q", i+1, line)
		}
	}
}
