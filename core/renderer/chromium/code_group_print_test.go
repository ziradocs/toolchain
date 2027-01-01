// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package chromium

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/renderer"
	"go.ziradocs.com/core/v2/util"
)

// codeGroupPrintLines es el largo del bloque que no cabe en una hoja.
const codeGroupPrintLines = 140

// codeGroupPrintSource junta los grupos de código que en papel se leen
// distinto: varias pestañas, una sola, etiquetas ausentes o con HTML y
// {{variables}}, un bloque de varias hojas y grupos anidados.
func codeGroupPrintSource() string {
	var long strings.Builder
	for i := 1; i <= codeGroupPrintLines; i++ {
		fmt.Fprintf(&long, "line_%03d = 1\n", i)
	}
	return `---
title: "Groups"
mode: flex
lang: en
variables:
  team: "R&D"
---

# First

:::code-group
` + "```typescript [events.ts]\nexport const renew = 1\n```\n```sql [renewals.sql]\nselect id from accounts;\n```\n```go [main.go]\nfunc main() {}\n```" + `
:::

# Second

:::code-group
` + "```bash [only.sh]\necho only\n```" + `
:::

# Labels

:::code-group
` + "```python\nno_label = 1\n```\n```\nno language\n```\n```yaml [<b>x</b> {{team}}]\nkey: 3\n```" + `
:::

# Long

:::code-group
` + "```python [short.py]\nshort = 1\n```\n```python [long.py]\n" + long.String() + "```\n```python [end.py]\nend = 1\n```" + `
:::

# Nested

::: grid

::: column typed
:::code-group
` + "```js [grid-a.js]\ngridA()\n```\n```js [grid-b.js]\ngridB()\n```" + `
:::
:::

::: column
Right.
:::

:::

:::info Notice
Text.

:::code-group
` + "```js [notice-a.js]\nnoticeA()\n```\n```js [notice-b.js]\nnoticeB()\n```" + `
:::
:::
`
}

// codeGroupPrintWant es lo que trae el papel, en orden: la etiqueta de cada
// bloque seguida de su código.
func codeGroupPrintWant() []string {
	want := []string{
		"events.ts", "export const renew = 1", "renewals.sql", "select id from accounts;", "main.go", "func main() {}",
		"only.sh", "echo only",
		"python", "no_label = 1", "Code 2", "no language", "<b>x</b> R&D", "key: 3",
		"short.py", "short = 1", "long.py",
	}
	for i := 1; i <= codeGroupPrintLines; i++ {
		want = append(want, fmt.Sprintf("line_%03d = 1", i))
	}
	return append(want, "end.py", "end = 1",
		"grid-a.js", "gridA()", "grid-b.js", "gridB()",
		"notice-a.js", "noticeA()", "notice-b.js", "noticeB()")
}

func codeGroupPrintHTML(t *testing.T, vars map[string]string) string {
	t.Helper()
	doc, _ := parser.New(util.NewNoop()).ParseDocument(codeGroupPrintSource(), "groups.doclang")
	if doc == nil {
		t.Fatal("ParseDocument devolvió nil")
	}
	return renderer.GenerateDocumentHTML(doc, renderer.DocumentHTMLOptions{
		Title:          "Groups",
		ThemeVariables: vars,
		// Modos offline para que el HTML no lleve scripts de CDN.
		PlantUMLMode: "offline-inline",
		MermaidMode:  "offline-inline",
		ChartMode:    "offline-inline",
		MapMode:      "offline-inline",
		MathMode:     "offline-inline",
	}, renderer.NewDefaultRenderContext())
}

