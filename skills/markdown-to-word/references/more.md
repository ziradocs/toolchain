# More options

Read only the part you need. The full list is in `doclang build --help`.

## Numbered sections

`--numbering` numbers the `#` headings only. When you write the document, use `#` for each section and set `numbering: true`. A file that has one `# Title` and `##` sections needs a copy with each heading one level up and the title in a front matter block. This script makes it (`<skill>` is the folder of this skill), and then numbers and table of contents are on by default:

```bash
mkdir -p build && awk -f <skill>/scripts/raise-headings.awk report.md > build/report.md &&
doclang build build/report.md --base-dir . --format docx --output . --default-lang en --log-level warn --fail-on-unavailable
```

`--base-dir` is the folder of the original file (`docs` for `docs/report.md`), where images and included files are looked for. Use `--toc=false` for no table of contents, and `--house-style` as usual. If the script stops, the file has something it does not handle: it says which line. Do not use it when the headings already have their own numbers (`## 1. Scope`): they would get two.

## Header with a logo

Add it to the block at the top of the document. The image is a local file, relative to the document.

```yaml
header:
  enabled: true
  logo: { source: "logo.png", alt: "Acme", height: "10mm", position: left }
  text: { right: "Confidential" }
  border: { enabled: true, color: "#CBD5E1", width: "1px", style: solid, position: bottom }
```

## The same header, footer and cover in many documents

Put them in a JSON file and pass it with `--house-style acme.json` (Word and PDF only). The `.md` files stay clean.

```json
{
  "header": { "logo": { "source": "logo.png", "alt": "Acme", "height": "10mm" }, "text": { "right": "{{title}}" } },
  "footer": { "notice": "Confidential", "page_numbers": { "enabled": true, "format": "Page {{current}} of {{total}}", "position": "right" } },
  "cover": { "page": "own", "subtitle": "{{subtitle}}", "fields": [ { "label": "Client", "value": "{{client}}" } ] }
}
```

The cover is drawn only when the document gives a value to one of its variables:

```yaml
variables:
  subtitle: "Phase 1"
  client: "Northwind"
```

`logo.source` is relative to the document. An unknown key is an error. It needs DocLang 2.78 or later.

## Themes

`--theme` takes `professional` (default), `academic`, `technical` or `page-view`. `theme:` at the top of the document does the same.

## Fonts

`--embed-fonts` puts the fonts in the Word file, for readers who do not have them. The file grows.

## Map

It downloads map tiles when it builds, so it needs the network.

```markdown
<<map>>
  type: world
  zoom: 2
  center: 20, -40
  markers:
    - lat: 19.43
      lng: -99.13
      label: "Mexico City"
```

## One document from several files

`@include chapters/intro.md` on its own line, outside a code block. The path must be inside the folder of the main document.

## Repeated values

Declare `variables:` at the top and write `{{name}}` in the text.
