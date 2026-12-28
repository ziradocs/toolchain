// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package generator

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/doclang/v2/themes/document"
)

// Ancho fijo condicional en las tablas y ancho fijo siempre en las cajas
// (docx_table_layout.go). Las tablas son las de los documentos con que se
// probó en Word para Mac: superficies, informe, tablas y avisos-url.

const docxFixedLayout = `<w:tblLayout w:type="fixed"></w:tblLayout>`

// docxTableInfo es lo que se revisa de una tabla de document.xml, sin sus
// tablas anidadas.
type docxTableInfo struct {
	fixed   bool
	tblW    int
	grid    []int
	rowSums []int // la suma de w:tcW de cada fila
	nested  []string
	xml     string
}

// docxTableOwn separa una tabla (de docxTopTables) en su propio XML, sin
// las tablas anidadas, y las tablas anidadas directas.
func docxTableOwn(tbl string) (own string, nested []string) {
	var b strings.Builder
	depth, last, start := 0, 0, 0
	for _, m := range regexp.MustCompile(`<w:tbl>|</w:tbl>`).FindAllStringIndex(tbl, -1) {
		if tbl[m[0]+1] != '/' {
			if depth == 1 {
				b.WriteString(tbl[last:m[0]])
				start = m[0]
			}
			depth++
			continue
		}
		depth--
		if depth == 1 {
			nested = append(nested, tbl[start:m[1]])
			last = m[1]
		}
	}
	b.WriteString(tbl[last:])
	return b.String(), nested
}

var (
	docxTblWPattern    = regexp.MustCompile(`<w:tblW w:type="dxa" w:w="(\d+)">`)
	docxGridColPattern = regexp.MustCompile(`<w:gridCol w:w="(\d+)">`)
	docxTcWPattern     = regexp.MustCompile(`<w:tcW w:type="dxa" w:w="(\d+)">`)
	docxRowPattern     = regexp.MustCompile(`(?s)<w:tr>.*?</w:tr>`)
)

func docxInts(re *regexp.Regexp, s string) []int {
	var out []int
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.Atoi(m[1])
		out = append(out, n)
	}
	return out
}

func docxReadTable(tbl string) docxTableInfo {
	own, nested := docxTableOwn(tbl)
	info := docxTableInfo{fixed: strings.Contains(own, docxFixedLayout), grid: docxInts(docxGridColPattern, own), nested: nested, xml: own}
	if w := docxInts(docxTblWPattern, own); len(w) > 0 {
		info.tblW = w[0]
	}
	for _, row := range docxRowPattern.FindAllString(own, -1) {
		info.rowSums = append(info.rowSums, sumInts(docxInts(docxTcWPattern, row)))
	}
	return info
}

// docxDataTables son las tablas de datos de doc (no las cajas), en orden,
// con las que van dentro de una caja.
func docxDataTables(doc string) []docxTableInfo {
	var out []docxTableInfo
	var walk func(tbl string)
	walk = func(tbl string) {
		info := docxReadTable(tbl)
		if !docxBoxPattern.MatchString(tbl) {
			out = append(out, info)
		}
		for _, n := range info.nested {
			walk(n)
		}
	}
	for _, tbl := range docxTopTables(doc) {
		walk(tbl)
	}
	return out
}

// docxCheckFixedSums revisa el criterio de una tabla fija: la suma de
// gridCol y la de w:tcW de cada fila son el ancho disponible, y w:tblW
// coincide.
func docxCheckFixedSums(t *testing.T, name string, info docxTableInfo, available int) {
	t.Helper()
	if !info.fixed {
		return
	}
	if info.tblW != available {
		t.Errorf("%s: tblW = %d, want the available width %d", name, info.tblW, available)
	}
	if got := sumInts(info.grid); got != available {
		t.Errorf("%s: gridCol sum = %d, want %d (%v)", name, got, available, info.grid)
	}
	for i, s := range info.rowSums {
		if s != available {
			t.Errorf("%s: row %d tcW sum = %d, want %d", name, i, s, available)
		}
	}
}

// docxOldGeometryOpts genera con el tema name en la página donde se
// midieron en Word los anchos que estas pruebas esperan: A4 con márgenes de
// una pulgada y el cuerpo dibujado a 12pt (el de 11pt salía a 12pt en Word
// para Mac; ver docxRenderedHalfPoints). Desde que el DOCX toma los márgenes
// y el tamaño de letra del tema, professional tiene una caja más ancha
// (márgenes de 20mm y 22mm) y la letra a 10.5pt; aquí se fijan los de antes
// para que las pruebas sigan cuidando el reparto de columnas, no la página.
func docxOldGeometryOpts(name string) GeneratorOptions {
	vars := map[string]string{}
	for k, v := range document.GetTheme(name).Variables {
		vars[k] = v
	}
	vars["--doclang-print-page-margin"] = "1in"
	vars["--doclang-print-padding"] = "0"
	vars["--doclang-print-font-size"] = "12pt"
	return GeneratorOptions{Theme: name, ThemeVariables: vars}
}

// El ancho de la caja de texto de los documentos de prueba (A4 con márgenes
// de una pulgada) y el de una tabla dentro de una caja.
const (
	docxTestTextWidth  = 9026
	docxTestInBoxWidth = docxTestTextWidth - 2*(docxBoxCellMargin+docxBoxPadH)
)

