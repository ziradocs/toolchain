// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/util"
)

// TestNewServerWithOptions_InvalidDefaultLang: un --default-lang mal formado
// no arranca el servidor y el error lo nombra.
func TestNewServerWithOptions_InvalidDefaultLang(t *testing.T) {
	_, err := NewServerWithOptions(util.NewNoop(), Options{Root: t.TempDir(), DefaultLang: "pt_BR"})
	if err == nil || !strings.Contains(err.Error(), "--default-lang") || !strings.Contains(err.Error(), "BCP 47") {
		t.Fatalf("want a --default-lang error, got %v", err)
	}
}

// TestDefaultLang_GetASTAndPreview: con --default-lang, get_ast resuelve el
// \ref en ese idioma sin poner lang: en el AST, y preview declara el idioma
// en <html lang>. Sin la bandera, todo sigue en español.
func TestDefaultLang_GetASTAndPreview(t *testing.T) {
	for _, tc := range []struct {
		lang, ref, htmlLang string
	}{
		{"", "[Ecuación 1]", `<html lang="es"`},
		{"en", "[Equation 1]", `<html lang="en"`},
		{"zh-cn", "[Ecuación 1]", `<html lang="zh-cn"`}, // sin etiquetas propias: caen al español
	} {
		s, ctx := newExportSession(t, Options{Root: t.TempDir(), DefaultLang: tc.lang})

		res := callTool(t, s, ctx, "get_ast", map[string]any{"source": xrefSource})
		if res.IsError {
			t.Fatalf("%q: get_ast error: %s", tc.lang, resultText(t, res))
		}
		ast := resultText(t, res)
		if !strings.Contains(ast, tc.ref) {
			t.Errorf("%q: want %q in get_ast", tc.lang, tc.ref)
		}
		if strings.Contains(ast, `"lang"`) || strings.Contains(ast, `"frontMatter"`) {
			t.Errorf("%q: get_ast carries an injected front matter or lang: %s", tc.lang, ast)
		}

		res = callTool(t, s, ctx, "preview", map[string]any{"source": xrefSource})
		if res.IsError {
			t.Fatalf("%q: preview error: %s", tc.lang, resultText(t, res))
		}
		if html := resultText(t, res); !strings.Contains(html, tc.htmlLang) {
			t.Errorf("%q: want %s in preview", tc.lang, tc.htmlLang)
		}
	}
}

// TestDefaultLang_PreviewFrontMatterWins: el lang: del documento le gana a
// la bandera del servidor.
func TestDefaultLang_PreviewFrontMatterWins(t *testing.T) {
	s, ctx := newExportSession(t, Options{Root: t.TempDir(), DefaultLang: "en"})
	res := callTool(t, s, ctx, "preview", map[string]any{"source": "---\nlang: es-MX\n---\n" + xrefSource})
	html := resultText(t, res)
	if !strings.Contains(html, `<html lang="es-MX"`) || !strings.Contains(html, ">Ecuación 1</a>") {
		t.Errorf("front matter lang lost in preview")
	}
}

// TestDefaultLang_Export: export usa la bandera del servidor como build usa
// la suya.
func TestDefaultLang_Export(t *testing.T) {
	f := newExportFixture(t)
	f.write(t, "a.md", xrefSource)
	s, ctx := newExportSession(t, Options{Root: f.root, DefaultLang: "en-US"})
	exportOK(t, s, ctx, map[string]any{"path": "a.md", "format": "html"})
	data, err := os.ReadFile(filepath.Join(f.root, "a.html"))
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	if !strings.Contains(html, `<html lang="en-US"`) || !strings.Contains(html, ">Equation 1</a>") {
		t.Errorf("export html not in en-US")
	}
}
