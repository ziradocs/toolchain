---
name: markdown-to-word
description: Makes a finished Word file (.docx) or PDF from Markdown with the doclang CLI, including Mermaid diagrams, charts, tables, callouts, a table of contents and page numbers. Use it when the user wants a Word document or a PDF from a .md file or from content you will write (report, proposal, spec, minutes, manual), and to change a document made this way. Not for editing an existing .docx, tracked changes or filling in a Word template.
license: Apache-2.0
---

# Markdown to Word

The Markdown file is the source and `doclang` makes the Word file. Do not write python-docx, docx.js or OOXML code.

## Before you build

A build replaces the `.docx` (or the `.pdf`, with `--format pdf`) with the name of the `.md`, and a failed build deletes it. If that file already exists and you did not make it, use another `--output` folder or ask the user.

## Convert a file that already exists

Do not print or rewrite the file: plain Markdown builds as it is, and its content does not have to pass through you.

```bash
grep -niE '\[\^[^]]+\]|\$[^$ ]([^$]*[^$ ])?\$|\\[([]|</?(table|div|span|p|a|b|i|strong|em|font|h[1-6]|ul|ol|li|hr|center|img|picture|video|details|summary)[ />]|!\[[^]]*\]\(https?:' report.md
doclang build report.md --format docx --output . --default-lang en --log-level warn --fail-on-unavailable
```

The build writes `report.docx`. Pass the language of the text (`en`, `es-MX`, `pt-BR`): the default is Spanish. Options:

- Table of contents: `--toc`. US paper: `--default-page-size Letter`. PDF: `--format pdf`.
- Page numbers: save `{ "footer": { "page_numbers": { "enabled": true, "format": "Page {{current}} of {{total}}", "position": "right" } } }` as `style.json` and add `--house-style style.json`.
- Numbered sections: read "Numbered sections" in [references/more.md](references/more.md).

`grep` lists what Word would show as plain text or leave out: footnotes, inline formulas, HTML tags and images from a URL. Ignore matches that are code or prices. If there are real ones, fix those lines in a copy or tell the user. An image from a URL stops the build: download it and link the local file.

If the file starts with its own `---` block, add `mode: flex` to that block in a copy, `build/report.md`, plus `toc: false` and `numbering: false` unless the user wants them. Build the copy with `--base-dir` and the folder of the original file (`.` for `report.md`, `docs` for `docs/report.md`): images and included files are looked for there.

Tell the user the command you used, so that the next build keeps the same options.

## Write a new document

Write the content once in a `.md` file and build it with `doclang build` as above. Start with this block and keep only the keys you need:

```markdown
---
# Build: doclang build proposal.md --format docx --output . --log-level warn --fail-on-unavailable
mode: flex
title: "Migration proposal"
author: "Ana Ruiz"
date: "2026-03-14"
lang: en
page: Letter      # or A4
toc: false        # on by default with this block; keep it for 5 pages or more
numbering: false  # on by default with this block; numbers the sections
footer:
  enabled: true
  text: { left: "Acme" }
  page_numbers: { enabled: true, format: "Page {{current}} of {{total}}", position: right }
---

# Summary
```

The block draws the title, author and date, so do not repeat the title as a heading. The `# Build:` comment is the exact command for this file: keep it current, so that the next change needs no guessing. Use `#` for each section and `##` inside it. Besides normal Markdown (tables, task lists, code, links, local images) you have:

- Diagram: a ` ```mermaid ` block.
- Callout: a `::: info Title` line, the text, and a `:::` line. Kinds: `info`, `tip`, `success`, `warning`, `danger`.
- Formula: LaTeX between two `$$` lines.
- Chart (`bar`, `line`, `pie`, `doughnut`, `radar`), with no closing tag and a blank line after it:

```markdown
<<chart: bar>>
  title: "Hours per week"
  data: [
    ["Jan", 45, 32],
    ["Feb", 52, 38]
  ]
  series: ["Before", "After"]
```

For a formal document with its own cover page, save this as `cover.json` and add `--house-style cover.json` to the command. The values come from `variables:` in the block above (`variables: { subtitle: "Phase 1", client: "Northwind" }`):

```json
{ "cover": { "page": "own", "subtitle": "{{subtitle}}", "fields": [ { "label": "Client", "value": "{{client}}" } ] } }
```

## Change a document

If there is a `.md` with the name of the `.docx`, it is the source: find the lines with `grep -n`, edit them there and run its `# Build:` command. Do not unpack or edit the `.docx`. If the `.docx` is newer than the `.md`, someone may have edited it in Word and the build would lose those edits: ask first. A small text change needs no look at the pages.

## Finish

If the build prints nothing, it worked. An `Error:` or `WARNING` names the line to fix. When you wrote charts, diagrams or wide tables, look at them once if the tools are there, opening only the pages that have them, all in one step: `d=$(mktemp -d) && soffice --headless --convert-to pdf --outdir "$d" report.docx && pdftoppm -r 50 -png "$d/report.pdf" "$d/page" && ls "$d"`.

Tell the user where the `.docx` and the `.md` are and that later changes go in the `.md`. With a table of contents, Word asks to update the fields when it opens the file: accepting fills in its page numbers.

## When something is missing

- `doclang` is not installed, or `--house-style` is an unknown flag (it needs 2.78 or later): ask before installing it, with `brew install ziradocs/tap/doclang` or a binary for Linux, macOS or Windows from https://github.com/ziradocs/toolchain/releases.
- Diagrams, formulas, radar charts and PDF need Chrome, Chromium or Edge. If there is none, ask, then add `--install-chromium`. If the error is `chrome failed to start`, your sandbox is blocking it: run the same command outside the sandbox, asking for permission if needed. Do not redraw the diagram with another tool.
- Logo, header, other themes, maps or shared files: read [references/more.md](references/more.md).
