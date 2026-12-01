# den docs

The documentation site, served at <https://den-agent.github.io/harness/>.
It is an Astro site in this folder: MDX pages, Tailwind, search by Pagefind.
The Go test and the eval records here (`runs_test.go`, `runs.md`,
`experiments/`) are also pages of the site.

## Run

```bash
cd docs
bun install
bun run dev        # http://localhost:4321/harness/ (search needs a build first)
bun run build      # astro build + Pagefind index → dist/
bun run preview    # serves dist/
bun run check      # astro check (types, MDX)
bun run lint       # Biome
```

`DOCS_BASE=/ bun run build` builds for the root of a domain instead of `/harness`.

## Write a page

A page is `src/content/docs/<tab>/<slug>.mdx`, served at `/<tab>/<slug>/`;
`index.mdx` is the tab's landing page. The tabs are `start`, `design`, `api`,
`operations` and `eval` (`src/lib/tabs.ts`).

```mdx
---
title: The agent loop          # required
description: One sentence.     # required
group: Flows                   # left-nav group; default: the tab's name
groupOrder: 10                 # group position in the nav; default 0
order: 2                       # position in the group; default 100
related: ["/design/sandbox/"]  # "Related" links beside the page
toc: false                     # hide "On this page"; default true
---
```

Write links root-relative (`/design/sandbox/`), as if the site owned `/`; the
base is added at build time. A `related` URL that is not a page fails the build.

The eval records need no frontmatter: `runs.md` is `/eval/runs/`,
`experiments/README.md` is `/eval/experiments/` and each
`experiments/<folder>/README.md` is `/eval/experiments/<folder>/` with its
`results.md` below it. Their first `# heading` is the title, and their links
to each other are rewritten to the pages (`src/lib/markdown/remark-records.ts`).
In the Evaluation nav they sit in the groups "Experiments" (`groupOrder` 900)
and "Runs" (910).

## Components

MDX pages use these without an import:

| Component | Use |
|---|---|
| `<Callout type="note\|tip\|warning\|danger" title?>` | A boxed remark. |
| `<Steps>` + `<Step title>` | A numbered procedure. |
| `<Tabs labels={[…]}>` + `<Tab>` | Alternatives, one `<Tab>` per label, in order. |
| `<Cards cols={2\|3}>` + `<Card title href>` | Links with one line each. |
| `<Accordion title open?>`, `<AccordionGroup>` | Collapsed detail. |
| `<Kbd>` | A key. |
| `<DoDont do={[…]} dont={[…]} doTitle? dontTitle?>` | Two lists; `` `code` `` allowed. |
| `<Statuses items={[{ name, desc, tone? }]}>` | Named states; tone `brand`, `accent`, `info`, `feature`, `warning`, `danger`, `neutral`. |
| `<Sequence actors steps caption?>` | A sequence diagram in HTML, below. |

`<Sequence>` takes `actors: { id, label, note? }[]` and
`steps: { from, to, label, detail?, back? }[]`. `back: true` draws a dashed
reply, `detail` is one short line (`` `code` `` allowed), and a step with
`from` equal to `to` is a loop on that actor. Below 640px it becomes a
numbered list.

A fenced block in `mermaid` is drawn in the site's colours and redrawn when
the theme changes (flowchart, sequenceDiagram and stateDiagram-v2 are styled);
`title="…"` adds a caption. Other fenced blocks get a copy button, and
`title="…"` a header bar. Tables scroll on narrow screens.

## Deploy

`.github/workflows/docs.yml` builds the site on every pull request that
touches `docs/` and deploys it to GitHub Pages on a push to main. The
repository's Pages source must be set to "GitHub Actions".
