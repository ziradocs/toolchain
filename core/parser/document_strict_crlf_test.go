// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package parser_test

import (
	"encoding/json"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
	"go.ziradocs.com/core/v2/formatter"
	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// Issue #561: un documento strict con finales de línea CRLF no compilaba. El
// chequeo de columna 1 de SECTION comparaba la línea cruda (con su "\r") con
// la recortada, así que todo SECTION salía como "must start at column 1" y el
// cuerpo de cada sección como contenido suelto. Las presentaciones strict y
// los documentos flex ya leían CRLF.
//
// Desde que ParseDocument lee los finales de línea como LF (lineend.ToLF), el
// documento con CRLF es el de su versión LF, también en lo que se lee tal
// cual: un CODE, un :::code-group, un <<mermaid>>, un <<column>> sin typed o
// un <<math>> ya no conservan el "\r" de cada línea. Ver crlf_verbatim_test.go
// para los otros dialectos.

const crlfStrictDoc = `---
mode: strict
title: "Política"
---

SECTION "Política"

  TEXT
    Hola **mundo**, ver \ref{tbl-a}.
    Segunda línea del párrafo.

  POINTS
    - uno
    - dos
      - anidado

  TABLE
    headers: ["A", "B"]
    rows: [
      ["1", "2"],
      ["3", "4"]
    ]
    caption: "Tabla A"
    label: tbl-a

SECTION "Detalle"
  level: 2
  id: detalle

  TABLE
    | X | Y |
    |---|---|
    | a | b |

  CODE go
    x := 1
    y := 2

  QUOTE
    Una cita.

  <<mermaid>>
  graph TD
    A --> B
  <<end>>

  :::info
  Nota dentro del bloque.
  :::

SECTION "Más"
  level: 3

  CHECKLIST
    - [x] hecho
    - [ ] falta

SECTION "Cierre"

  TEXT
    Fin.
`

func toCRLF(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

// mixedEndings alterna LF y CRLF línea por línea, empezando por CRLF.
func mixedEndings(s string) string {
	lines := strings.SplitAfter(s, "\n")
	for i, l := range lines {
		if i%2 == 0 && strings.HasSuffix(l, "\n") {
			lines[i] = strings.TrimSuffix(l, "\n") + "\r\n"
		}
	}
	return strings.Join(lines, "")
}

func parseDocumentJSON(t *testing.T, src string) (map[string]any, []diagnostics.Diagnostic) {
	t.Helper()
	doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
	if doc == nil {
		t.Fatalf("ParseDocument devolvió un AST nil: %v", diags)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out, diags
}

// stringsWithCR devuelve las rutas de las cadenas del AST serializado que
// tienen un "\r".
func stringsWithCR(v any, path string) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			out = append(out, stringsWithCR(e, path+"."+k)...)
		}
	case []any:
		for i, e := range x {
			out = append(out, stringsWithCR(e, path+"["+strconv.Itoa(i)+"]")...)
		}
	case string:
		if strings.Contains(x, "\r") {
			out = append(out, path)
		}
	}
	return out
}

var nonce = regexp.MustCompile(`nonce-[A-Za-z0-9+/=]+|nonce="[A-Za-z0-9+/=]+"`)

func TestStrictDocument_CRLFParsesLikeLF(t *testing.T) {
	const withNodeID = "<!-- node-id: SecDetalle -->\nSECTION \"Detalle\""
	nodeIDLF := strings.Replace(crlfStrictDoc, "SECTION \"Detalle\"", withNodeID, 1)
	noFinalLF := strings.TrimSuffix(crlfStrictDoc, "\n")
	cases := map[string]struct{ src, lf string }{
		"CRLF":                 {toCRLF(crlfStrictDoc), crlfStrictDoc},
		"LF y CRLF mezclados":  {mixedEndings(crlfStrictDoc), crlfStrictDoc},
		"BOM y CRLF":           {"\xef\xbb\xbf" + toCRLF(crlfStrictDoc), crlfStrictDoc},
		"CRLF sin salto final": {toCRLF(noFinalLF), noFinalLF},
		"CRLF con node-id":     {toCRLF(nodeIDLF), nodeIDLF},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			want, wantDiags := parseDocumentJSON(t, c.lf)
			if msgs := errorMessagesOf(wantDiags); len(msgs) > 0 {
				t.Fatalf("la versión LF debe compilar: %v", msgs)
			}
			got, diags := parseDocumentJSON(t, c.src)
			if msgs := errorMessagesOf(diags); len(msgs) > 0 {
				t.Fatalf("un documento strict con %s debe compilar como su versión LF, errores: %v", name, msgs)
			}
			if !reflect.DeepEqual(diagKeys(diags), diagKeys(wantDiags)) {
				t.Errorf("diagnósticos distintos a los de LF:\n got %v\nwant %v", diagKeys(diags), diagKeys(wantDiags))
			}
			for _, p := range stringsWithCR(got, "") {
				t.Errorf("un \\r de la fuente llegó a %s: es parte del final de línea", p)
			}
			if !reflect.DeepEqual(got, want) {
				gj, _ := json.MarshalIndent(got, "", " ")
				wj, _ := json.MarshalIndent(want, "", " ")
				t.Errorf("el AST con %s difiere del de LF:\n got %s\nwant %s", name, gj, wj)
			}
		})
	}
}