// Criterio 1. La tabla ancha de superficies cabe en Word con autoajuste sin
// partir palabras (Word usó unos 2270, 2438, 2812 y 1506 twips); con ancho
// fijo y el reparto de antes partía "Telecomunicacion/es", "Pendient/e" y
// "Autoriza/do". Se queda en autoajuste. La
// misma tabla con una palabra que no cabe en ninguna columna sí pasa a fijo.
func TestDOCXTableLayout_SuperficiesWideTableStaysAuto(t *testing.T) {
	wide := "| Responsabilidad | Administración | Internacionalización | Estatus |\n" +
		"|:----------------|:---------------|:---------------------|:--------|\n" +
		"| Contabilidad | Departamento de Administración y Finanzas | Pendiente de internacionalización | Pendiente |\n" +
		"| Infraestructura | Subdirección de Telecomunicaciones | Configuración regional | Autorizado |\n"
	overflow := strings.Replace(wide, "Telecomunicaciones", "Telecomunicacionesinternacionalesdelsuresteydelnoroeste", 1)
	doc, _ := generateDocxFromSource(t, "# Tablas\n\n"+wide+"\n"+overflow, docxOldGeometryOpts("professional"))
	tables := docxDataTables(doc)
	if len(tables) != 2 {
		t.Fatalf("want 2 tables, got %d", len(tables))
	}
	if tables[0].fixed {
		t.Errorf("the superficies table went fixed; it fits in Word with autofit")
	}
	// Los anchos de autoajuste son una pista que Word recalcula. Cambiaron
	// cuando el ancho mínimo de cada columna se empezó a medir al tamaño con
	// que Word dibuja el cuerpo (antes se medía a 11 pt y Word dibujaba
	// 12 pt; ver docxRenderedHalfPoints), y otra vez con wholeWordWidths:
	// "Pendiente" no cabía en 1296 y LibreOffice la partía. Antes: [2391 2256
	// 3069 1310] y [2393 2256 3081 1296].
	if want := []int{2381, 2502, 2501, 1642}; !slicesEqual(tables[0].grid, want) {
		t.Errorf("superficies widths = %v, want %v", tables[0].grid, want)
	}
	if !tables[1].fixed {
		t.Errorf("a table whose longest words cannot fit stayed in autofit")
	}
	docxCheckFixedSums(t, "overflowing table", tables[1], docxTestTextWidth)
}

func slicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// docxInformeTables son las tres tablas del informe de prueba, que salen
// bien en Word con autoajuste.
const docxInformeTables = `| Región | Ventas (MXN) | Crecimiento | Estatus |
|:-------|-------------:|:-----------:|:--------|
| Norte | 1,250,000 | 12% | En meta |
| Centro | 2,480,000 | 8% | En meta |
| Sur | 730,000 | -3% | Por debajo |
| Occidente | 1,100,000 | 5% | En meta |

| Folio | Operación | Área | Monto (MXN) | Estatus |
|:------|:----------|:-----|------------:|:--------|
| OP-100 | Conciliación bancaria de noviembre | Finanzas | 48,200 | Cerrada |
| OP-101 | Inventario físico del almacén sur | Logística | 12,750 | En curso |
| OP-102 | Renovación de pólizas de flotilla | Administración | 86,400 | Cerrada |
| OP-103 | Migración del tablero de ventas | Sistemas | 23,100 | En curso |
| OP-104 | Auditoría interna de compras | Contraloría | 15,900 | Pendiente |
| OP-105 | Capacitación de supervisores | Recursos Humanos | 9,800 | Cerrada |
| OP-106 | Mantenimiento de montacargas | Logística | 31,250 | Cerrada |
| OP-107 | Actualización de lista de precios | Comercial | 4,300 | Cerrada |
| OP-108 | Cierre fiscal preliminar | Finanzas | 67,000 | En curso |
| OP-109 | Depuración de cartera vencida | Cobranza | 120,500 | En curso |
| OP-110 | Rediseño de rutas de reparto | Logística | 18,900 | Pendiente |
| OP-111 | Respaldo de servidores | Sistemas | 7,600 | Cerrada |
| OP-112 | Revisión de contratos de proveedores | Jurídico | 22,400 | En curso |
| OP-113 | Encuesta de clima laboral | Recursos Humanos | 5,200 | Cerrada |
| OP-114 | Inventario de activos fijos | Contraloría | 14,300 | Pendiente |
| OP-115 | Campaña de fin de año | Comercial | 95,000 | En curso |
| OP-116 | Homologación de catálogos | Sistemas | 11,800 | Cerrada |
| OP-117 | Plan de vacaciones escalonadas | Recursos Humanos | 3,100 | Cerrada |
| OP-118 | Negociación de fletes | Logística | 44,700 | En curso |
| OP-119 | Provisión de aguinaldos | Finanzas | 310,000 | Cerrada |
| OP-120 | Revisión de límites de crédito | Cobranza | 8,900 | Pendiente |
| OP-121 | Certificación de básculas | Logística | 6,400 | Cerrada |
| OP-122 | Actualización de políticas de viáticos | Administración | 2,700 | En curso |
| OP-123 | Inventario de refacciones | Logística | 27,300 | Pendiente |
| OP-124 | Conciliación de anticipos | Finanzas | 39,800 | En curso |
| OP-125 | Pruebas del plan de continuidad | Sistemas | 16,200 | Pendiente |

| Proveedor | Acuerdo | Condiciones | Vigencia |
|:----------|:--------|:------------|:---------|
| Transportes del Bajío | Tarifa fija por ruta durante el primer semestre, con revisión si el diésel sube más de 8% | Pago a 30 días, penalización de 2% por entrega tardía y seguro de carga a cargo del proveedor | Junio de 2027 |
| Empaques Monterrey | Descuento de 5% por volumen a partir de 10,000 cajas al mes | Entrega semanal en el almacén central | Diciembre de 2027 |
| Servicios Integrales GDL | Mantenimiento preventivo de montacargas cada 250 horas de uso | Refacciones a precio de lista, mano de obra incluida | Marzo de 2027 |`