// El PDF de un grupo de código traía la barra con todas las etiquetas y solo
// el código de la primera pestaña: el resto se perdía sin aviso.
func TestRenderHTMLToPDF_CodeGroupKeepsEveryTab(t *testing.T) {
	r := newTestChromiumRenderer(t)
	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("needs pdftotext")
	}
	out := filepath.Join(t.TempDir(), "groups.pdf")
	if err := r.RenderHTMLToPDF(context.Background(), codeGroupPrintHTML(t, nil), out, DefaultPDFOptions()); err != nil {
		t.Fatal(err)
	}
	text, err := exec.Command(pdftotext, "-layout", out, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	// Renglón por renglón: una barra de pestañas pondría varias etiquetas en
	// el mismo. El texto de la segunda columna del grid puede compartir
	// renglón con el grupo de la primera, así que se compara el principio.
	var got []string
	want := codeGroupPrintWant()
	for _, line := range strings.Split(strings.ReplaceAll(string(text), "\f", "\n"), "\n") {
		line, _, _ = strings.Cut(strings.TrimSpace(line), "   ")
		for _, w := range want {
			if line == w {
				got = append(got, line)
				break
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("printed labels and code = %q\nwant %q\nPDF text:\n%s", got, want, text)
	}
}

// codeGroupView es lo que se ve de los grupos: cuántas pestañas, etiquetas y
// bloques, el código visible del primero y los colores de su etiqueta.
type codeGroupView struct {
	Tabs, Labels, Code int
	FirstGroup         string
	Background, Color  string
	Adjust             string
}

const codeGroupViewProbe = `(() => {
  const visible = (sel, root) => [...(root || document).querySelectorAll(sel)].filter(e => e.getClientRects().length > 0);
  const label = getComputedStyle(document.querySelector('.code-group-label') || document.body);
  return {
    Tabs: visible('.code-group-tab').length,
    Labels: visible('.code-group-label').length,
    Code: visible('.code-group-block pre').length,
    FirstGroup: visible('.code-group-block code', document.querySelector('.code-group')).map(e => e.textContent.trim()).join('|'),
    Background: label.backgroundColor,
    Color: label.color,
    Adjust: label.printColorAdjust,
  };
})()`

// En pantalla el grupo sigue siendo de pestañas, con un solo bloque a la
// vista; al imprimir ese mismo HTML desde el navegador salen todos, esté la
// pestaña que esté activa, con los colores de pestaña del tema.
func TestCodeGroup_ScreenTabsAndPrintedBlocks(t *testing.T) {
	path := requireTestChromiumPath(t)
	mgr := newChromiumManager(path, false, noopChromiumLogger{}, DefaultChromiumBrand)
	ctx, cancel, err := mgr.CreateContext(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	ctx, cancelTimeout := context.WithTimeout(ctx, 60*time.Second)
	defer cancelTimeout()

	file := filepath.Join(t.TempDir(), "groups.html")
	html := codeGroupPrintHTML(t, map[string]string{
		"--doclang-code-tab-active-bg":    "#fde68a",
		"--doclang-code-tab-active-color": "#123456",
	})
	if err := os.WriteFile(file, []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}

	const groups, blocks = 6, 14
	view := func(media string) codeGroupView {
		t.Helper()
		var got codeGroupView
		if err := chromedp.Do(ctx,
			chromedp.Func(func(ctx context.Context, t *chromedp.Target) error { return setEmulatedMedia(ctx, t, media) }),
			store(&got, chromedp.Evaluate[codeGroupView](codeGroupViewProbe)),
		); err != nil {
			t.Fatalf("chromedp: %v", err)
		}
		return got
	}
	checkScreen := func(when, code string) {
		t.Helper()
		got := view("screen")
		if got.Tabs != blocks || got.Labels != 0 || got.Code != groups || got.FirstGroup != code {
			t.Errorf("%s: on screen %+v, want %d tabs, no labels, %d blocks and %q", when, got, blocks, groups, code)
		}
	}
	checkPrint := func(when string) {
		t.Helper()
		got := view("print")
		if got.Tabs != 0 || got.Labels != blocks || got.Code != blocks ||
			got.FirstGroup != "export const renew = 1|select id from accounts;|func main() {}" {
			t.Errorf("%s: in print %+v, want no tabs and %d labels and blocks", when, got, blocks)
		}
		if got.Background != "rgb(253, 230, 138)" || got.Color != "rgb(18, 52, 86)" {
			t.Errorf("%s: printed label %s on %s, want the theme's active tab colors", when, got.Color, got.Background)
		}
		// Sin esto, imprimir desde el navegador con los fondos apagados deja
		// la etiqueta en gris claro sobre blanco.
		if got.Adjust != "exact" {
			t.Errorf("%s: printed label has print-color-adjust %q, want exact", when, got.Adjust)
		}
	}

	if err := chromedp.Do(ctx,
		// Sin CDN no hay mermaid, y el script del documento, que también
		// conecta las pestañas, lo inicializa antes que nada.
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{
				Source: "window.mermaid = { initialize() {} }",
			})
			return err
		}),
		chromedp.Navigate("file://"+file),
	); err != nil {
		t.Fatal(err)
	}
	checkScreen("first tab", "export const renew = 1")
	checkPrint("first tab")
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`document.querySelectorAll('.code-group-tab')[1].click()`)); err != nil {
		t.Fatal(err)
	}
	checkScreen("second tab", "select id from accounts;")
	checkPrint("second tab")
}
