# @ziradocs/ast-types

TypeScript types for the JSON/AST contract emitted by `slidelang build --format json` (see the [JSON/AST contract](https://ziradocs.com/docs/architecture/json-ast-contract/) and [`schema/ast.schema.json`](../schema/ast.schema.json)).

The types are generated from the Go structs in `core/ast/` — never hand-written — so the TypeScript contract can never silently drift from the real AST produced by the CLI.

## Installation

> **Status:** the package is publish-ready (scoped, `publishConfig.access: public`, CI-guarded) but not yet published to the npm registry. Until the first release lands, consume it via a relative path or a local `npm pack` — `npm install` below will 404 until then.

```sh
npm install --save-dev @ziradocs/ast-types
```

## Usage

```ts
import type { AST, ContentBlock, Element } from "@ziradocs/ast-types";

const doc: AST = JSON.parse(rawJson);
for (const block of doc.contentBlocks) {
  for (const el of block.elements) {
    // `el` is the discriminated union `Element`; use `el.type` to narrow it
    if (el.type === "quote") {
      console.log(el.content, el.author);
    }
  }
}
```

`Element` is a union discriminated by the `type` field (`"text" | "points" | "code" | "image" | "table" | "special_block" | "code_group" | "mermaid" | "plantuml" | "chart" | "map" | "quote" | "checklist" | "grid" | "column" | "directive" | "math" | "media"`), reflecting the 18 Go structs that implement `ast.Element`.

## Regenerating the types

Requires Go and [`tygo`](https://github.com/gzuidhof/tygo) installed:

```sh
go install github.com/gzuidhof/tygo@latest
npm run generate   # runs tygo generate + scripts/postprocess.cjs
npm run build      # typecheck + emits dist/
```

`tygo` parses the Go structs directly (no reflection), so it needs two manual adjustments applied by `scripts/postprocess.cjs` after generation:

1. **`Element` is a Go interface** — tygo can't enumerate its implementers via static parsing, so it emits `Element = Node` (`any`). The script replaces it with the real discriminated union. The type list must stay in sync with the `func (X) element() {}` methods in `core/ast/nodes.go`/`directives.go` and with the `elementTypes` list in `core/cmd/gen-schema/main.go`.
2. **`diagnostics.Position`** is generated into a separate file (`generated/diagnostics.ts`); the script adds the `import type { Position } from "./diagnostics"` that tygo doesn't automatically add across packages.

CI (`.github/workflows/schema-drift.yml`) runs this regeneration on every PR that touches `core/ast/` and fails if the result diverges from what's committed — so an AST change that doesn't update `ast-types` (or `schema/ast.schema.json`) can't be merged unnoticed.

## Compatibility policy

`schemaVersion` (a field on the root document, see `ast.SchemaVersion` in Go) is semver:

- **MAJOR**: a breaking change to the serialized shape — a field removed or renamed, a field's type changed, a discriminator (`type`) value changed or reordered incompatibly.
- **MINOR**: a new optional field added, a new element type added to the `Element` union.
- **PATCH**: fixes that don't change the JSON shape (e.g. fixing a serialization bug so it matches what the schema already documented).

The package's `MAJOR.MINOR` tracks `schemaVersion`'s `MAJOR.MINOR` 1:1 (CI fails if they drift — see `schema-drift.yml`). `PATCH` is free to diverge for packaging-only releases (e.g. fixing `package.json` metadata) that don't touch the generated types.

### 2.28.0

- **Opt-in**: hard line breaks in presentations. With `hard-breaks-v1` declared in
  the source, a `<br>` in `TextElement.content` (not `isRawHTML`) or
  `PointItem.content` is a line break, `\<br>` is that text, and `contentHTML`
  carries the `<br>`. No field is added. The capability is emitted only when there
  is a `<br>` to read; without it a `<br>` is text, as before.

### 2.27.0

- **Opt-in**: `MathElement.image`, an already-rendered image of the equation
  (local path or URL, resolved like `ImageElement.source`). `math-image-v1` is
  inferred only when an equation has an image and emits 2.27.0 alone or with
  the other capabilities. The element stays `math`: `label`, `number`,
  `caption` and `\ref` are unchanged and `content` keeps the LaTeX. It has no
  source syntax; an external filter that pre-renders equations sets it, and
  `fmt` rejects it as unrepresentable. A local PNG render with `pHYs` is sized
  by it (pixels × 96 / DPI CSS px) in HTML, PDF and DOCX.
- External filters: a capability left declared without its content is
  removed from the filter's output, and `schemaVersion` is lowered to match,
  before the output is validated. A `math-source-v1` filter may replace every
  equation.

### 2.26.0

- **Opt-in**: `ImageElement.title`, the title of a Markdown image destination
  (`![alt](src "title")`, also `'title'` and `(title)`). `image-title-v1` is
  inferred only when an image has a title and emits 2.26.0 alone or with the
  other capabilities; an image without a title keeps its lower version.
  `source` no longer includes the title or the `<...>` of an angle-bracket
  destination. `fmt` writes the title back.

### 2.25.0

- **Opt-in**: `TableElement.columnAlign`, one entry per column (`""`,
  `"left"`, `"center"` or `"right"`). `table-align-v1` is inferred from a
  Markdown delimiter row that declares at least one alignment (`:---`,
  `:---:`, `---:`) and emits 2.25.0 alone or with the other capabilities. A
  table delimited with plain `---` has no `columnAlign` and keeps its lower
  version. `fmt` writes the alignment back in the delimiter row.

### 2.20.0

- **Opt-in**: `QuizElement`/`PollElement` `.results` (percent 0-100 per
  option) and `.responses`. `quiz-poll-results-v1` is inferred from the
  authored `results:`/`responses:` keys and emits 2.20.0 alone or with the
  other capabilities. See
  [quiz and poll results](../docs/portable-quiz-poll-results.md).

### 2.19.0

- **Opt-in**: `CodeElement.filename`. `code-filename-v1` is inferred from
  `CODE <language> <file>` or a fence with a filename, and emits 2.19.0 alone
  or with the other capabilities. See
  [code block filenames](../docs/portable-code-filenames.md).

### 2.18.0

- **Opt-in**: `MediaElement.poster`, `.caption` and `.captionHTML`.
  `media-figure-v1` is inferred from the authored `poster=`/`caption=`
  attributes and emits 2.18.0 alone or with the other capabilities. See
  [figures and media](../docs/portable-figures-media.md).

### 2.17.0

- **Opt-in**: `HeadingElement` (`type: "heading"`) carries a subsection
  heading as `level`, authored inline `text`, and resolved `anchor`, instead
  of a raw-HTML `TextElement`. `typed-headings-v1` uses explicit frontmatter
  opt-in and emits 2.17.0 alone or with the other capabilities. See
  [portable typed headings](../docs/portable-typed-headings.md).

### 2.16.0

- **Opt-in**: `PointItem.subListType` preserves the type of that item's
  `subPoints` at every nesting level. `nested-list-types-v1` uses explicit
  frontmatter opt-in and emits 2.16.0 alone or with `table-rows-v1`.
  See [portable nested list types](../docs/portable-nested-list-types.md).

### 2.15.0

- **Opt-in**: `tableRows` holds authored rows/cells with optional explicit
  `nodeId` values and portable `section` semantics. `capabilities` declares
  `table-rows-v1` on documents that use it. Legacy source and JSON remain
  2.14.0; see [portable table identities](../docs/portable-table-identities.md).

### 2.14.0

- **Additive**: `nodeId` is an optional explicit source identity on AST nodes. It is independent of existing cross-reference and HTML anchor IDs. See [portable node identities](../docs/portable-node-identities.md) for source syntax, uniqueness, and formatter behavior.

### 2.13.0

- **Additive**: `frontMatter.theme_mode` (`"light" | "dark"` at the document-language level) selects a visual light/dark mode within the declared theme family. It does not reuse `frontMatter.mode`, which remains the SlideLang/DocLang dialect selector (`strict`, `flex`, etc.).

### 2.12.0 (issues #340/#343/#344/#347/#348)

Adds structured KPIs (`MetricElement`), kicker, and image framing fields.

### 2.11.0 (audit 2026-09-11, finding F2)

- **Additive**: `chartElement.seriesAxes` (`string[] | undefined`) — the per-series Chart.js scale id for a combo chart (`"y"`, `"y1"`, ...), parallel to `series`/`seriesTypes`. Lets a combo chart put a series with a very different magnitude (e.g. a percentage next to a currency amount) on its own axis instead of being flattened against the first series' scale.

### 2.5.0 (issue #100)

- **Additive**: `frontMatter.numbering` (`boolean | undefined`) — a tri-state override for DocLang's section auto-numbering: `true`/`false` for an explicit opinion in the document itself, or the field absent for "no opinion" (distinct from `false`), leaving the `--numbering`/`--numbering=false` CLI flag or its own default to decide. Has no effect on SlideLang output — section numbering is a DocLang-only concept. See `llm-kit/reference/frontmatter.md` for the frontmatter YAML shapes this maps from (including a legacy map form kept for backward compatibility).

### 2.4.0 (issue #63 code review, finding #9)

- **Additive**: the `langRuns` field (`LangRun[]`) added on `SpecialBlockElement`, `GridElement`, and `ColumnElement` — each also carries its own loose `content` prose that the 2.3.0 population pass was skipping. Same derivation and posture as 2.3.0's `langRuns` fields.

### 2.3.0 (issue #63)

- **Additive**: new `LangRun` type (`text`, `lang`) plus a `langRuns` field (`LangRun[]`) on `TextElement`, `PointItem`, `ChecklistItem`, and `QuoteElement` — exposes `[texto]{lang=xx}` inline spans as structured runs, so a rulepack can flag a passage marked in a different language than the document's `frontMatter.lang` without re-parsing rendered HTML. Derived fresh from `content` on every build; unlike the `*HTML` fields, not cleared when an external `--filter` runs (there's nothing pre-rendered here to distrust — it's always re-derived, never carried over from the filter's output).

### 2.2.0 (issues #62/#63 prerequisite)

- **Additive**: `frontMatter.lang` — the document's declared language as a first-class BCP 47 field, so a renderer can emit a real `<html lang>` and a rulepack (e.g. `A11Y005`) can read it without depending on the author having written it into the free-form `variables` map. Deliberately not folded into `variables` — see the field's own doc comment in `core/ast/nodes.go`.

### 2.1.0 (issues #22, #20, #21 — A11Y AST seams)

- **Additive**: `TextElement.level` — the heading level (1-6) for a `##`-`######` heading, so an A11Y rulepack can check heading order/nesting without re-parsing the rendered `<hN>` in `content`.
- **Additive**: `TableElement.cells` — real cell structure (`content`, `isHeader`, `scope`, `colSpan`, `rowSpan`) alongside the existing `headers`/`rows`, which are unchanged for compatibility. Populated for every table, including simple ones (derived from `headers`/`rows`), so a rulepack always has cell-level structure to walk.
- **Additive**: new `MediaElement` (`type: "media"`) for embedded audio/video (`mediaType`, `source`, `autoplay`, `controls`, `loop`, `muted`), exposing autoplay/controls as first-class fields so a rule can flag autoplay content with no controls exposed to the user.

### 2.0.0 (issues #60, #64)

- **Breaking**: `ChecklistItem.type` changed from `"point_item"` (shared, ambiguous, with `PointItem`) to its own `"checklist_item"`.
- **Additive**: prose fields (`content`, `title`, `author`, `source`, `headers`, `rows`, `caption`, `alt`) gained an optional sibling `*HTML` field with the same prose already rendered to inline HTML (Markdown applied, `{{variables}}` substituted and escaped) — see the [JSON/AST contract](https://ziradocs.com/docs/architecture/json-ast-contract/#pre-rendered-html-fields-issue-64-since-schemaversion-200).
