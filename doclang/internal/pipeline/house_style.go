// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package pipeline

import (
	"fmt"

	"go.yaml.in/yaml/v3"

	"go.ziradocs.com/core/v2/ast"
)

// ValidateHouseStyleFormat rechaza --house-style con html y markdown: solo el
// PDF y el DOCX tienen hojas con encabezado y pie de la organización, y sin
// el error la bandera se habría ignorado en silencio y el archivo saldría sin
// el logo ni el aviso.
func ValidateHouseStyleFormat(format string) error {
	switch format {
	case "pdf", "docx":
		return nil
	}
	return fmt.Errorf("--house-style does not apply to --format %s: it sets the page header and footer of pdf and docx", format)
}

// enabledKeys es, de un front matter, solo si cada header: y footer: lleva la
// llave enabled. Enabled es nil si no la lleva: el AST no lo distingue de
// enabled: false.
type enabledKeys struct {
	Header *enabledKey `yaml:"header"`
	Footer *enabledKey `yaml:"footer"`
}

type enabledKey struct {
	Enabled *bool `yaml:"enabled"`
}

func (k *enabledKey) missing() bool { return k != nil && k.Enabled == nil }

// withHouseSections prende los header: y footer: que no llevan la llave
// enabled, también los de layout_defaults: con --house-style solo un enabled:
// false escrito apaga los textos y el número. source es el YAML del front
// matter antes de los filtros, que no lo conservan. Como withTitle, no toca el
// AST de la etapa Prepare.
func withHouseSections(doc *ast.AST, source string) *ast.AST {
	if doc == nil || doc.FrontMatter == nil || doc.FrontMatter.HeaderFooter == nil {
		return doc
	}
	var keys struct {
		enabledKeys    `yaml:",inline"`
		LayoutDefaults map[string]enabledKeys `yaml:"layout_defaults"`
	}
	if err := yaml.Unmarshal([]byte(source), &keys); err != nil {
		return doc // el parser ya lo leyó: no pasa
	}
	enable := func(header *ast.HeaderConfig, footer *ast.FooterConfig, k enabledKeys) (*ast.HeaderConfig, *ast.FooterConfig) {
		if header != nil && k.Header.missing() {
			h := *header
			h.Enabled = true
			header = &h
		}
		if footer != nil && k.Footer.missing() {
			f := *footer
			f.Enabled = true
			footer = &f
		}
		return header, footer
	}

	hf := *doc.FrontMatter.HeaderFooter
	hf.Header, hf.Footer = enable(hf.Header, hf.Footer, keys.enabledKeys)
	if hf.LayoutDefaults != nil {
		layouts := make(map[string]*ast.LayoutHeaderFooterConfig, len(hf.LayoutDefaults))
		for name, l := range hf.LayoutDefaults {
			if l != nil {
				c := *l
				c.Header, c.Footer = enable(c.Header, c.Footer, keys.LayoutDefaults[name])
				l = &c
			}
			layouts[name] = l
		}
		hf.LayoutDefaults = layouts
	}
	copied, fm := *doc, *doc.FrontMatter
	fm.HeaderFooter = &hf
	copied.FrontMatter = &fm
	return &copied
}
