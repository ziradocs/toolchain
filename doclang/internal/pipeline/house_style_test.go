// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import (
	"encoding/json"
	"fmt"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/util"
)

// TestWithHouseSections: se prende lo que no lleva la llave enabled y nada más,
// sin tocar el AST de Prepare.
func TestWithHouseSections(t *testing.T) {
	state := func(hf *ast.HeaderFooterConfig) string {
		if hf == nil {
			return "none"
		}
		one := func(h *ast.HeaderConfig, f *ast.FooterConfig) string {
			s := ""
			if h != nil {
				s += fmt.Sprintf(" h=%v", h.Enabled)
			}
			if f != nil {
				s += fmt.Sprintf(" f=%v", f.Enabled)
			}
			return s
		}
		s := "global" + one(hf.Header, hf.Footer)
		for _, name := range []string{"title", "content"} {
			if l := hf.LayoutDefaults[name]; l != nil {
				s += " " + name + one(l.Header, l.Footer)
			}
		}
		return s
	}
	for _, tt := range []struct{ yaml, want string }{
		{"title: T\n", "none"},
		{"header:\n  text: {left: X}\nfooter:\n  page_numbers: true\n", "global h=true f=true"},
		{"header:\n  enabled: false\n  text: {left: X}\nfooter:\n  enabled: true\n", "global h=false f=true"},
		{"header: {}\nfooter:\n  enabled: false\n", "global h=true f=false"},
		{"header:\n  enabled:\n  text: {left: X}\n", "global h=true"},
		{"header:\nfooter:\n  text: {left: X}\n", "global f=true"},
		{"header: {text: {left: X}}\nlayout_defaults:\n  title: {header: {enabled: false}, footer: {enabled: false}}\n  content: {footer: {text: {left: X}}}\n",
			"global h=true title h=false f=false content f=true"},
		{"layout_defaults:\n  title:\n  content: {header: {text: {left: X}}}\n", "global content h=true"},
		{"header: &apagado\n  enabled: false\nfooter:\n  <<: *apagado\n  text: {left: X}\n", "global h=false f=false"},
	} {
		p, err := Prepare(util.NewNoop(), []byte("---\nmode: auto\n"+tt.yaml+"---\n# Uno\n\nTexto.\n"), PrepareOptions{InputFile: "d.md", MaxInputBytes: util.DefaultMaxInputBytes})
		if err != nil {
			t.Fatalf("%q: %v", tt.yaml, err)
		}
		before, err := json.Marshal(p.Doc)
		if err != nil {
			t.Fatal(err)
		}
		if got := state(withHouseSections(p.Doc, p.frontMatter).FrontMatter.HeaderFooter); got != tt.want {
			t.Errorf("%q:\n got %s\nwant %s", tt.yaml, got, tt.want)
		}
		if after, _ := json.Marshal(p.Doc); string(after) != string(before) {
			t.Errorf("%q: the prepared AST changed", tt.yaml)
		}
	}
	doc := &ast.AST{}
	if withHouseSections(nil, "") != nil || withHouseSections(doc, "header: {}") != doc {
		t.Error("a document without front matter changed")
	}
}
