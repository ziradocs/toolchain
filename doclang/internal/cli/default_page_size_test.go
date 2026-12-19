// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/renderer/chromium"
	"go.ziradocs.com/core/v2/util"
)

// Fuentes para --default-page-size: sin front matter, con front matter sin
// page:, con page: en sus dos formas y con un tamaño que no se reconoce.
const (
	pageSizeNoFrontMatter = "# Report\n\nContent.\n"
	pageSizeNoPage        = "---\ntitle: Report\n---\n\n# Report\n\nContent.\n"
	pageSizeScalarA4      = "---\ntitle: Report\npage: A4\n---\n\n# Report\n\nContent.\n"
	pageSizeMapLetter     = "---\ntitle: Report\npage:\n  size: Letter\n---\n\n# Report\n\nContent.\n"
	pageSizeUnrecognized  = "---\ntitle: Report\npage: Carta\n---\n\n# Report\n\nContent.\n"
)

// w:pgSz de A4 y Carta en twips (docxgo PageSizeA4 y PageSizeLetter).
const (
	docxPgSzA4     = `<w:pgSz w:w="11906" w:h="16838">`
	docxPgSzLetter = `<w:pgSz w:w="12240" w:h="15840">`
)

func docxPgSz(t *testing.T, docx string) string {
	t.Helper()
	m := regexp.MustCompile(`<w:pgSz [^>]*>`).FindString(docx)
	if m == "" {
		t.Fatal("no w:pgSz in document.xml")
	}
	return m
}

