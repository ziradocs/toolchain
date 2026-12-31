# Agent skills

Skills for coding agents that read the `SKILL.md` format, such as Claude Code and Codex.

| Skill | What it does |
|---|---|
| [`markdown-to-word`](markdown-to-word/SKILL.md) | Makes a Word file or a PDF from Markdown with `doclang`: diagrams, charts, tables, cover, table of contents and page numbers. |

It needs [`doclang`](../README.md) 2.78 or later in the `PATH`. Copy the folder into the project where you write the documents:

```bash
mkdir -p my-project/.claude/skills my-project/.agents/skills
cp -r skills/markdown-to-word my-project/.claude/skills/   # Claude Code
cp -r skills/markdown-to-word my-project/.agents/skills/   # Codex
```

Then ask for the document as usual, for example "turn report.md into a Word file with page numbers". The agent picks the skill on its own.
