// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package linter

import (
	"fmt"
	"time"

	"go.ziradocs.com/core/v2/ast"
	"go.ziradocs.com/core/v2/diagnostics"
)

type Linter struct {
	rules             []Rule
	policy            *PolicyConfig
	externalRulepacks []string
	externalTimeout   time.Duration
	themeVariables    map[string]string
	themeVariablesSet bool
	dialect           Dialect
}

// Dialect identifica cuál de los dos DSLs este *Linter está validando —
// mismo propósito que base.Dialect en el normalizador
// (internal/normalize/normalizer/base), declarado aparte en este paquete
// (exportado) porque ese es `internal` y no se puede importar desde fuera
// de core: WithDialect es la API pública que doclang/slidelang consumen.
//
// Antes de esto, el linter no tenía forma de saber qué dialecto estaba
// validando y aplicaba reglas pensadas para slides (layout de "title
// slide", FRONT003 como error) a cualquier documento por igual — un
// `.doclang` bien formado disparaba LAYOUT002/LAYOUT_FORBIDDEN_ELEMENT en
// su primera sección (que el parser SIEMPRE etiqueta BlockType "title",
// ver document_flex.go/document_strict.go) y FRONT003 si no traía
// frontmatter, aunque el parser lo tolera (issue del audit 2026-09-11,
// F11/F12).
type Dialect int

const (
	// DialectAny es el cero: quien llama no declaró dialecto — todas las
	// reglas corren (el comportamiento de siempre, cero cambio para un
	// caller que no llama WithDialect).
	DialectAny Dialect = iota
	// DialectSlides es slidelang: cada bloque es un slide.
	DialectSlides
	// DialectDocuments es doclang: cada bloque es una sección.
	DialectDocuments
)

// String devuelve el nombre del dialecto.
func (d Dialect) String() string {
	switch d {
	case DialectSlides:
		return "slides"
	case DialectDocuments:
		return "documents"
	default:
		return "any"
	}
}

// dialectAware lo implementan las reglas cuya validación depende del
// dialecto (mismo patrón que layoutPolicyAware/ThemeAware, arriba). Una
// regla que no la implementa corre igual en cualquier dialecto.
type dialectAware interface {
	setDialect(Dialect)
}

// WithDialect adjunta el dialecto a validar y lo propaga a cualquier regla
// en l.rules que implemente dialectAware. Un dialecto DialectAny (el cero)
// es un no-op: deja el comportamiento por defecto, todas las reglas
// corriendo sin restricción — un caller que nunca llama WithDialect no ve
// ningún cambio.
func (l *Linter) WithDialect(d Dialect) *Linter {
	l.dialect = d
	for _, r := range l.rules {
		if aware, ok := r.(dialectAware); ok {
			aware.setDialect(d)
		}
	}
	return l
}

type Rule interface {
	Check(node ast.Node) []diagnostics.Diagnostic
}

// layoutPolicyAware lo implementan las reglas que necesitan el
// *PolicyConfig ANTES de correr (no solo después, vía Apply) — hoy solo
// SlideLayoutValidationRule, para resolver overrides de
// Min/MaxElements/ForbiddenElements por tipo de layout (issue #207).
// Separado de PolicyConfig.Apply (que solo filtra/re-severiza diagnósticos
// ya producidos) porque un override de parámetro cambia QUÉ diagnósticos
// se producen, no solo cómo se muestran.
type layoutPolicyAware interface {
	setLayoutPolicy(*PolicyConfig)
}

// ThemeAware lo implementan las reglas que necesitan los colores resueltos
// del tema ACTIVO (issue #30 — contraste WCAG 2.2 AA) antes de correr. A
// diferencia de layoutPolicyAware (no exportada porque su único
// implementador vive dentro de este paquete), ThemeAware es EXPORTADA a
// propósito: core no posee ningún color de tema (solo el nombre del tema
// viaja en ast.FrontMatterNode.Theme; el mapa real de variables CSS lo
// resuelve cada CLI por separado — slidelang y doclang tienen
// representaciones distintas y no comparten convención de nombres). Por
// eso el propósito entero de este seam es que un consumidor FUERA de este
// paquete (un rulepack externo de contraste) implemente la interfaz; un
// método no exportado la haría imposible de implementar para ese
// consumidor.
//
// ADVERTENCIA sobre reglas con estado compartidas entre builds: a
// diferencia de layoutPolicyAware (cuyo único implementador se construye
// de cero en cada New(), nunca es un singleton compartido),
// SetThemeVariables se invoca sobre la instancia de regla que el CALLER
// posee — si esa misma instancia se pasa como customRule a MÚLTIPLES
// invocaciones de build (una CLI embebida, un servidor MCP, o builds
// concurrentes), cada llamada a WithThemeVariables/AddRule sobreescribe el
// estado que la regla guardó de la corrida anterior, y dos builds
// concurrentes que comparten la regla compiten por ese campo. Un
// implementador de ThemeAware debe o (a) construirse una vez por build, o
// (b) tratar SetThemeVariables/Check como una sección crítica propia.
type ThemeAware interface {
	SetThemeVariables(map[string]string)
}

