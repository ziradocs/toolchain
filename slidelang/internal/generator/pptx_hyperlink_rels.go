// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package generator

import (
	"archive/zip"
	"bytes"
	"io"
	"path"
	"regexp"
	"strings"
)

// pptxgo (Paragraph.Hyperlink) agrega una relación de hipervínculo por cada
// llamada, y el PPTX escribe un vínculo con formatos mezclados como varias
// corridas: [**neg** y *it* y `cod`](https://marcas.com) dejaba cinco
// relaciones con el mismo destino en el .rels de la lámina. Para imágenes
// pptxgo ya reutiliza la relación (RelationshipManager.AddImage); para
// hipervínculos no expone cómo, así que pptxDedupeHyperlinkRels lo hace sobre
// el paquete ya escrito: deja una relación por par (parte, destino) y le
// apunta cada atributo r:* de esa parte que nombraba a una de las que quita
// (a:hlinkClick, y también a:hlinkHover u otro, aunque hoy el PPTX no los
// escribe). Si pptxgo llega a reutilizarla al
// agregarla, esto deja de encontrar repetidas y no cambia nada.

var (
	pptxHyperlinkRelRe = regexp.MustCompile(`\s*<Relationship Id="([^"]+)" Type="http://schemas\.openxmlformats\.org/officeDocument/2006/relationships/hyperlink" Target="([^"]*)" TargetMode="External"(?:></Relationship>|/>)`)
	// pptxRelAttrRe es cualquier atributo del espacio de relaciones (r:id,
	// r:embed, r:link…) de la parte: no solo el de a:hlinkClick, para que un
	// a:hlinkHover u otro que apunte a una relación fusionada no quede
	// apuntando a una que ya no existe.
	pptxRelAttrRe = regexp.MustCompile(`(\sr:[A-Za-z]+=")([^"]+)(")`)
)

// pptxDedupeHyperlinkRels devuelve data, un .pptx, con una sola relación de
// hipervínculo por destino en cada parte. Si no hay repetidas devuelve data
// tal cual, sin reescribir el paquete.
func pptxDedupeHyperlinkRels(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(f *zip.File) ([]byte, error) {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = rc.Close() }()
		return io.ReadAll(rc)
	}
	rewritten := map[string][]byte{}
	for _, f := range zr.File {
		dir, name := path.Split(f.Name)
		if !strings.HasSuffix(dir, "_rels/") || !strings.HasSuffix(name, ".rels") {
			continue
		}
		part := path.Join(strings.TrimSuffix(dir, "_rels/"), strings.TrimSuffix(name, ".rels"))
		owner, ok := files[part]
		if !ok {
			continue
		}
		rels, err := read(f)
		if err != nil {
			return nil, err
		}
		first := map[string]string{} // destino → la primera relación
		alias := map[string]string{} // relación repetida → la primera
		for _, m := range pptxHyperlinkRelRe.FindAllSubmatch(rels, -1) {
			id, target := string(m[1]), string(m[2])
			if keep, seen := first[target]; seen {
				alias[id] = keep
			} else {
				first[target] = id
			}
		}
		if len(alias) == 0 {
			continue
		}
		rewritten[f.Name] = pptxHyperlinkRelRe.ReplaceAllFunc(rels, func(m []byte) []byte {
			if _, dup := alias[string(pptxHyperlinkRelRe.FindSubmatch(m)[1])]; dup {
				return nil
			}
			return m
		})
		body, err := read(owner)
		if err != nil {
			return nil, err
		}
		rewritten[part] = pptxRelAttrRe.ReplaceAllFunc(body, func(m []byte) []byte {
			sub := pptxRelAttrRe.FindSubmatch(m)
			if keep, dup := alias[string(sub[2])]; dup {
				return append(append(append([]byte{}, sub[1]...), keep...), sub[3]...)
			}
			return m
		})
	}
	if len(rewritten) == 0 {
		return data, nil
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		content, changed := rewritten[f.Name]
		if !changed {
			if err := zw.Copy(f); err != nil {
				return nil, err
			}
			continue
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: f.Method, Modified: f.Modified})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