// Criterio 2. Las tres tablas del informe se quedan en autoajuste, con las
// pistas de ancho de abajo. Su aviso sí lleva ancho fijo.
func TestDOCXTableLayout_InformeTablesUnchanged(t *testing.T) {
	src := "# Informe\n\n::: info\nLas cifras son preliminares y pueden cambiar con el cierre contable del 15 de enero.\n:::\n\n" + docxInformeTables + "\n"
	doc, _ := generateDocxFromSource(t, src, docxOldGeometryOpts("professional"))
	tables := docxDataTables(doc)
	// Las pistas de autoajuste de las tablas 2 y 3 cambiaron con la medida
	// al tamaño del cuerpo (ver SuperficiesWideTableStaysAuto); antes
	// [1178 3072 2085 1222 1469] y [1906 2825 2825 1470].
	want := [][]int{{2005, 2507, 2340, 2174}, {1253, 2660, 2242, 1301, 1570}, {1881, 2787, 2787, 1571}}
	if len(tables) != len(want) {
		t.Fatalf("want %d tables, got %d", len(want), len(tables))
	}
	for i, info := range tables {
		if info.fixed {
			t.Errorf("informe table %d went fixed", i+1)
		}
		if !slicesEqual(info.grid, want[i]) {
			t.Errorf("informe table %d widths = %v, want %v", i+1, info.grid, want[i])
		}
	}
	boxes := docxBoxes(doc)
	if len(boxes) != 1 || !strings.Contains(boxes[0].xml, docxFixedLayout) {
		t.Errorf("the callout box is not fixed")
	}
}

// docxTablasSource es el documento "tablas" (doc 20 de la ronda de Word).
const docxTablasSource = "# Tablas\n\n" +
	"| a | b | c | d | e | f | g | h | i | j | k | l |\n|---|---|---|---|---|---|---|---|---|---|---|---|\n" +
	"| 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8 | 9 | 10 | 11 | 12 |\n" +
	"| Supercalifragilisticoespialidosoextraordinariamente | x | Anticonstitucionalisimamente | y | Electroencefalografistas | z | w | v | u | t | s | r |\n\n" +
	"| Palabra |  Otra |\n|---|---|\n" +
	"| unapalabraextremadamentelargaquenocabeenningunacolumnadeningunahojaimpresaporquemidemasdeloquemideunahojacompleta_unapalabraextremadamentelargaquenocabeenningunacolumnadeningunahojaimpresa | b |\n\n" +
	"| Vacía | | Otra |\n|---|---|---|\n| | | |\n\n" +
	"| Link | Code |\n|:--|--:|\n" +
	"| [https://ejemplo.com/una/ruta/muy/larga/que/no/se/parte/facilmente](https://ejemplo.com/una/ruta/muy/larga) | `una_funcion_con_nombre_larguisimo_que_no_se_parte()` |\n\n" +
	"::: info\n" +
	"| Dentro | De | Un | Aviso | Con | Varias | Columnas | Largas |\n|---|---|---|---|---|---|---|---|\n" +
	"| Anticonstitucionalisimamente | Electroencefalografistas | Otorrinolaringologo | Esternocleidomastoideo | x | y | z | w |\n" +
	":::\n"

// Criterio 3. En "tablas", las de 12 columnas, Palabra/Otra y Link/Code
// pasan a fijo, Vacía/Otra no cambia, y la tabla dentro del aviso
// Información pasa a fijo (con su caja).
func TestDOCXTableLayout_TablasDocument(t *testing.T) {
	doc, _ := generateDocxFromSource(t, docxTablasSource, docxOldGeometryOpts("professional"))
	tables := docxDataTables(doc)
	if len(tables) != 5 {
		t.Fatalf("want 5 tables, got %d", len(tables))
	}
	for i, name := range []string{"12 columns", "Palabra/Otra", "", "Link/Code", "inside the callout"} {
		if name == "" {
			continue
		}
		if !tables[i].fixed {
			t.Errorf("%s: want fixed layout", name)
		}
	}
	// Las columnas de las tres palabras largas no se parten de a tres
	// letras: cada una deja al menos seis minúsculas por renglón (unos 0.55
	// em a 12 pt, 132 twips, cada una, más el relleno de la celda).
	for _, j := range []int{0, 2, 4} {
		if j < len(tables[0].grid) && tables[0].grid[j] < docxCellPaddingTwips+6*132 {
			t.Errorf("12 columns: column %d is %d twips, under six letters per line (%v)", j, tables[0].grid[j], tables[0].grid)
		}
	}
	if tables[2].fixed {
		t.Errorf("Vacía/Otra went fixed")
	}
	if want := []int{3438, 2578, 3010}; !slicesEqual(tables[2].grid, want) {
		t.Errorf("Vacía/Otra widths = %v, want the old %v", tables[2].grid, want)
	}
	boxes := docxBoxes(doc)
	if len(boxes) != 1 || !strings.Contains(boxes[0].xml, docxFixedLayout) {
		t.Errorf("the Información box is not fixed")
	}
}

