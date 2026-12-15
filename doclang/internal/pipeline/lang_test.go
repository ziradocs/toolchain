// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import (
	"encoding/json"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/parser"
	"go.ziradocs.com/core/v2/util"
)

func TestValidateDefaultLang(t *testing.T) {
	for _, ok := range []string{"", "en", "en-US", "pt-br", "zh-cn", "es-MX", "zh-Hans-CN"} {
		if err := ValidateDefaultLang(ok); err != nil {
			t.Errorf("%q: unexpected error %v", ok, err)
		}
	}
	for _, bad := range []string{"pt_BR", "e", "en-", "english language", "es\n", "<es>"} {
		err := ValidateDefaultLang(bad)
		if err == nil {
			t.Errorf("%q: want an error", bad)
			continue
		}
		if !strings.Contains(err.Error(), "BCP 47") {
			t.Errorf("%q: unclear error %q", bad, err)
		}
	}
}

const xrefPlain = "# Doc\n\nSee \\ref{eq:euler} below.\n\n<<math>>\ne^{i\\pi} + 1 = 0\n" + `label: "eq:euler"` + "\n<<end>>\n"

// TestPrepare_DefaultLangResolvesRefsWithoutTouchingAST: con DefaultLang el
// texto del \ref sale en ese idioma, pero el AST que queda (el que ven los
// filtros, el lint y get_ast) no gana front matter ni lang:.
func TestPrepare_DefaultLangResolvesRefsWithoutTouchingAST(t *testing.T) {
	cases := []struct {
		name, source, lang, want, wantFMLang string
		wantFM                               bool
	}{
		{"sin front matter, sin bandera", xrefPlain, "", "[Ecuación 1]", "", false},
		{"sin front matter, en", xrefPlain, "en", "[Equation 1]", "", false},
		{"front matter sin lang, en-US", "---\ntitle: T\n---\n" + xrefPlain, "en-US", "[Equation 1]", "", true},
		{"front matter con lang gana", "---\nlang: es\n---\n" + xrefPlain, "en", "[Ecuación 1]", "es", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Prepare(util.NewNoop(), []byte(tc.source), PrepareOptions{InputFile: "doc.md", MaxInputBytes: util.DefaultMaxInputBytes, DefaultLang: tc.lang})
			if err != nil {
				t.Fatal(err)
			}
			if p.DefaultLang != tc.lang {
				t.Errorf("Prepared.DefaultLang = %q", p.DefaultLang)
			}
			b, err := json.Marshal(p.Doc)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), tc.want) {
				t.Errorf("want %q in the AST: %s", tc.want, b)
			}
			if (p.Doc.FrontMatter != nil) != tc.wantFM {
				t.Fatalf("front matter present = %v, want %v", p.Doc.FrontMatter != nil, tc.wantFM)
			}
			if p.Doc.FrontMatter != nil && p.Doc.FrontMatter.Lang != tc.wantFMLang {
				t.Errorf("FrontMatter.Lang = %q, want %q", p.Doc.FrontMatter.Lang, tc.wantFMLang)
			}
		})
	}
}

// TestXrefTransform_RestoresFrontMatterOnError: si xref falla (label
// repetido), el front matter del documento queda como estaba.
func TestXrefTransform_RestoresFrontMatterOnError(t *testing.T) {
	src := "---\ntitle: T\n---\n# Doc\n\n<<math>>\na = b\n" + `label: "eq:dup"` + "\n<<end>>\n\n<<math>>\nc = d\n" + `label: "eq:dup"` + "\n<<end>>\n"
	doc, _ := parser.New(util.NewNoop()).ParseDocument(src, "doc.md")
	fm := doc.FrontMatter
	if _, err := XrefTransform("en")(doc); err == nil {
		t.Fatal("want the duplicate label error")
	}
	if doc.FrontMatter != fm || fm.Lang != "" {
		t.Errorf("front matter not restored: %p (was %p), lang %q", doc.FrontMatter, fm, doc.FrontMatter.Lang)
	}
}