func TestBuild_DefaultPageSizeDOCX(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		args   []string
		want   string
	}{
		{"no front matter, no flag", pageSizeNoFrontMatter, nil, docxPgSzA4},
		{"no front matter, Letter", pageSizeNoFrontMatter, []string{"--default-page-size", "Letter"}, docxPgSzLetter},
		{"no page:, no flag", pageSizeNoPage, nil, docxPgSzA4},
		{"no page:, letter", pageSizeNoPage, []string{"--default-page-size", "letter"}, docxPgSzLetter},
		{"no page:, spaced LETTER", pageSizeNoPage, []string{"--default-page-size", " LETTER "}, docxPgSzLetter},
		{"no page:, A4", pageSizeNoPage, []string{"--default-page-size", "a4"}, docxPgSzA4},
		{"page: A4 wins over Letter", pageSizeScalarA4, []string{"--default-page-size", "Letter"}, docxPgSzA4},
		{"page: {size: Letter} wins over A4", pageSizeMapLetter, []string{"--default-page-size", "A4"}, docxPgSzLetter},
		{"unrecognized page:, no flag", pageSizeUnrecognized, nil, docxPgSzA4},
		{"unrecognized page:, Letter", pageSizeUnrecognized, []string{"--default-page-size", "Letter"}, docxPgSzLetter},
	} {
		t.Run(tc.name, func(t *testing.T) {
			docx := langMustBuild(t, tc.source, "docx", tc.args...)
			if got := docxPgSz(t, docx); got != tc.want {
				t.Errorf("w:pgSz = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestBuild_DefaultPageSizeDOCXUnchanged: con un page: reconocido la bandera
// no cambia nada del DOCX, y sin bandera (o vacía) un documento sin page:
// sale igual que con --default-page-size A4.
func TestBuild_DefaultPageSizeDOCXUnchanged(t *testing.T) {
	for _, source := range []string{pageSizeScalarA4, pageSizeMapLetter} {
		without := langMustBuild(t, source, "docx")
		for _, size := range []string{"A4", "Letter"} {
			if with := langMustBuild(t, source, "docx", "--default-page-size", size); with != without {
				t.Errorf("--default-page-size %s changed the DOCX of a document that declares page:", size)
			}
		}
	}
	without := langMustBuild(t, pageSizeNoPage, "docx")
	for _, args := range [][]string{{"--default-page-size", ""}, {"--default-page-size", "A4"}} {
		if with := langMustBuild(t, pageSizeNoPage, "docx", args...); with != without {
			t.Errorf("%v changed the DOCX of a document without page:", args)
		}
	}
}

// TestBuild_DefaultPageSizeInvalid: un valor que no es A4 ni Letter es un
// error de uso que nombra la bandera y el valor, también con --lint-only.
func TestBuild_DefaultPageSizeInvalid(t *testing.T) {
	for _, args := range [][]string{
		{"--default-page-size", "Legal"},
		{"--default-page-size", "A5"},
		{"--default-page-size", "Carta"},
		{"--default-page-size", " "},
		{"--default-page-size", "Legal", "--lint-only"},
	} {
		_, err := langBuild(t, pageSizeNoPage, "docx", args...)
		if err == nil {
			t.Fatalf("%v: want an error", args)
		}
		msg := err.Error()
		if !strings.HasPrefix(msg, "--default-page-size: invalid paper size") || !strings.Contains(msg, "A4 or Letter") || !strings.Contains(msg, strconv.Quote(args[1])) {
			t.Errorf("%v: unclear error: %q", args, msg)
		}
	}
}

// TestBuild_DefaultPageSizeUnrecognizedWarns: un page.size que no se
// reconoce avisa y dice a qué papel cae.
func TestBuild_DefaultPageSizeUnrecognizedWarns(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	if err := os.WriteFile(docPath, []byte(pageSizeUnrecognized), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "keeping A4"},
		{[]string{"--default-page-size", "Letter"}, "using the default page size Letter"},
	} {
		log := captureStderr(t, func() {
			runBuild(t, append([]string{docPath, "--format", "docx", "--output", t.TempDir()}, tc.args...)...)
		})
		if !strings.Contains(log, `page.size "Carta" is not a recognized paper size`) || !strings.Contains(log, tc.want) {
			t.Errorf("%v: want a warning ending in %q, got:\n%s", tc.args, tc.want, log)
		}
	}
}

var pdfMediaBox = regexp.MustCompile(`/MediaBox\s*\[\s*0 0 ([0-9.]+) ([0-9.]+)\s*\]`)

// pdfPageSize devuelve el MediaBox de la primera hoja del PDF, en puntos.
func pdfPageSize(t *testing.T, pdf string) (float64, float64) {
	t.Helper()
	m := pdfMediaBox.FindStringSubmatch(pdf)
	if m == nil {
		t.Fatal("no /MediaBox in the PDF")
	}
	w, err1 := strconv.ParseFloat(m[1], 64)
	h, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil {
		t.Fatalf("bad /MediaBox %q", m[0])
	}
	return w, h
}

func TestBuild_DefaultPageSizePDF(t *testing.T) {
	if _, err := chromium.NewChromiumManager("", false, &renderer.ChromiumLoggerAdapter{Logger: util.NewNoop()}).Detect(); err != nil {
		t.Skip("Chromium not available")
	}
	// A4 son 595.3 × 841.9 pt; sin bandera el PDF usa el A4 redondeado
	// de DefaultPDFOptions (8.27 × 11.69 in). Carta son 612 × 792 pt.
	isA4 := func(w, h float64) bool { return math.Abs(w-595.3) < 1 && math.Abs(h-841.9) < 1 }
	isLetter := func(w, h float64) bool { return math.Abs(w-612) < 0.5 && math.Abs(h-792) < 0.5 }

	baseW, baseH := pdfPageSize(t, langMustBuild(t, pageSizeNoPage, "pdf"))
	if !isA4(baseW, baseH) {
		t.Fatalf("no flag: MediaBox %v × %v, want A4", baseW, baseH)
	}
	for _, tc := range []struct {
		name   string
		source string
		args   []string
		letter bool
	}{
		{"no front matter, Letter", pageSizeNoFrontMatter, []string{"--default-page-size", "Letter"}, true},
		{"no page:, Letter", pageSizeNoPage, []string{"--default-page-size", "letter"}, true},
		{"no page:, A4", pageSizeNoPage, []string{"--default-page-size", "A4"}, false},
		{"page: A4 wins over Letter", pageSizeScalarA4, []string{"--default-page-size", "Letter"}, false},
		{"page: {size: Letter} wins over A4", pageSizeMapLetter, []string{"--default-page-size", "A4"}, true},
		{"unrecognized page:, no flag", pageSizeUnrecognized, nil, false},
		{"unrecognized page:, Letter", pageSizeUnrecognized, []string{"--default-page-size", "Letter"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, h := pdfPageSize(t, langMustBuild(t, tc.source, "pdf", tc.args...))
			if tc.letter && !isLetter(w, h) {
				t.Errorf("MediaBox %v × %v, want Letter (612 × 792)", w, h)
			}
			if !tc.letter && !isA4(w, h) {
				t.Errorf("MediaBox %v × %v, want A4", w, h)
			}
		})
	}
	// Sin bandera, un page: no reconocido conserva el A4 de siempre, el
	// mismo de un documento sin page:.
	if w, h := pdfPageSize(t, langMustBuild(t, pageSizeUnrecognized, "pdf")); w != baseW || h != baseH {
		t.Errorf("unrecognized page: without the flag: MediaBox %v × %v, want %v × %v", w, h, baseW, baseH)
	}
}

// TestMCPExportDefaultPageSize: `doclang mcp --default-page-size` llega al
// DOCX que escribe export, igual que en build.
func TestMCPExportDefaultPageSize(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		args   []string
		want   string
	}{
		{"default", pageSizeNoPage, nil, docxPgSzA4},
		{"Letter", pageSizeNoPage, []string{"--default-page-size", "Letter"}, docxPgSzLetter},
		{"front matter wins", pageSizeScalarA4, []string{"--default-page-size", "Letter"}, docxPgSzA4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "doc.md"), []byte(tc.source), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			args := append([]string{"-test.run=^TestMCPExportStdioProcess$", "--", "--root", dir}, tc.args...)
			cmd := exec.CommandContext(ctx, os.Args[0], args...)
			cmd.Env = append(cmd.Environ(), "DOCLANG_TEST_MCP_STDIO=1")
			cmd.Stderr = os.Stderr
			client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
			session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd}, nil)
			if err != nil {
				t.Fatalf("connect to MCP over stdio: %v", err)
			}
			defer func() {
				if err := session.Close(); err != nil {
					t.Errorf("close MCP session: %v", err)
				}
			}()
			result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "export",
				Arguments: map[string]any{"path": "doc.md", "format": "docx"},
			})
			if err != nil {
				t.Fatalf("call export: %v", err)
			}
			if result.IsError {
				t.Fatalf("export failed: %+v", result.Content)
			}
			parts := readDOCXParts(t, filepath.Join(dir, "doc.docx"))
			if got := docxPgSz(t, parts["word/document.xml"]); got != tc.want {
				t.Errorf("w:pgSz = %s, want %s", got, tc.want)
			}
		})
	}
}

