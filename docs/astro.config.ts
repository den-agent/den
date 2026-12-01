import { fileURLToPath } from "node:url";
import { rehypeHeadingIds, unified } from "@astrojs/markdown-remark";
import mdx from "@astrojs/mdx";
import tailwindcss from "@tailwindcss/vite";
import { defineConfig } from "astro/config";
import { rehypeAssetFormat } from "./src/lib/markdown/rehype-asset-format";
import { rehypeBaseLinks } from "./src/lib/markdown/rehype-base-links";
import { rehypeHeadingAnchors } from "./src/lib/markdown/rehype-heading-anchors";
import { rehypeTableWrap } from "./src/lib/markdown/rehype-table-wrap";
import { remarkMermaid } from "./src/lib/markdown/remark-mermaid";
import { remarkRecords } from "./src/lib/markdown/remark-records";
import { codeFrameTransformer } from "./src/lib/markdown/shiki-code-frame";

// GitHub Pages serves the site at https://den-agent.github.io/harness/. `DOCS_BASE=/` serves it at the root.
const base = process.env.DOCS_BASE || "/harness";
const docsDir = fileURLToPath(new URL(".", import.meta.url)).replace(/\/$/, "");

export default defineConfig({
  site: "https://den-agent.github.io",
  base,
  trailingSlash: "ignore",
  build: { format: "directory" },
  integrations: [mdx()],
  markdown: {
    processor: unified({
      remarkPlugins: [[remarkRecords, { docsDir }], remarkMermaid],
      rehypePlugins: [
        rehypeHeadingIds,
        rehypeHeadingAnchors,
        rehypeAssetFormat,
        rehypeTableWrap,
        [rehypeBaseLinks, { base }],
      ],
    }),
    shikiConfig: {
      themes: { light: "github-light", dark: "github-dark-dimmed" },
      defaultColor: false,
      wrap: false,
      transformers: [codeFrameTransformer()],
    },
  },
  vite: {
    plugins: [tailwindcss()],
    // Mermaid is one large chunk, loaded only on pages that have a diagram.
    build: { chunkSizeWarningLimit: 3000 },
  },
});
