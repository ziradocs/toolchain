// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// Cómo se escribe el valor de una variable que no es texto (issue #560).
//
// `{{nombre}}` se sustituye con fmt "%v" en cada salida (HTML, DOCX, PDF, el
// id de una sección), así que el texto de un valor dependía de su tipo Go. Con
// --filter el documento hace ida y vuelta por JSON y el tipo cambia: un entero
// llega como float64, y "%v" de 1e6 como float64 es "1e+06". Una fecha sin
// comillas llegaba como time.Time sin filtro ("2026-01-01 00:00:00 +0000
// UTC") y como su cadena RFC3339 con filtro.
//
// BuildVariables pasa cada valor por variableText, así que "%v" escribe la
// misma cadena en todos los sitios, con filtro y sin filtro:
//
//   - un número, como lo escribe JSON (y String() de JavaScript): un entero
//     con todos sus dígitos; un decimal en su forma más corta que vuelve al
//     mismo float64, sin exponente entre 1e-6 y 1e21 y con exponente fuera
//     (1e-7, 1e+21);
//   - un booleano, true o false;
//   - una fecha, en la forma que le deja el parser (ver datesAsText en
//     parser/frontmatter.go); un time.Time armado en código, como fecha sola
//     si es medianoche UTC y en RFC3339 si no;
//   - una lista o un mapa, con cada valor escrito así, como hoy los escribe
//     "%v" ([a b], map[a:1 b:2]).
//
// El texto queda igual que antes de este cambio, salvo un decimal que "%v"
// escribía con exponente (1e-05 ahora es 0.00001, un float 1000000.0 ahora es
// 1000000) y una fecha sin comillas.

// variableText es v con cada número, booleano y fecha escrito como texto.
func variableText(v interface{}) interface{} {
	switch x := v.(type) {
	case nil, string:
		return v
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.FormatInt(int64(x), 10)
	case int8:
		return strconv.FormatInt(int64(x), 10)
	case int16:
		return strconv.FormatInt(int64(x), 10)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint:
		return strconv.FormatUint(uint64(x), 10)
	case uint8:
		return strconv.FormatUint(uint64(x), 10)
	case uint16:
		return strconv.FormatUint(uint64(x), 10)
	case uint32:
		return strconv.FormatUint(uint64(x), 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float32:
		return numberText(float64(x), 32)
	case float64:
		return numberText(x, 64)
	case json.Number:
		return variableText(jsonNumbers(x))
	case time.Time:
		if x.Location() == time.UTC && x.Equal(x.Truncate(24*time.Hour)) {
			return x.Format(time.DateOnly)
		}
		return x.Format(time.RFC3339Nano)
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = variableText(e)
		}
		return out
	case map[string]interface{}:
		out := make(map[string]interface{}, len(x))
		for k, e := range x {
			out[k] = variableText(e)
		}
		return out
	case map[interface{}]interface{}:
		out := make(map[interface{}]interface{}, len(x))
		for k, e := range x {
			out[k] = variableText(e)
		}
		return out
	default:
		return v
	}
}

// numberText escribe f como encoding/json, que es Number.prototype.toString
// de JavaScript: la forma más corta que vuelve al mismo valor, con exponente
// solo debajo de 1e-6 o desde 1e21, y el exponente sin ceros a la izquierda.
// -0 es 0, como en JavaScript y como vuelve -0 del JSON (un entero). NaN e
// infinito, que JSON no lleva (un --filter falla con ellos), se quedan como
// los escribe Go: NaN, +Inf, -Inf.
func numberText(f float64, bits int) string {
	if f == 0 {
		return "0"
	}
	format := byte('f')
	if abs := math.Abs(f); abs < 1e-6 || abs >= 1e21 {
		format = 'e'
	}
	b := strconv.AppendFloat(nil, f, format, -1, bits)
	if format == 'e' {
		// 1e-07 → 1e-7, 1e+07 no pasa (el exponente positivo es de 21 o más).
		if n := len(b); n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return string(b)
}

// frontMatterAlias es FrontMatterNode sin UnmarshalJSON, para decodificarlo
// con la reflexión estándar desde FrontMatterNode.UnmarshalJSON.
type frontMatterAlias FrontMatterNode

// UnmarshalJSON decodifica el front matter y vuelve a leer los números de
// variables sin pasar por float64 (issue #560): un entero sale int64 (o
// uint64) con todos sus dígitos y un decimal float64, y -0 sale 0. Con la
// reflexión estándar todos quedaban en float64, y un entero de más de 2^53
// perdía dígitos: el mismo documento escribía otro número después de un
// --filter, también en un filtro Go que lee el AST con json.Unmarshal. Solo
// vuelve a leer cuando hay un float64 entre las variables.
func (fm *FrontMatterNode) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, (*frontMatterAlias)(fm)); err != nil {
		return err
	}
	if !hasFloat(fm.Variables) {
		return nil
	}
	var probe struct {
		Variables map[string]interface{} `json:"variables"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&probe); err != nil {
		return err
	}
	for k, v := range probe.Variables {
		fm.Variables[k] = jsonNumbers(v)
	}
	return nil
}

// hasFloat dice si v tiene un float64 en algún nivel.
func hasFloat(v interface{}) bool {
	switch x := v.(type) {
	case float64:
		return true
	case []interface{}:
		for _, e := range x {
			if hasFloat(e) {
				return true
			}
		}
	case map[string]interface{}:
		for _, e := range x {
			if hasFloat(e) {
				return true
			}
		}
	}
	return false
}

// jsonNumbers es v con cada json.Number como int64, uint64 o float64.
func jsonNumbers(v interface{}) interface{} {
	switch x := v.(type) {
	case json.Number:
		s := string(x)
		if !strings.ContainsAny(s, ".eE") {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return i
			}
			if u, err := strconv.ParseUint(s, 10, 64); err == nil {
				return u
			}
		}
		if f, err := x.Float64(); err == nil {
			if f == 0 {
				return float64(0) // -0 es 0, como lo deja el parser
			}
			return f
		}
		return s
	case []interface{}:
		for i, e := range x {
			x[i] = jsonNumbers(e)
		}
		return x
	case map[string]interface{}:
		for k, e := range x {
			x[k] = jsonNumbers(e)
		}
		return x
	}
	return v
}
