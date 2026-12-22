// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Lectura del logo del encabezado, común al PDF y al DOCX: que el archivo
// esté completo y a qué proporción se dibuja de verdad. Va fijo en cada hoja
// y junto al texto, así que uno dañado deja un hueco en todas y uno medido
// mal se encima.

// headerLogoMaxPixels es el tope de píxeles de un logo, el mismo que el de un
// WebP en DOCX: un PNG de pocos KB puede declarar 30000x30000.
const headerLogoMaxPixels = docxWebPMaxPixels

// decodeHeaderLogo decodifica entero un logo de mapa de bits, tras comprobar
// en la cabecera que no pase del tope. Da también su formato ("png",
// "jpeg"...). De uno animado, el primer cuadro.
func decodeHeaderLogo(data []byte) (image.Image, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("cannot read image dimensions (PNG, JPEG, GIF, WebP and SVG are supported): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", fmt.Errorf("image has no pixels (%dx%d)", cfg.Width, cfg.Height)
	}
	if int64(cfg.Width)*int64(cfg.Height) > headerLogoMaxPixels {
		return nil, "", fmt.Errorf("image is too large: %dx%d pixels, the limit is %d megapixels", cfg.Width, cfg.Height, headerLogoMaxPixels/1_000_000)
	}
	var img image.Image
	if isWebP(data) && webpIsAnimated(data) {
		var frame *webpFrame
		if frame, err = webpFirstFrame(data, cfg.Width, cfg.Height); err == nil {
			img, err = frame.decode(0, 0)
		}
	} else {
		img, _, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, "", fmt.Errorf("the image is damaged: %w", err)
	}
	return img, format, nil
}

// imageOrientation es la orientación EXIF (1 a 8) de un JPEG o un PNG; 1 si
// no la declara. Chromium la aplica en esos dos formatos y no en WebP; Word,
// en ninguno.
func imageOrientation(data []byte) int {
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8}):
		for off := 2; off+4 <= len(data) && data[off] == 0xFF; {
			marker, size := data[off+1], int(binary.BigEndian.Uint16(data[off+2:]))
			if marker == 0xDA || size < 2 || off+2+size > len(data) {
				break
			}
			if tiff, ok := bytes.CutPrefix(data[off+4:off+2+size], []byte("Exif\x00\x00")); ok && marker == 0xE1 {
				return tiffOrientation(tiff)
			}
			off += 2 + size
		}
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		for off := 8; off+12 <= len(data); {
			size := int64(binary.BigEndian.Uint32(data[off:]))
			if int64(off)+12+size > int64(len(data)) {
				break
			}
			if string(data[off+4:off+8]) == "eXIf" {
				return tiffOrientation(data[off+8 : off+8+int(size)])
			}
			off += 12 + int(size)
		}
	}
	return 1
}

// tiffOrientation busca la etiqueta Orientation (0x0112) en el primer
// directorio de un bloque EXIF.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if string(tiff[:2]) == "II" {
		order = binary.LittleEndian
	}
	off := int64(order.Uint32(tiff[4:]))
	if off+2 > int64(len(tiff)) {
		return 1
	}
	entries := tiff[off+2:]
	for n := int(order.Uint16(tiff[off:])); n > 0 && len(entries) >= 12; n-- {
		if order.Uint16(entries) == 0x0112 {
			if o := int(order.Uint16(entries[8:])); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}

// orientImage gira o refleja img como pide una orientación EXIF.
func orientImage(img image.Image, orientation int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	if orientation >= 5 {
		out = image.NewNRGBA(image.Rect(0, 0, h, w))
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.Set(dx, dy, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

var (
	svgSizeAttr   = regexp.MustCompile(`\s(?:width|height|viewBox)\s*=\s*(?:"[^"]*"|'[^']*')`)
	svgEntityDecl = regexp.MustCompile(`<!ENTITY\s+([^\s%]+)\s+(?:"([^"]*)"|'([^']*)')\s*>`)
)

// sizedSVG comprueba que el SVG esté completo y devuelve una copia con
// width, height y viewBox explícitos, a su tamaño natural, que también da.
// Un <svg> sin viewBox no se escala con la caja en que se pone, y uno sin
// width o height toma el ancho de la caja entera: los dos salían estirados o
// encima del texto.
func sizedSVG(data []byte) ([]byte, float64, float64, error) {
	w, h, err := svgNaturalSizePx(data)
	if err != nil {
		return nil, 0, 0, err
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	// Illustrator declara sus xmlns como entidades en el DOCTYPE.
	d.Entity = map[string]string{}
	for _, m := range svgEntityDecl.FindAllSubmatch(data, -1) {
		d.Entity[string(m[1])] = string(m[2]) + string(m[3])
	}
	start, end := int64(-1), int64(-1)
	viewBox := ""
	for {
		at := d.InputOffset()
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, 0, fmt.Errorf("the SVG is damaged: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok && start < 0 {
			start, end = at, d.InputOffset()
			for _, a := range se.Attr {
				if vw, _ := svgViewBoxSize(a.Value); a.Name.Local == "viewBox" && vw > 0 {
					viewBox = strings.Join(strings.Fields(strings.ReplaceAll(a.Value, ",", " ")), " ")
				}
			}
		}
	}
	if start < 0 {
		return nil, 0, 0, fmt.Errorf("not an SVG document")
	}
	number := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	if viewBox == "" {
		viewBox = "0 0 " + number(w) + " " + number(h)
	}
	tag := svgSizeAttr.ReplaceAllString(string(data[start:end]), "")
	name := strings.IndexAny(tag, " \t\r\n/>")
	var out bytes.Buffer
	out.Write(data[:start])
	fmt.Fprintf(&out, `%s width="%s" height="%s" viewBox="%s"%s`, tag[:name], number(w), number(h), viewBox, tag[name:])
	out.Write(data[end:])
	return out.Bytes(), w, h, nil
}
