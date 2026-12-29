// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

//go:build !js

package renderer

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-analyze/charts"
	"github.com/go-analyze/charts/chartdraw/drawing"

	"go.ziradocs.com/core/v2/ast"
)

// native_chart_scale.go rasteriza una gráfica nativa a varios px por px de su
// lienzo. go-analyze/charts no sabe hacerlo: su letra, sus márgenes y su
// leyenda miden px fijos, así que pedirle una imagen de 2400 px (lo que hacía
// el DOCX) deja la letra de 16 px en unos 3 puntos sobre la página. Agrandar
// solo la letra tampoco sirve, porque los márgenes y la altura de la leyenda
// no se pueden tocar y todo se encima.
//
// Se le pide el SVG del lienzo chico y se dibuja ese SVG con su propio
// rasterizador (chartdraw/drawing) y una matriz de escala. No es un lector de
// SVG general: solo entiende lo que escribe su vector_renderer.go para las
// gráficas de drawNativeChart (path con M/L/A/Z, circle y text), y ante
// cualquier otra cosa devuelve un error en vez de una gráfica incompleta.

// RenderPNGAtScale dibuja elem en un lienzo de width x height px y devuelve un
// PNG de scale px por px de lienzo, con los colores de tema del fetcher. ok es
// false, sin error, si la gráfica no tiene dibujo nativo (ver
// RenderChartNativePNGWithTheme).
//
// Es un método y no una función del paquete para que doclang pueda pedirlo por
// interfaz: ese módulo compila también contra el core publicado.
func (f *NativeChartFetcher) RenderPNGAtScale(elem *ast.ChartElement, width, height int, scale float64) (data []byte, ok bool, err error) {
	if width <= 0 || height <= 0 || !(scale > 0) || math.IsInf(scale, 0) {
		return nil, false, fmt.Errorf("native chart render failed: invalid size %dx%d at scale %g", width, height, scale)
	}
	categoricalColors, themeColors := f.colors()
	return drawNativeChartScaled(elem, width, height, scale, categoricalColors, themeColors)
}

// drawNativeChartScaled dibuja elem a scale px por px de un lienzo de width x
// height. Si las barras no caben en ese lienzo, el dibujo se hace en uno más
// grande (ver nativeCanvasTimes) y se reduce: la imagen mide lo mismo.
func drawNativeChartScaled(elem *ast.ChartElement, width, height int, scale float64, categoricalColors []string, themeColors ChartThemeColors) (data []byte, ok bool, err error) {
	times := nativeCanvasTimes(elem, width)
	canvasWidth, canvasHeight := int(math.Round(float64(width)*times)), int(math.Ceil(float64(height)*times))+1
	if times == 1 {
		canvasHeight = height
	}
	svg, ok, err := drawNativeChart(elem, canvasWidth, canvasHeight, charts.ChartOutputSVG, categoricalColors, themeColors)
	if !ok || err != nil {
		return nil, ok, err
	}
	data, err = rasterizeChartSVG(svg, int(math.Round(float64(width)*scale)), int(math.Round(float64(height)*scale)), scale*float64(width)/float64(canvasWidth), max(math.Round(scale), 1))
	if err != nil {
		return nil, true, fmt.Errorf("native chart render failed: %w", err)
	}
	return data, true, nil
}

// rasterizeChartSVG dibuja un SVG de go-analyze/charts en una imagen de width x
// height px, a scale px por unidad. minBar es el ancho mínimo de una barra, en px
// de la imagen.
func rasterizeChartSVG(svg []byte, width, height int, scale, minBar float64) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	gc := drawing.NewRasterGraphicContext(img)
	gc.Scale(scale, scale)

	dec := xml.NewDecoder(bytes.NewReader(svg))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("chart SVG: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local == "svg" {
			continue
		}
		attrs := make(map[string]string, len(start.Attr))
		for _, a := range start.Attr {
			attrs[a.Name.Local] = a.Value
		}
		switch start.Name.Local {
		case "path":
			err = drawChartSVGPath(gc, attrs, scale, minBar)
		case "circle":
			err = drawChartSVGCircle(gc, attrs)
		case "text":
			var text string
			if err = dec.DecodeElement(&text, &start); err == nil {
				err = drawChartSVGText(gc, attrs, text)
			}
		default:
			err = errors.New("unexpected element")
		}
		if err != nil {
			return nil, fmt.Errorf("chart SVG: <%s>: %w", start.Name.Local, err)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// chartSVGStyle son las propiedades de un atributo style.
func chartSVGStyle(attrs map[string]string) map[string]string {
	style := make(map[string]string)
	for _, decl := range strings.Split(attrs["style"], ";") {
		if key, value, ok := strings.Cut(decl, ":"); ok {
			style[key] = value
		}
	}
	return style
}

// chartSVGNumbers convierte los campos de s, separados por espacios.
func chartSVGNumbers(s string) ([]float64, error) {
	fields := strings.Fields(s)
	out := make([]float64, len(fields))
	for i, field := range fields {
		v, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid number %q", field)
		}
		out[i] = v
	}
	return out, nil
}