// docxAvisosURLSource es el documento "avisos-url" (doc 24 de la ronda de
// Word), sin el párrafo de relleno.
const docxAvisosURLSource = "# Avisos con una URL larga\n\n" +
	"::: info Liga larga como texto\nLa documentación está en https://docs.ejemplo.com/plataforma/v2/referencia/api/autenticacion/tokens-de-acceso-de-larga-duracion/rotacion-y-revocacion y hay que leerla completa.\n:::\n\n" +
	"::: warning\nSin título, con liga: [https://docs.ejemplo.com/plataforma/v2/guias/migracion/de-la-version-1-a-la-version-2/pasos-previos-y-verificacion-del-ambiente](https://docs.ejemplo.com/a).\n:::\n\n" +
	"::: tip Identificador largo\nUsa `ZIRAFLOW_DOCUMENT_EXPORT_QUEUE_MAX_CONCURRENT_RENDER_WORKERS_PER_ORGANIZATION_OVERRIDE` solo en pruebas.\n:::\n\n" +
	"> Cita con liga: https://docs.ejemplo.com/plataforma/v2/referencia/api/documentos/exportacion/formatos-soportados-y-limites-por-plan-de-suscripcion\n\n" +
	"# Aviso con una tabla adentro\n\n" +
	"::: info Tabla dentro de un aviso\n| Variable | Valor por omisión | Descripción |\n|---|---|---|\n" +
	"| `EXPORT_QUEUE_MAX_CONCURRENT_RENDER_WORKERS` | 4 | Trabajadores de exportación por organización |\n" +
	"| `PRESENTATION_LAYOUT_CONTRACT_FINGERPRINT_OVERRIDE` | vacío | Huella del contrato de layout |\n:::\n\n" +
	"# Tabla de referencia de una API\n\n" +
	"| Método | Ruta | Descripción |\n|---|---|---|\n" +
	"| GET | `/api/v2/organizaciones/{organizacionId}/presentaciones/{presentacionId}/versiones` | Lista las versiones publicadas de una presentación |\n" +
	"| POST | `/api/v2/organizaciones/{organizacionId}/documentos/{documentoId}/exportaciones/pdf` | Encola una exportación a PDF |\n" +
	"| DELETE | `/api/v2/organizaciones/{organizacionId}/integraciones/{integracionId}/credenciales` | Revoca las credenciales de una integración |\n\n" +
	"# Tabla normal\n\n" +
	"| Folio | Operación | Área | Monto (MXN) | Estatus |\n|---|---|---|--:|---|\n" +
	"| OP-101 | Conciliación bancaria de noviembre con un texto largo | Administración | 48,200 | Pendiente |\n" +
	"| OP-102 | Pago a proveedores del trimestre | Tesorería | 1,250,000 | Autorizado |\n" +
	"| OP-103 | Revisión de contratos de arrendamiento | Jurídico | 73,500 | En revisión |\n\n" +
	"# Tabla con ligas\n\n" +
	"| Recurso | Liga |\n|---|---|\n" +
	"| Guía de migración | https://docs.ejemplo.com/plataforma/v2/guias/migracion/de-la-version-1-a-la-version-2/pasos-previos |\n" +
	"| Referencia de la API | https://docs.ejemplo.com/plataforma/v2/referencia/api/autenticacion/tokens-de-acceso-de-larga-duracion |\n"

// Lo que miden en Word "Método" en negrita y "DELETE" (pdftotext -bbox del
// PDF que exportó Word de avisos-url, a 12 pt) y el relleno de una celda: en
// el PDF de Word el texto empieza 175 twips dentro del borde de su columna;
// el lado derecho no se pudo medir y se supone igual.
const (
	docxWordMetodoBold = 894
	docxWordDELETE     = 771
	docxWordCellPad    = 2 * 175
)

// Criterio 4. En avisos-url la tabla de la API y la de ligas pasan a fijo,
// la columna Método tiene ancho para "Método" en negrita y "DELETE" enteros,
// la tabla normal no cambia y todas las cajas van con ancho fijo.
func TestDOCXTableLayout_AvisosURLDocument(t *testing.T) {
	doc, _ := generateDocxFromSource(t, docxAvisosURLSource, docxOldGeometryOpts("professional"))
	tables := docxDataTables(doc)
	if len(tables) != 4 {
		t.Fatalf("want 4 tables, got %d", len(tables))
	}
	api, normal, links := tables[1], tables[2], tables[3]
	if !api.fixed {
		t.Errorf("API table: want fixed layout")
	}
	if need := max(docxWordMetodoBold, docxWordDELETE) + docxWordCellPad; len(api.grid) != 3 || api.grid[0] < need {
		t.Errorf("API table: Método column %v, want at least %d twips", api.grid, need)
	}
	if !links.fixed {
		t.Errorf("links table: want fixed layout")
	}
	if normal.fixed {
		t.Errorf("Tabla normal went fixed")
	}
	// Pista de autoajuste medida al tamaño del cuerpo; antes
	// [1178 2702 2085 1469 1592].
	if want := []int{1253, 2257, 2242, 1570, 1704}; !slicesEqual(normal.grid, want) {
		t.Errorf("Tabla normal widths = %v, want %v", normal.grid, want)
	}
	boxes := docxBoxes(doc)
	if len(boxes) != 5 {
		t.Fatalf("want 5 boxes (4 callouts and a quote), got %d", len(boxes))
	}
	for i, b := range boxes {
		if !strings.Contains(b.xml[:strings.Index(b.xml, "</w:tblPr>")], docxFixedLayout) {
			t.Errorf("box %d is not fixed", i+1)
		}
	}
}

