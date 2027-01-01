# ZiraDocs / DocLang

[![GitHub Release](https://img.shields.io/github/v/release/ziradocs/toolchain?style=flat-square&color=blue)](https://github.com/ziradocs/toolchain/releases)
[![Go Reference](https://pkg.go.dev/badge/go.ziradocs.com/core/v2.svg)](https://pkg.go.dev/go.ziradocs.com/core/v2)

**Turn Markdown into a Word document.** DocLang is a command-line tool that takes a `.md` file,
whether you or your AI agent wrote it, and produces a `.docx` you can hand over. The same source
also builds to PDF and HTML.

```bash
doclang build report.md --format docx --toc
# writes output/report.docx
```

For example, this `report.md`:

````markdown
# Q3 report

| Region | Sales |
|:-------|------:|
| North  |   120 |
| South  |    95 |

- [x] Numbers checked
- [ ] Sign-off

> [!NOTE]
> The ~~draft~~ ==final== figures close on Friday.

```mermaid
flowchart LR
  Draft --> Review --> Delivery
```
````

The Word file gets headings, a table of contents, a table with a header row and aligned columns,
checkboxes, the note with its label, struck-through and highlighted text, and the Mermaid diagram
drawn as an image. These work too:

- Nested lists, quotes and code blocks.
- Links to the web and to a heading, reference links (`[text][1]`) and bare URLs.
- Line breaks: two trailing spaces, a `\` at the end of the line, or `<br>`, also inside a table cell.
- Block math (`$$`) and local images.
- A4 or Letter paper (`--default-page-size`).

HTML comments are left out of the document.

**Not supported today:**

- Footnotes (`[^1]`) and inline math (`$x$`): they come out as text.
- HTML other than `<br>`, `<sub>`, `<sup>`, `<kbd>`, `<u>` and `<mark>`: the tags are printed as written.
- Images on the web: they are not downloaded.
- Using your company's Word file as a template.

## Install

With Homebrew:

```bash
brew install ziradocs/tap/doclang
```

With Go 1.26.12+:

```bash
go install go.ziradocs.com/doclang/v2/cmd/doclang@latest
```

Or download an archive for Linux, macOS or Windows (amd64 and arm64) from
[Releases](https://github.com/ziradocs/toolchain/releases).

Word output needs no browser for text, tables and lists. Mermaid diagrams, block math and some
chart types need Chrome, Edge or Chromium, and so does PDF output. If you have none, add
`--install-chromium`.

In VS Code, the [Ziraflow extension](https://marketplace.visualstudio.com/items?itemName=ziraflow.ziraflow)
bundles DocLang and exports to Word or PDF without an account. AI agents can also drive DocLang
through its MCP server (`doclang mcp`, see [`doclang/README.md`](doclang/README.md#mcp-server)).

## What's in this repository

Two sibling DSLs built on a shared Go library:

- **`doclang`**: documents. `.md` or `.doclang` to HTML, PDF, DOCX or Markdown.
- **`slidelang`**: presentations, the sibling for slides. `.slidelang` to HTML, PDF, PPTX or JSON.
  Install it with `brew install ziradocs/tap/slidelang` or
  `go install go.ziradocs.com/slidelang/v2/cmd/slidelang@latest`.
- **`core`**: the shared library (parser, AST, elements, renderer, linter, normalizer).

> **Status:** Functional. There is known, prioritized *correctness* debt tracked in the
> [issue tracker](https://github.com/ziradocs/toolchain/issues); see especially the open items
> labeled `security`/`audit-2026-07`.

## Output formats

| CLI       | Format     | Status                                                          |
|-----------|------------|-----------------------------------------------------------------|
| doclang   | `html`     | Supported (default)                                             |
| doclang   | `pdf`      | Supported (via Chromium)                                        |
| doclang   | `docx`     | Supported, with the limits listed above                         |
| doclang   | `markdown` | Supported (charts and maps become text placeholders)            |
| slidelang | `html`     | Supported (effective default)                                   |
| slidelang | `json`     | Supported (AST dump)                                            |
| slidelang | `pdf`      | Supported (via Chromium)                                        |
| slidelang | `pptx`     | Partial: special blocks, code groups, grids and media are skipped; Mermaid and PlantUML need `--diagram-backend kroki`; maps and math need `--render-mode offline-*`; only bar, line, pie and doughnut charts |

## Try it in the browser (Playground)

A no-install, no-backend way to try both DSLs: a `.wasm` build of the
parse → lint → render pipeline with a live-preview editor. Run it locally:

```bash
./playground/build.sh
cd playground && python3 -m http.server 8080   # then open http://localhost:8080/
```

See the **[Playground guide](https://ziradocs.com/docs/slidelang/guides/playground/)** for what it
does and its known limits, or **[`playground/README.md`](playground/README.md)**
for full build/export details.

## Syntax modes

**slidelang** picks its mode from the frontmatter `mode:` field (or `--mode`):

- `strict`: structured keyword-driven syntax (`TEXT`, `POINTS`, `CODE`, …).
- `flex`: extended Markdown.
- `flex-full` / `auto`: Markdown + heuristic normalization (reorders/repairs syntax). `flex-ai` still works as a deprecated alias for `flex-full`.

> The content normalizer **does not use LLMs**: it's heuristic rules
> (`core/internal/normalize/normalizer/`) that detect loose Markdown-like content and
> convert it into valid elements. (Historical flag/mode names like `--enable-ai`/`flex-ai` predate
> this naming and are kept as deprecated aliases.)

**doclang** reads Markdown by default: `#` / `##` / `###` form a **section** hierarchy (sub-levels
nest, they are not separate sections), with or without frontmatter. `mode: strict` in the
frontmatter selects the declarative dialect (see [`doclang/README.md`](doclang/README.md)).

## Generating with LLMs / AI agents

Any LLM/agent (bring your own model) can emit valid ZiraDocs/DocLang using
the calibrated prompts and syntax reference in **[`llm-kit/`](llm-kit/)**:
system prompts, per-target grammar, use-case skeletons, and a
linter-rule-mapped validation checklist. See the
**[Generating with LLMs guide](https://ziradocs.com/docs/slidelang/guides/generating-with-llms/)**
for a quick start, or **[`llms.txt`](llms.txt)** for the machine-readable
entry point.

For Claude Code and Codex, **[`skills/`](skills/)** has a skill that turns
Markdown into a Word file or a PDF.

## Themes

- **slidelang** (`slidelang/themes/`): `modern-blue`, `cyberpunk-neon`, `elegant-minimal`,
  `aurora-holographic`, `neomorphism-glass`, `startup-tech`, `startup-tech-solid`.
- **doclang**: `professional` (default), `academic`, `technical`, `page-view`.
- Resolution priority in both: **`--theme` flag > frontmatter `theme:` > default**.

## Rendering interactive elements (doclang)

Diagrams (Mermaid, PlantUML), charts (Chart.js) and maps (Leaflet) are controlled with `--render-mode`:

- `browser` (default): links to CDNs and renders in the browser. Small files; requires internet.
- `offline-assets`: renders at build time into image files under an `assets/` folder. Portable.
- `offline-inline`: same, but embedded in the HTML. Single file, heavier.

Related flags: `--install-chromium`, `--chromium-path`, `--image-format png|webp`,
`--webp-quality`, `--plantuml-server`, `--plantuml-format`. doclang also has
`--tile-server`, `--no-network` and `--fail-on-unavailable` (see `doclang/README.md`).

## Evidence Pipeline & Linting (v2.0+)

Both `slidelang` and `doclang` include a built-in strict linter and an **Evidence Pipeline** to integrate with CI/CD and security tools.

- **Machine-Readable Reports**: Use `--report sarif` or `--report json` to generate standards-compliant diagnostic reports. By default, it outputs to stdout, which is ideal for piping into uploaders: `slidelang build ... --report sarif | uploader`
- **Waivers**: Suppress specific diagnostic warnings via a `lint_policy` block in the document frontmatter or via an external `--lint-config` file.
- **External Rulepacks**: Inject third-party or proprietary checks by passing a CLI tool (e.g. `--rulepack path/to/binary`). The toolchain pipes the document AST and merges the returned findings into the final report with full provenance. If the active theme's CSS variables were resolved for this build, they're also passed to the rulepack as JSON in the `ZIRADOCS_THEME_VARIABLES` environment variable (e.g. for WCAG contrast checks). A pack that doesn't read it is unaffected.

Example:
```bash
slidelang build slides.slidelang --report sarif --report-out evidence.sarif
```

## Security

The renderer escapes **element content** (HTML sanitization and blocking of dangerous URL
protocols (`javascript:`/`data:`/`vbscript:`/`file:`): see `core/renderer/sanitizer.go`,
[SECURITY.md](SECURITY.md)). A [2026-07 security audit](docs/SECURITY_AUDIT_2026-07.md) found a
broad set of XSS/SSRF/DoS issues across both CLIs' default output; nearly all were fixed in the
following days (see the audit doc's own status note, and closed issues labeled `security` +
`audit-2026-07` in the [issue tracker](https://github.com/ziradocs/toolchain/issues?q=label%3Aaudit-2026-07)
for what was found and fixed). A handful of lower-severity hardening items (dependency
governance, signed releases/SAST in CI) remain open (see the same label set).

## Development

### Build from source

Requires **Go 1.26.12+** (version floor for stdlib CVEs patched up to that release, see
`govulncheck.yml`). PDF generation and *offline* rendering modes require Chrome/Chromium (or use
`--install-chromium`).

```bash
# DocLang, documents (from the repo root)
cd doclang
go build -o doclang ./cmd/doclang
./doclang build ../examples/advanced_elements_test.doclang --output output
./doclang build report.md --format docx --toc --numbering
cd ..

# SlideLang, presentations (from the repo root)
cd slidelang
go build -o slidelang ./cmd/slidelang
./slidelang build ../examples/02_diagrams_and_charts/02_diagrams_and_charts_flex.slidelang
./slidelang build slides.slidelang --theme modern-blue --format html
cd ..
```

### Structure

```
core/               # Shared library
├── parser/         # Parsing of .slidelang / .doclang (+ mode selection)
├── ast/            # AST nodes (FrontMatter + []ContentBlock)
├── renderer/       # HTML/Markdown; Chromium fetchers; sanitizer
├── linter/ · diagnostics/ · config/ · util/
├── spec/           # Formal language spec + AST/JSON contract
└── internal/       # Not importable outside this module (see doc.go)
    ├── elements/       # Element types + parser registry (priority order)
    └── normalize/normalizer/  # Heuristic content normalization rules (no LLM)

slidelang/          # Presentations CLI (slide generator + modular CSS/JS + themes)
doclang/            # Documents CLI (uses renderer.GenerateDocumentHTML + DOCX/MD generators)
```

### Build and test

> Run Go commands inside each module: **`go build ./...` from the repo root fails**.
> `slidelang` and `doclang` require a published `core` release. To build them against your local
> `core`, add a `go.work` at the root (it is gitignored). See [`CONTRIBUTING.md`](CONTRIBUTING.md).

```bash
# Library (from the repo root)
cd core && go build ./... && go test ./... && cd ..

# CLIs (from the repo root)
cd slidelang  && go build -o slidelang ./cmd/slidelang && go test ./... && cd ..
cd doclang    && go build -o doclang   ./cmd/doclang   && go test ./... && cd ..

# A single test / a single package (inside a module, here core)
cd core
go test -run TestName ./parser/
go test -v -cover ./...
```

### Where changes go

- Parsing → `core/parser/`
- New element type → `core/internal/elements/` (+ register it in `common.go` + renderer)
- Rendering → `core/renderer/`
- Normalization rules → `core/internal/normalize/normalizer/rules/`
- CLI-specific logic → that CLI's `internal/` (not in `core`)

## Documentation

User-facing documentation lives at **[ziradocs.com/docs](https://ziradocs.com/docs/)**; this
repo keeps the formal spec and the developer/release docs.

- **[Language spec](core/spec/)**: formal DSL specification (v0.1), in-repo and authoritative.
- **[SlideLang docs](https://ziradocs.com/docs/slidelang/)** · **[DocLang docs](https://ziradocs.com/docs/doclang/overview/)**
- **[JSON/AST contract](https://ziradocs.com/docs/architecture/json-ast-contract/)** · **[Sanitization](https://ziradocs.com/docs/architecture/sanitization/)** · **[Offline rendering](https://ziradocs.com/docs/architecture/offline-rendering/)**
- **[Releasing](docs/developer/releasing.md)** · **[Contributing](CONTRIBUTING.md)**
- **[Backlog / open issues](https://github.com/ziradocs/toolchain/issues)**: bugs, security, features, refactors.

## License

See [LICENSE](LICENSE).
 