// chartSVGAttrNumbers son los valores numéricos de los atributos names.
func chartSVGAttrNumbers(attrs map[string]string, names ...string) ([]float64, error) {
	out := make([]float64, len(names))
	for i, name := range names {
		v, err := strconv.ParseFloat(attrs[name], 64)
		if err != nil {
			return nil, fmt.Errorf("invalid %s %q", name, attrs[name])
		}
		out[i] = v
	}
	return out, nil
}

// paintChartSVG pinta el trazo pendiente de gc con el relleno y el contorno de
// attrs.
func paintChartSVG(gc *drawing.RasterGraphicContext, attrs map[string]string) error {
	style := chartSVGStyle(attrs)
	fill, stroke := style["fill"], style["stroke"]
	hasFill := fill != "" && fill != "none"
	hasStroke := stroke != "" && stroke != "none"

	if hasFill {
		gc.SetFillColor(charts.ParseColor(fill))
	}
	if hasStroke {
		width, err := strconv.ParseFloat(style["stroke-width"], 64)
		if err != nil {
			return fmt.Errorf("invalid stroke-width %q", style["stroke-width"])
		}
		if attrs["stroke-dasharray"] != "" {
			return errors.New("unexpected stroke-dasharray")
		}
		gc.SetStrokeColor(charts.ParseColor(stroke))
		gc.SetLineWidth(width)
	}
	switch {
	case hasFill && hasStroke:
		gc.FillStroke()
	case hasFill:
		gc.Fill()
	case hasStroke:
		gc.Stroke()
	default:
		gc.BeginPath()
	}
	return nil
}

// chartSVGRect es el atributo d de una barra o del fondo.
var chartSVGRect = regexp.MustCompile(`^M (\S+) (\S+)\nL (\S+) (\S+)\nL (\S+) (\S+)\nL (\S+) (\S+)\nL (\S+) (\S+)\s*$`)

// snapChartBar acomoda en px completos de la imagen una barra de menos de tres
// veces minBar, para que no salga pálida ni desaparezca, y con el mismo ancho para
// todas. La librería da un ancho de cero o negativo a las que no caben. ok es
// false si la barra es más ancha.
func snapChartBar(x0, x1, scale, minBar float64) (left, right float64, ok bool) {
	px := math.Abs(x1-x0) * scale
	if px >= 3*minBar {
		return 0, 0, false
	}
	left = math.Round(min(x0, x1) * scale)
	return left / scale, (left + max(math.Round(px), minBar)) / scale, true
}