// Criterio 5. En toda tabla fija, la suma de gridCol y la de w:tcW de cada
// fila son el ancho disponible, y w:tblW coincide; también en la tabla dentro
// de un aviso.
func TestDOCXTableLayout_FixedTablesSumToAvailable(t *testing.T) {
	fixed := 0
	for _, src := range []string{docxTablasSource, docxAvisosURLSource} {
		doc, _ := generateDocxFromSource(t, src, docxOldGeometryOpts("professional"))
		for _, top := range docxTopTables(doc) {
			info := docxReadTable(top)
			if docxBoxPattern.MatchString(top) {
				docxCheckFixedSums(t, "box", info, docxTestTextWidth)
				for _, n := range info.nested {
					inner := docxReadTable(n)
					if inner.fixed {
						fixed++
					}
					docxCheckFixedSums(t, "table in a box", inner, docxTestInBoxWidth)
				}
				continue
			}
			if info.fixed {
				fixed++
			}
			docxCheckFixedSums(t, "table", info, docxTestTextWidth)
		}
	}
	if fixed != 6 {
		t.Errorf("want 6 fixed data tables in tablas and avisos-url, got %d", fixed)
	}
}

// El estimador contra lo que midió Word para Mac en la tabla ancha de
// superficies (Segoe UI, 12 pt; anchos en twips sin el relleno de la celda)
// y en avisos-url ("Método" y "DELETE"). El error aceptado es 1.5 % por
// palabra; hoy el mayor es 0.97 % ("Telecomunicaciones", por el kerning).
func TestDOCXTextMeter_Calibration(t *testing.T) {
	const maxErr = 0.015
	// Los anchos se midieron en el PDF de Word con el cuerpo dibujado a
	// 12 pt (entonces el de 11 pt salía a 12 pt; ver docxRenderedHalfPoints):
	// el medidor se arma a 12 pt.
	style := GetStyleForTheme("professional", newTestLogger())
	style.FontSizeBase = "24"
	g := &DOCXGenerator{style: style}
	m := g.docxTableMeter()
	if m.bodyEm != 240 {
		t.Fatalf("body em = %v twips, want 240", m.bodyEm)
	}
	for _, c := range []struct {
		word string
		bold bool
		real float64
	}{
		{"Responsabilidad", true, 1841}, {"Administración", true, 1717}, {"Internacionalización", true, 2274},
		{"Estatus", true, 800}, {"Contabilidad", false, 1349}, {"Departamento", false, 1534},
		{"Administración", false, 1589}, {"Finanzas", false, 901}, {"Pendiente", false, 1054},
		{"internacionalización", false, 2102}, {"Infraestructura", false, 1541}, {"Subdirección", false, 1369},
		{"Telecomunicaciones", false, 2106}, {"Configuración", false, 1486}, {"regional", false, 865},
		{"Autorizado", false, 1166}, {"Método", true, docxWordMetodoBold}, {"DELETE", false, docxWordDELETE},
	} {
		rs := docxCellRunes(c.word)
		if c.bold {
			rs = docxHeaderRunes(c.word)
		}
		got := m.whole(rs)
		if e := math.Abs(got-c.real) / c.real; e > maxErr {
			t.Errorf("%q (bold %v): estimate %.0f, Word %.0f, error %.2f %%", c.word, c.bold, got, c.real, e*100)
		}
	}
	// El código en línea va en Consolas a 10 pt: 5.5 pt (110 twips) por
	// carácter en el PDF de Word.
	if got := m.whole(docxCellRunes("`EXPORT_QUEUE`")); math.Abs(got-12*110) > 0.01 {
		t.Errorf("inline code: %.1f twips, want %d", got, 12*110)
	}
}

// docxCellRunes lee el estilo de lo que se ve en una celda: negrita, código
// y el texto de un vínculo sin su destino.
func TestDOCXCellRunes_Styles(t *testing.T) {
	var got strings.Builder
	for _, sr := range docxCellRunes("**Alta** `a_b` [liga](https://x.y/z) <https://e.mx> a\\*b") {
		switch sr.kind {
		case docxTextBold:
			got.WriteString(strings.ToUpper(string(sr.r)))
		case docxTextCode:
			got.WriteString("{" + string(sr.r) + "}")
		default:
			got.WriteRune(sr.r)
		}
	}
	if want := "ALTA {a}{_}{b} liga https://e.mx a*b"; got.String() != want {
		t.Errorf("docxCellRunes = %q, want %q", got.String(), want)
	}
	// Una imagen no cuenta su texto alternativo; el guion bajo de una
	// cursiva no es texto, el de un identificador sí.
	got.Reset()
	for _, sr := range docxCellRunes("![texto alternativo muy largo](a.png) _dato_ mi_variable") {
		got.WriteRune(sr.r)
	}
	if want := "  dato mi_variable"; got.String() != want {
		t.Errorf("docxCellRunes = %q, want %q", got.String(), want)
	}
}