// cloneStringMap copia vars en un mapa nuevo (nil si vars es nil). Se usa
// en WithThemeVariables para que ninguna regla ThemeAware reciba una
// referencia al mapa que el CALLER pasó — ese mapa puede ser una entrada
// process-global compartida (p. ej. doclang.EmbeddedThemes, o el mismo
// *Theme.Variables que el generador usa para renderizar); una regla que
// mute lo que recibió no debe poder corromper esa fuente compartida ni lo
// que ve un build posterior.
func cloneStringMap(vars map[string]string) map[string]string {
	if vars == nil {
		return nil
	}
	clone := make(map[string]string, len(vars))
	for k, v := range vars {
		clone[k] = v
	}
	return clone
}

// WithPolicy adjunta un motor de políticas configurable: Lint() filtrará y
// re-severizará los diagnósticos según policy antes de devolverlos (ver
// PolicyConfig.Apply), y cualquier regla en l.rules que implemente
// layoutPolicyAware recibe la misma policy para resolver sus propios
// parámetros antes de Check() (ver SlideLayoutValidationRule). policy nil
// es un no-op — deja New() con su comportamiento por defecto (todas las
// reglas, severidad y parámetros originales).
func (l *Linter) WithPolicy(policy *PolicyConfig) *Linter {
	l.policy = policy
	for _, r := range l.rules {
		if aware, ok := r.(layoutPolicyAware); ok {
			aware.setLayoutPolicy(policy)
		}
	}
	return l
}

// WithThemeVariables adjunta el mapa de variables CSS del tema ya resuelto
// por la CLI (nombre de variable → valor, p. ej. "--text-color" en
// slidelang o "--doclang-h1-color" en doclang) para que cualquier regla en
// l.rules que implemente ThemeAware pueda calcular contraste u otras
// propiedades derivadas del tema. Se acepta explícitamente un vars nil o
// vacío (un tema puede legítimamente no declarar variables) — por eso NO
// se guarda solo "themeVariables != nil" como señal de que ya se llamó:
// themeVariablesSet distingue "se llamó WithThemeVariables" de "el mapa
// resultante está vacío", para que AddRule siga inyectando (con un mapa
// vacío) a las reglas agregadas después, en vez de omitir la inyección
// silenciosamente.
func (l *Linter) WithThemeVariables(vars map[string]string) *Linter {
	l.themeVariables = cloneStringMap(vars)
	l.themeVariablesSet = true
	for _, r := range l.rules {
		if aware, ok := r.(ThemeAware); ok {
			// Cada regla recibe su PROPIA copia, no l.themeVariables
			// directamente: l.themeVariables es también lo que
			// runExternalRulepack serializa para los rulepacks externos, y
			// si dos reglas ThemeAware compartieran la misma instancia
			// mutable, una regla que borre/normalice una clave alteraría lo
			// que ve la SIGUIENTE regla en este mismo lint run, y lo que
			// termina en el JSON del rulepack — no solo el mapa original
			// del caller (ya protegido por el clon de arriba).
			aware.SetThemeVariables(cloneStringMap(l.themeVariables))
		}
	}
	return l
}

// WithRulepacks registers paths to external rulepack binaries to be run as subprocesses.
func (l *Linter) WithRulepacks(paths []string, timeout time.Duration) *Linter {
	l.externalRulepacks = paths
	l.externalTimeout = timeout
	return l
}