// La API pública NewDocumentStrictParser lee CRLF igual que ParseDocument.
func TestNewDocumentStrictParser_CRLF(t *testing.T) {
	src := "---\r\nmode: strict\r\n---\r\n\r\nSECTION \"A\"\r\n\r\n  TEXT\r\n    hola\r\n\r\nSECTION \"B\"\r\n  level: 2\r\n  id: b\r\n"
	doc, diags := parser.NewDocumentStrictParser(src, util.NewNoop()).Parse()
	if msgs := errorMessagesOf(diags); len(msgs) > 0 {
		t.Fatalf("errores inesperados: %v", msgs)
	}
	if len(doc.ContentBlocks) != 1 || doc.ContentBlocks[0].Heading != "A" {
		t.Fatalf("se esperaba una sección \"A\", got %+v", doc.ContentBlocks)
	}
	els := doc.ContentBlocks[0].Elements
	if len(els) != 2 {
		t.Fatalf("se esperaban el párrafo y el encabezado de B, got %d elementos", len(els))
	}
	if h, ok := els[1].(*ast.TextElement); !ok || h.Level != 2 || h.HeadingAnchor != "b" {
		t.Errorf("B debe ser un encabezado de nivel 2 con id b, got %+v", els[1])
	}
}

// Con CRLF los errores de un documento roto salen en la misma línea y
// columna, y con el mismo texto, que con LF. Un SECTION sangrado sigue
// siendo un error, y un SECTION seguido de espacios o de un tab también, con
// LF y con CRLF: el arreglo solo quita el "\r" del final de línea.
func TestStrictDocument_CRLFDiagnosticsMatchLF(t *testing.T) {
	broken := "---\n" +
		"mode: strict\n" +
		"---\n" +
		"\n" +
		"SECTION \"A\"\n" + // 5
		"  level: 7\n" +
		"  numbered: true\n" +
		"\n" +
		"  TEXXT\n" +
		"    perdido\n" +
		"\n" +
		"  SECTION \"Sangrado\"\n" + // 12
		"\n" +
		"SECTION \"Espacios\"  \n" + // 14: dos espacios al final
		"  level: dos\n" +
		"\n" +
		"SECTION \"Tab\"\t\n" + // 17: un tab al final
		"\n" +
		"SECTION \"Fin\"\n" +
		"  id: fin\n"
	_, lfDiags := parser.New(util.NewNoop()).ParseDocument(broken, "d.doclang")
	_, crlfDiags := parser.New(util.NewNoop()).ParseDocument(toCRLF(broken), "d.doclang")
	if len(errorMessagesOf(lfDiags)) < 5 {
		t.Fatalf("la fuente debe dar varios errores con LF, got %v", diagKeys(lfDiags))
	}
	for _, line := range []int{12, 14, 17} {
		found := false
		for _, d := range lfDiags {
			if d.IsError() && d.Position.Line == line && strings.Contains(d.Message, "must start at column 1") {
				found = true
			}
		}
		if !found {
			t.Errorf("con LF, la línea %d debe dar \"must start at column 1\", got %v", line, diagKeys(lfDiags))
		}
	}
	if !reflect.DeepEqual(diagKeys(crlfDiags), diagKeys(lfDiags)) {
		t.Errorf("con CRLF los diagnósticos difieren de LF:\n crlf %v\n   lf %v", diagKeys(crlfDiags), diagKeys(lfDiags))
	}
	for _, d := range crlfDiags {
		if strings.Contains(d.Message, "\r") {
			t.Errorf("un mensaje cita el \\r del final de línea: %q", d.Message)
		}
	}
}