// Las piezas que Word no parte: entre espacios y después de un guion; una
// ruta o un identificador con guion bajo es una sola pieza.
func TestDOCXTextMeter_Pieces(t *testing.T) {
	m := docxTextMeter{bodyEm: 100, codeEm: 100, bodyMono: 1, codeMono: 1}
	for text, want := range map[string][]float64{
		"uno dos":        {300, 300},
		"OP-101":         {300, 300},
		"a/b/c_d.e":      {900},
		"-3%":            {300},
		"tokens-de-alta": {700, 300, 400},
		"ab\u200bcd":     {200, 200},
		"in\u00adter":    {200, 300},
		"表格宽度":           {100, 100, 100, 100},
		"uno<br>dos":     {300, 300},
	} {
		if got := m.pieces(docxCellRunes(text)); !floatsEqual(got, want) {
			t.Errorf("pieces(%q) = %v, want %v", text, got, want)
		}
		if got := m.pieces(docxHeaderRunes(text)); !floatsEqual(got, want) {
			t.Errorf("pieces(%q) en un encabezado = %v, want %v", text, got, want)
		}
	}
}

func floatsEqual(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-9 {
			return false
		}
	}
	return true
}

// En una tabla fija de muchas columnas ninguna se queda sin ancho: con 40
// columnas, proteger el encabezado de las primeras dejaba en cero a las
// últimas.
func TestDOCXTableLayout_ManyColumnsKeepAFloor(t *testing.T) {
	var head, sep, row strings.Builder
	for i := 0; i < 40; i++ {
		head.WriteString("| Col ")
		sep.WriteString("|---")
		row.WriteString("| x ")
	}
	doc, _ := generateDocxFromSource(t, "# Tabla\n\n"+head.String()+"|\n"+sep.String()+"|\n"+row.String()+"|\n", docxOldGeometryOpts("professional"))
	tables := docxDataTables(doc)
	if len(tables) != 1 || !tables[0].fixed {
		t.Fatalf("want one fixed table")
	}
	docxCheckFixedSums(t, "40 columns", tables[0], docxTestTextWidth)
	for j, w := range tables[0].grid {
		if w < docxTestTextWidth/40-1 {
			t.Errorf("column %d is %d twips, below an even share", j, w)
		}
	}
}

// docxMarkdownTable arma la tabla Markdown de headers y rows.
func docxMarkdownTable(headers []string, rows [][]string) string {
	var b strings.Builder
	b.WriteString("| " + strings.Join(headers, " | ") + " |\n|")
	for range headers {
		b.WriteString("---|")
	}
	b.WriteString("\n")
	for _, row := range rows {
		b.WriteString("| " + strings.Join(row, " | ") + " |\n")
	}
	return b.String()
}

// Doce columnas con el mismo contenido reciben el mismo ancho. Con el bucle
// voraz de antes salían unas a 940 twips y otras a 459, de una o dos cifras
// por renglón. Aquí los needs no caben (doce "1,250" no entran en una hoja
// sin partirse), así que el ancho sale del nivel de agua, que reparte el
// residuo de a un twip.
func TestDOCXFixedColumns_SameContentSameWidth(t *testing.T) {
	headers := []string{"Concepto", "Ene", "Feb", "Mar", "Abr", "May", "Jun", "Jul", "Ago", "Sep", "Oct", "Nov", "Dic"}
	row := []string{"Ventas"}
	for range 12 {
		row = append(row, "1,250")
	}
	doc, _ := generateDocxFromSource(t, "# Ventas\n\n"+docxMarkdownTable(headers, [][]string{row}), docxOldGeometryOpts("professional"))
	tables := docxDataTables(doc)
	if len(tables) != 1 || !tables[0].fixed {
		t.Fatalf("want one fixed table")
	}
	docxCheckFixedSums(t, "months", tables[0], docxTestTextWidth)
	months := tables[0].grid[1:]
	if lo, hi := slices.Min(months), slices.Max(months); hi-lo > 1 {
		t.Errorf("month columns range from %d to %d twips, want equal widths: %v", lo, hi, tables[0].grid)
	}
}

// docxFixedFairnessCases son tablas que pasan a fijo con el tema technical
// (Courier New, que se mide exacta): la tabla ancha de superficies y una de
// ocho columnas con encabezados de dos palabras y cifras. Con el bucle voraz,
// "Responsabilidad" quedaba en 929 twips (cinco letras por renglón) mientras
// otra columna recibía 2991, y tres columnas de cifras de la segunda quedaban
// en 605 mientras otras dos recibían 1676.
var docxFixedFairnessCases = []struct {
	name    string
	headers []string
	rows    [][]string
}{
	{
		name:    "superficies",
		headers: []string{"Responsabilidad", "Administración", "Internacionalización", "Estatus"},
		rows: [][]string{
			{"Contabilidad", "Departamento de Administración y Finanzas", "Pendiente de internacionalización", "Pendiente"},
			{"Infraestructura", "Subdirección de Telecomunicaciones", "Configuración regional", "Autorizado"},
		},
	},
	{
		name:    "token usage",
		headers: []string{"Model name", "Input tokens", "Output tokens", "Cached tokens", "Total tokens", "Request count", "Error count", "Cost estimate"},
		rows: [][]string{
			{"alpha-large", "1,284,330", "402,118", "96,500", "1,782,948", "12,480", "37", "1,204.55"},
			{"beta-medium", "845,020", "210,775", "40,210", "1,096,005", "9,215", "12", "482.10"},
			{"gamma-small", "96,410", "31,880", "0", "128,290", "2,004", "3", "18.75"},
		},
	},
}