// TestMCPExportDefaultPageSizePDF: con `doclang mcp --default-page-size
// Letter`, el PDF que escribe export sale en Carta para un documento sin
// page: y sigue en A4 para uno con page: A4.
func TestMCPExportDefaultPageSizePDF(t *testing.T) {
	if _, err := chromium.NewChromiumManager("", false, &renderer.ChromiumLoggerAdapter{Logger: util.NewNoop()}).Detect(); err != nil {
		t.Skip("Chromium not available")
	}
	isA4 := func(w, h float64) bool { return math.Abs(w-595.3) < 1 && math.Abs(h-841.9) < 1 }
	isLetter := func(w, h float64) bool { return math.Abs(w-612) < 0.5 && math.Abs(h-792) < 0.5 }

	dir := t.TempDir()
	for name, source := range map[string]string{"nopage.md": pageSizeNoPage, "a4.md": pageSizeScalarA4} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPExportStdioProcess$", "--", "--root", dir, "--default-page-size", "Letter")
	cmd.Env = append(cmd.Environ(), "DOCLANG_TEST_MCP_STDIO=1")
	cmd.Stderr = os.Stderr
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect to MCP over stdio: %v", err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Errorf("close MCP session: %v", err)
		}
	}()
	for _, tc := range []struct {
		name   string
		file   string
		letter bool
	}{
		{"no page:, Letter", "nopage", true},
		{"page: A4 wins over Letter", "a4", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{
				Name:      "export",
				Arguments: map[string]any{"path": tc.file + ".md", "format": "pdf"},
			})
			if err != nil {
				t.Fatalf("call export: %v", err)
			}
			if result.IsError {
				t.Fatalf("export failed: %+v", result.Content)
			}
			pdf, err := os.ReadFile(filepath.Join(dir, tc.file+".pdf"))
			if err != nil {
				t.Fatal(err)
			}
			w, h := pdfPageSize(t, string(pdf))
			t.Logf("MediaBox %v × %v", w, h)
			if tc.letter && !isLetter(w, h) {
				t.Errorf("MediaBox %v × %v, want Letter (612 × 792)", w, h)
			}
			if !tc.letter && !isA4(w, h) {
				t.Errorf("MediaBox %v × %v, want A4", w, h)
			}
		})
	}
}

// TestMCPDefaultPageSizeInvalid: un valor inválido impide arrancar el
// servidor, con el mismo mensaje que build.
func TestMCPDefaultPageSizeInvalid(t *testing.T) {
	cmd := NewMCPCommand()
	cmd.SetArgs([]string{"--default-page-size", "Legal"})
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	err := cmd.Execute()
	if err == nil || !strings.HasPrefix(err.Error(), "--default-page-size: invalid paper size") {
		t.Fatalf("want a --default-page-size usage error, got %v", err)
	}
}