// De punta a punta en core: el HTML del documento y la salida de fmt son los
// de LF. fmt escribe LF, igual que slidelang fmt, también en el contenido
// literal de CODE y de los diagramas.
func TestStrictDocument_CRLFRendersAndFormatsLikeLF(t *testing.T) {
	render := func(src string) (string, string) {
		t.Helper()
		doc, diags := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
		if msgs := errorMessagesOf(diags); len(msgs) > 0 {
			t.Fatalf("errores inesperados: %v", msgs)
		}
		// El nonce de la CSP cambia en cada render.
		html := nonce.ReplaceAllString(renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{}, nil), "nonce-N")
		out, err := formatter.FormatDocumentStrict(doc)
		if err != nil {
			t.Fatal(err)
		}
		return html, out
	}
	lfHTML, lfFmt := render(crlfStrictDoc)
	crlfHTML, crlfFmt := render(toCRLF(crlfStrictDoc))

	if crlfHTML != lfHTML {
		t.Errorf("el HTML con CRLF difiere del de LF")
	}
	if strings.Contains(crlfHTML, "\r") {
		t.Errorf("el HTML con CRLF tiene un \\r")
	}
	if crlfFmt != lfFmt {
		t.Errorf("fmt con CRLF difiere de fmt con LF:\n got %q\nwant %q", crlfFmt, lfFmt)
	}
	_, twice := render(crlfFmt)
	if twice != crlfFmt {
		t.Errorf("fmt no es idempotente sobre su propia salida:\n got %q\nwant %q", twice, crlfFmt)
	}
}

func errorMessagesOf(diags []diagnostics.Diagnostic) []string {
	var out []string
	for _, d := range diags {
		if d.IsError() {
			out = append(out, d.Message)
		}
	}
	return out
}

type diagKey struct {
	Severity  string
	Message   string
	Line, Col int
	RuleID    string
}

func diagKeys(diags []diagnostics.Diagnostic) []diagKey {
	out := []diagKey{}
	for _, d := range diags {
		out = append(out, diagKey{string(d.Severity), d.Message, d.Position.Line, d.Position.Column, d.RuleID})
	}
	return out
}

// Una línea en blanco dentro de lo que se lee tal cual queda igual que en LF:
// sin el "\r" en el AST, y fmt la escribe vacía, sin sangría ni "\r". Antes
// de #561 quedaba como "\r" en un :::code-group, un <<column>> sin typed y un
// <<math>> con math-source-v1, y fmt la escribía como "  \r". Las líneas con
// texto tampoco lo conservan.
func TestStrictDocument_CRLFBlankLinesInVerbatimBlocks(t *testing.T) {
	const doc = `---
mode: strict
ast_capabilities: [math-source-v1]
---

SECTION "A"

  CODE go
    a

    b

  :::code-group
  ` + "```go" + `
  a

  b
  ` + "```" + `
  :::

  <<mermaid>>
  graph TD

    A --> B
  <<end>>

  <<math>>
    x^2

    + y
  <<end>>

  <<grid>>
  <<column typed>>
    CODE go
      c

      d
  <<column>>
  Prosa uno.

  Prosa dos.
  <<end>>
`
	// La misma fuente con las líneas en blanco sangradas.
	indented := strings.NewReplacer("    a\n\n", "    a\n    \n", "  a\n\n  b", "  a\n  \n  b", "  Prosa uno.\n\n", "  Prosa uno.\n  \n").Replace(doc)
	for name, lf := range map[string]string{"en blanco": doc, "en blanco con sangría": indented} {
		t.Run(name, func(t *testing.T) {
			want, wantDiags := parseDocumentJSON(t, lf)
			if msgs := errorMessagesOf(wantDiags); len(msgs) > 0 {
				t.Fatalf("la versión LF debe compilar: %v", msgs)
			}
			got, diags := parseDocumentJSON(t, toCRLF(lf))
			if !reflect.DeepEqual(diagKeys(diags), diagKeys(wantDiags)) {
				t.Fatalf("diagnósticos distintos a los de LF: %v", diagKeys(diags))
			}
			for _, p := range stringsWithCR(got, "") {
				t.Errorf("un \\r de la fuente llegó a %s", p)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("el AST con CRLF difiere del de LF")
			}

			format := func(src string) string {
				t.Helper()
				d, _ := parser.New(util.NewNoop()).ParseDocument(src, "d.doclang")
				out, err := formatter.FormatDocumentStrict(d)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			lfOut, crlfOut := format(lf), format(toCRLF(lf))
			if crlfOut != lfOut {
				t.Errorf("fmt con CRLF difiere de fmt con LF:\n got %q\nwant %q", crlfOut, lfOut)
			}
			for i, line := range strings.Split(crlfOut, "\n") {
				if strings.TrimSpace(line) == "" && line != "" {
					t.Errorf("fmt línea %d: una línea en blanco sale como %q, con LF sale vacía", i+1, line)
				}
			}
		})
	}
}