// Ninguna columna se queda bajo su need mientras otra sea más ancha que
// ella (con 1 twip de tolerancia por el residuo): una columna que se parte
// es de las más anchas de la tabla. Esto implica que ninguna se queda corta
// mientras otra tenga más que su need y más que ella, y además detecta lo que
// esa condición deja pasar: con el bucle voraz, en la tabla de superficies
// "Administración" e "Internacionalización" recibían justo su need (2991 y
// 3284 twips) y "Responsabilidad" se quedaba en 929.
func TestDOCXFixedColumns_NobodyShortWhileOthersHaveRoom(t *testing.T) {
	g := &DOCXGenerator{style: GetStyleForTheme("technical", newTestLogger())}
	meter := g.docxTableMeter()
	for _, tc := range docxFixedFairnessCases {
		doc, _ := generateDocxFromSource(t, "# Tabla\n\n"+docxMarkdownTable(tc.headers, tc.rows), docxOldGeometryOpts("technical"))
		tables := docxDataTables(doc)
		if len(tables) != 1 || !tables[0].fixed {
			t.Fatalf("%s: want one fixed table", tc.name)
		}
		docxCheckFixedSums(t, tc.name, tables[0], docxTestTextWidth)
		elem := &ast.TableElement{Headers: tc.headers, Rows: tc.rows}
		needs := meter.fixedColumnNeeds(elem, len(tc.headers), docxTestTextWidth)
		grid := tables[0].grid
		for i := range grid {
			if grid[i] >= needs[i] {
				continue
			}
			for j := range grid {
				if grid[j] > grid[i]+1 {
					t.Errorf("%s: column %d has %d twips, under its need %d, while column %d is wider, %d (needs %v, grid %v)",
						tc.name, i, grid[i], needs[i], j, grid[j], needs, grid)
				}
			}
		}
	}
}

// El nivel de agua: los needs que caben se respetan tal cual; si no caben,
// las columnas que piden menos que el nivel reciben lo suyo y las demás el
// nivel, con el residuo de a un twip, y la suma es exactamente available.
func TestDOCXWaterLevel(t *testing.T) {
	for _, tc := range []struct {
		needs     []int
		available int
		want      []int
	}{
		{[]int{500, 900, 700}, 3000, []int{500, 900, 700}},
		{[]int{500, 3000, 3000, 800}, 5000, []int{500, 1850, 1850, 800}},
		{[]int{500, 3000, 3001, 800}, 5001, []int{500, 1851, 1850, 800}},
		{[]int{2000, 2000, 2000}, 3001, []int{1001, 1000, 1000}},
	} {
		got := docxWaterLevel(tc.needs, tc.available)
		if !slicesEqual(got, tc.want) {
			t.Errorf("docxWaterLevel(%v, %d) = %v, want %v", tc.needs, tc.available, got, tc.want)
		}
	}
}

// Las marcas combinantes, los caracteres de formato (ZWJ) y los selectores de
// variación no avanzan: una "é" escrita como "e" más el acento combinante
// mide lo que "é".
func TestDOCXGlyphEm_ZeroWidthMarks(t *testing.T) {
	for _, r := range []rune{'\u0301', '\u20dd', '\u200d', '\u200b', '\ufe0f'} {
		if got := docxGlyphEm(r, false); got != 0 {
			t.Errorf("docxGlyphEm(%U) = %v, want 0", r, got)
		}
	}
	m := docxTextMeter{bodyEm: 240, codeEm: 240}
	if a, b := m.pieces(docxCellRunes("caf\u00e9")), m.pieces(docxCellRunes("cafe\u0301")); !floatsEqual(a, b) {
		t.Errorf("precomposed é measures %v, e with a combining accent %v", a, b)
	}
}

// docxThemeTables genera src con el tema embebido name tal cual (su letra y
// sus márgenes) y devuelve el ancho de su caja de texto, sus tablas de datos
// en orden de documento, si cada una va dentro de un aviso, y los
// TableElement del AST en el mismo orden.
func docxThemeTables(t *testing.T, name, src string) (int, []docxTableInfo, []bool, []*ast.TableElement) {
	t.Helper()
	opts := GeneratorOptions{Theme: name, ThemeVariables: document.GetTheme(name).Variables}
	doc, _ := generateDocxFromSource(t, src, opts)
	pgSz := regexp.MustCompile(`<w:pgSz w:w="(\d+)"`).FindStringSubmatch(doc)
	pgMar := regexp.MustCompile(`<w:pgMar [^>]*>`).FindString(doc)
	left := regexp.MustCompile(`w:left="(\d+)"`).FindStringSubmatch(pgMar)
	right := regexp.MustCompile(`w:right="(\d+)"`).FindStringSubmatch(pgMar)
	if pgSz == nil || left == nil || right == nil {
		t.Fatalf("%s: no page size or margins", name)
	}
	w, _ := strconv.Atoi(pgSz[1])
	l, _ := strconv.Atoi(left[1])
	r, _ := strconv.Atoi(right[1])

	var tables []docxTableInfo
	var inBox []bool
	for _, top := range docxTopTables(doc) {
		info := docxReadTable(top)
		if !docxBoxPattern.MatchString(top) {
			tables, inBox = append(tables, info), append(inBox, false)
			continue
		}
		for _, n := range info.nested {
			tables, inBox = append(tables, docxReadTable(n)), append(inBox, true)
		}
	}
	var elems []*ast.TableElement
	_ = ast.Walk(parseDocLang(t, src), func(n ast.Node) error {
		if te, ok := n.(*ast.TableElement); ok {
			elems = append(elems, te)
		}
		return nil
	})
	if len(elems) != len(tables) {
		t.Fatalf("%s: %d tables in the AST, %d in document.xml", name, len(elems), len(tables))
	}
	return w - l - r, tables, inBox, elems
}