// drawChartSVGPath dibuja un <path>: un comando por línea en su atributo d.
func drawChartSVGPath(gc *drawing.RasterGraphicContext, attrs map[string]string, scale, minBar float64) error {
	gc.BeginPath()
	if bar := chartSVGRect.FindStringSubmatch(attrs["d"]); bar != nil && chartSVGStyle(attrs)["stroke"] == "none" {
		n, err := chartSVGNumbers(strings.Join(bar[1:], " "))
		if err != nil {
			return err
		}
		// n: x0 y0, x1 y1, x2 y2, x3 y3, x4 y4
		if n[0] == n[6] && n[0] == n[8] && n[2] == n[4] && n[1] == n[3] && n[1] == n[9] && n[5] == n[7] {
			if left, right, ok := snapChartBar(n[0], n[2], scale, minBar); ok {
				gc.MoveTo(left, n[1])
				gc.LineTo(right, n[1])
				gc.LineTo(right, n[5])
				gc.LineTo(left, n[5])
				gc.Close()
				return paintChartSVG(gc, attrs)
			}
		}
	}
	for _, cmd := range strings.Split(attrs["d"], "\n") {
		if cmd == "" {
			continue
		}
		n, err := chartSVGNumbers(cmd[1:])
		if err != nil {
			return err
		}
		switch op := cmd[0]; {
		case op == 'M' && len(n) == 2:
			gc.MoveTo(n[0], n[1])
		case op == 'L' && len(n) == 2:
			gc.LineTo(n[0], n[1])
		case op == 'A' && len(n) == 7 && n[2] == 0 && n[0] > 0 && n[0] == n[1]:
			x, y := gc.LastPoint()
			chartSVGArc(gc, x, y, n[0], n[3] != 0, n[4] != 0, n[5], n[6])
		case op == 'Z' && len(n) == 0:
			gc.Close()
		default:
			return fmt.Errorf("unexpected path command %q", cmd)
		}
	}
	return paintChartSVG(gc, attrs)
}

// chartSVGArc agrega el arco de circunferencia de radio r que va del punto
// actual (x0, y0) a (x1, y1). El SVG no trae el centro: se despeja de los
// extremos, como en el apéndice B.2.4 de la especificación.
func chartSVGArc(gc *drawing.RasterGraphicContext, x0, y0, r float64, large, sweep bool, x1, y1 float64) {
	dx, dy := (x1-x0)/2, (y1-y0)/2
	half := math.Hypot(dx, dy)
	if half == 0 {
		return
	}
	// Los extremos vienen redondeados a centésimas: media cuerda puede pasar
	// por eso del radio.
	h := math.Sqrt(math.Max(r*r-half*half, 0))
	if large == sweep {
		h = -h
	}
	cx := (x0+x1)/2 - h*dy/half
	cy := (y0+y1)/2 + h*dx/half

	from := math.Atan2(y0-cy, x0-cx)
	delta := math.Atan2(y1-cy, x1-cx) - from
	if sweep && delta < 0 {
		delta += 2 * math.Pi
	} else if !sweep && delta > 0 {
		delta -= 2 * math.Pi
	}
	gc.ArcTo(cx, cy, r, r, from, delta)
}

// drawChartSVGCircle dibuja un <circle>.
func drawChartSVGCircle(gc *drawing.RasterGraphicContext, attrs map[string]string) error {
	n, err := chartSVGAttrNumbers(attrs, "cx", "cy", "r")
	if err != nil {
		return err
	}
	gc.BeginPath()
	gc.MoveTo(n[0]+n[2], n[1])
	gc.ArcTo(n[0], n[1], n[2], n[2], 0, 2*math.Pi)
	return paintChartSVG(gc, attrs)
}

// drawChartSVGText dibuja un <text> con la letra por defecto de
// go-analyze/charts, la única que usa drawNativeChart.
func drawChartSVGText(gc *drawing.RasterGraphicContext, attrs map[string]string, text string) error {
	n, err := chartSVGAttrNumbers(attrs, "x", "y")
	if err != nil {
		return err
	}
	style := chartSVGStyle(attrs)
	size, err := strconv.ParseFloat(strings.TrimSuffix(style["font-size"], "px"), 64)
	if err != nil {
		return fmt.Errorf("invalid font-size %q", style["font-size"])
	}

	x, y := n[0], n[1]
	if transform := attrs["transform"]; transform != "" {
		args, ok := strings.CutPrefix(transform, "rotate(")
		rotate, err := chartSVGNumbers(strings.ReplaceAll(strings.TrimSuffix(args, ")"), ",", " "))
		if !ok || err != nil || len(rotate) != 3 {
			return fmt.Errorf("unexpected transform %q", transform)
		}
		matrix := gc.GetMatrixTransform()
		defer gc.SetMatrixTransform(matrix)
		gc.Translate(rotate[1], rotate[2])
		gc.Rotate(rotate[0] * math.Pi / 180)
		x, y = x-rotate[1], y-rotate[2]
	}
	gc.BeginPath()
	gc.SetFont(charts.GetDefaultFont())
	gc.SetFontSize(size * 72 / gc.GetDPI())
	if _, err := gc.CreateStringPath(text, x, y); err != nil {
		return err
	}
	return paintChartSVG(gc, attrs)
}