// DefaultRules devuelve el conjunto de reglas de validez del formato que
// New() usa. El ORDEN es significativo: LastSlideClosingRule debe correr
// antes de SlideLayoutValidationRule.
func DefaultRules() []Rule {
	return []Rule{
		&PresentationHasSlidesRule{},
		&FrontMatterValidRule{},
		&SlideNotEmptyRule{},
		&ImageHasSourceRule{},
		&LinkDestinationRule{},
		&CodeHasContentRule{},
		&ParseErrorDetectionRule{},
		// Nuevas reglas de validación estricta
		&StrictModeValidationRule{},
		&ElementStructureRule{},
		&PropertyValidationRule{},
		// Layout-specific validation
		&LastSlideClosingRule{}, // Debe ejecutarse antes de SlideLayoutValidationRule
		&SlideLayoutValidationRule{},
		// Ids repetidos de encabezados y etiquetas (issue #554)
		&AnchorCollisionRule{},
		// Notas al pie sin pareja (sólo documentos)
		&FootnoteRule{},
	}
}

// NewWithRules construye un Linter con un conjunto arbitrario de reglas.
// Para el conjunto por defecto más reglas propias:
//
//	linter.NewWithRules(append(linter.DefaultRules(), miRegla)...)
func NewWithRules(rules ...Rule) *Linter {
	return &Linter{
		rules: rules,
	}
}

// New equivale a NewWithRules(DefaultRules()...) — comportamiento idéntico
// al histórico.
func New() *Linter {
	return NewWithRules(DefaultRules()...)
}

// AddRule agrega una regla a un Linter ya construido. Si el Linter ya tiene
// una policy adjunta, cablea layoutPolicyAware en la regla nueva.
func (l *Linter) AddRule(r Rule) *Linter {
	l.rules = append(l.rules, r)
	if l.policy != nil {
		if aware, ok := r.(layoutPolicyAware); ok {
			aware.setLayoutPolicy(l.policy)
		}
	}
	if l.themeVariablesSet {
		if aware, ok := r.(ThemeAware); ok {
			aware.SetThemeVariables(cloneStringMap(l.themeVariables))
		}
	}
	if aware, ok := r.(dialectAware); ok {
		aware.setDialect(l.dialect)
	}
	return l
}

// LintUnfiltered runs all rules and returns all findings without evaluating
// the policy (without filtering waivers or modifying severities). No muta el
// receptor, así que un *Linter puede reutilizarse (incluso entre goroutines)
// para varios documentos. Descarta los descriptores de rulepacks externos;
// usa LintUnfilteredWithDescriptors si los necesitas para el reporte.
func (l *Linter) LintUnfiltered(astNode *ast.AST) []diagnostics.Diagnostic {
	diags, _ := l.LintUnfilteredWithDescriptors(astNode)
	return diags
}

// LintUnfilteredWithDescriptors corre todas las reglas y además devuelve los
// RuleDescriptor que los rulepacks externos declararon en ESTA corrida. Los
// descriptores se DEVUELVEN, no se almacenan en el receptor: por eso el
// *Linter sigue siendo seguro de reutilizar/compartir entre documentos.
func (l *Linter) LintUnfilteredWithDescriptors(astNode *ast.AST) ([]diagnostics.Diagnostic, []RuleDescriptor) {
	var allDiagnostics []diagnostics.Diagnostic
	var externalDescriptors []RuleDescriptor

	// Ejecutar todas las reglas en el AST
	for _, rule := range l.rules {
		diags := rule.Check(astNode)
		allDiagnostics = append(allDiagnostics, diags...)
	}

	// También ejecutar reglas en cada slide
	for _, slide := range astNode.ContentBlocks {
		for _, rule := range l.rules {
			diags := rule.Check(&slide)
			allDiagnostics = append(allDiagnostics, diags...)
		}
	}

	for _, packPath := range l.externalRulepacks {
		extDiags, extDescriptors, err := runExternalRulepack(astNode, packPath, l.externalTimeout, l.themeVariables, l.themeVariablesSet)
		if err != nil {
			errDiag := diagnostics.NewError(fmt.Sprintf("external rulepack %s failed: %v", packPath, err), diagnostics.Position{}, "LINTER_SYS_ERR")
			allDiagnostics = append(allDiagnostics, errDiag)
		} else {
			allDiagnostics = append(allDiagnostics, extDiags...)
			externalDescriptors = append(externalDescriptors, extDescriptors...)
		}
	}

	return allDiagnostics, externalDescriptors
}

func (l *Linter) Lint(astNode *ast.AST) []diagnostics.Diagnostic {
	allDiagnostics := l.LintUnfiltered(astNode)
	return l.policy.applyTo(allDiagnostics, astNode.FilePath, time.Now())
}