// Las tablas con la geometría de cada tema embebido, no la de
// docxOldGeometryOpts: professional con la letra a 10.5pt y una caja de
// texto de 9412 twips, y academic con la letra a 11pt y una de 9054. El
// medidor usa la letra del tema. Cada tabla fija suma el ancho disponible y
// cada columna recibe lo que pide su palabra protegible más ancha (si todas
// caben); en cada tabla en autoajuste, la palabra más ancha de cada columna
// cabe en su espacio; ninguna pasa de su espacio.
func TestDOCXTableLayout_ThemeGeometry(t *testing.T) {
	fixed := []bool{true, true, false, true, true, false, true, false, false}
	for _, c := range []struct {
		theme string
		body  int // medios puntos
		width int // twips
		grids [][]int
	}{
		{"professional", 21, 9412, [][]int{
			{2148, 456, 1664, 456, 1450, 456, 456, 456, 456, 471, 471, 472},
			{8010, 1402},
			{3585, 2689, 3138},
			{4706, 4706},
			{1558, 1357, 1106, 1256, 631, 852, 1343, 893},
			{3598, 1799, 3599},
			{1156, 4128, 4128},
			{1141, 3311, 2006, 1418, 1536},
			{3436, 5976},
		}},
		{"academic", 22, 9054, [][]int{
			{1988, 456, 1541, 456, 1342, 456, 456, 456, 456, 482, 482, 483},
			{7705, 1349},
			{3449, 2586, 3019},
			{4527, 4527},
			{1415, 1233, 1004, 1141, 649, 881, 1390, 925},
			{3455, 1727, 3456},
			{1193, 3930, 3931},
			{1178, 2730, 2085, 1469, 1592},
			{3305, 5749},
		}},
	} {
		t.Run(c.theme, func(t *testing.T) {
			available, tables, inBox, elems := docxThemeTables(t, c.theme, docxTablasSource+"\n"+docxAvisosURLSource)
			if available != c.width {
				t.Errorf("text box %d twips, want %d", available, c.width)
			}
			if !regexp.MustCompile(`<w:rPrDefault>.*?<w:sz w:val="` + strconv.Itoa(c.body) + `"`).MatchString(strings.Join(strings.Fields(docxStylesOf(t, c.theme)), " ")) {
				t.Errorf("docDefaults is not the %d half-point body", c.body)
			}
			if len(tables) != len(c.grids) {
				t.Fatalf("want %d data tables, got %d", len(c.grids), len(tables))
			}
			style := resolveDOCXStyle(c.theme, GeneratorOptions{Theme: c.theme, ThemeVariables: document.GetTheme(c.theme).Variables}, newTestLogger())
			meter := (&DOCXGenerator{style: style}).docxTableMeter()
			if meter.bodyEm != float64(c.body)*10 {
				t.Fatalf("meter em %v twips, want %d (the theme's body)", meter.bodyEm, c.body*10)
			}
			for i, info := range tables {
				name := fmt.Sprintf("table %d", i+1)
				room := available
				if inBox[i] {
					room = available - 2*(docxBoxCellMargin+docxBoxPadH)
				}
				if info.fixed != fixed[i] {
					t.Errorf("%s: fixed = %v, want %v", name, info.fixed, fixed[i])
				}
				if !slicesEqual(info.grid, c.grids[i]) {
					t.Errorf("%s: widths %v, want %v", name, info.grid, c.grids[i])
				}
				// Nada pasa de su espacio.
				if info.tblW > room || sumInts(info.grid) > room {
					t.Errorf("%s: tblW %d, grid sum %d, wider than its %d twips", name, info.tblW, sumInts(info.grid), room)
				}
				numCols := len(info.grid)
				if info.fixed {
					docxCheckFixedSums(t, name, info, room)
					// Cada columna recibe lo que pide, si todo cabe.
					needs := meter.fixedColumnNeeds(elems[i], numCols, room)
					if sumInts(needs) <= room {
						for j, n := range needs {
							if info.grid[j] < n {
								t.Errorf("%s: column %d is %d twips, its widest protected word needs %d", name, j+1, info.grid[j], n)
							}
						}
					}
					continue
				}
				// En autoajuste, su palabra más ancha por columna cabe en su
				// espacio con la regla del generador: medida del lado angosto
				// (docxFitLowerBound), porque la fuente del tema puede ser más
				// angosta que la de la tabla de avances. Una tabla dudosa se
				// queda en autoajuste por diseño.
				boxRoom := room
				if inBox[i] {
					boxRoom += 2 * docxBoxPadH
				}
				if meter.tableOverflows(elems[i], numCols, boxRoom, info.grid) {
					t.Errorf("%s: in auto layout, but its widest words do not fit in %d twips", name, boxRoom)
				}
			}
		})
	}
}

// docxStylesOf es styles.xml de un documento mínimo con el tema embebido
// name y sus variables.
func docxStylesOf(t *testing.T, name string) string {
	t.Helper()
	parts, _ := docxPackage(t, parseDocLang(t, "# Uno\n\nTexto.\n"), GeneratorOptions{Theme: name, ThemeVariables: document.GetTheme(name).Variables})
	return string(parts["word/styles.xml"])
}
