import { defineCollection } from "astro:content";
import { glob } from "astro/loaders";
import { z } from "astro/zod";

/** Hand-written pages: src/content/docs/<tab>/<slug>.mdx, served at /<tab>/<slug>/. */
const docs = defineCollection({
  loader: glob({
    pattern: "**/*.mdx",
    base: "./src/content/docs",
    // The file path is the id ("design/index" → "design").
    generateId: ({ entry }) => entry.replace(/\.mdx$/, "").replace(/\/index$/, ""),
  }),
  schema: z
    .object({
      title: z.string(),
      description: z.string(),
      group: z.string().optional(),
      groupOrder: z.number().default(0),
      order: z.number().default(100),
      related: z.array(z.string()).optional(),
      toc: z.boolean().default(true),
    })
    .strict(),
});

/**
 * The eval records, plain Markdown written for GitHub: docs/runs.md and the
 * READMEs and results of docs/experiments. They have no frontmatter; titles come
 * from their first heading (src/lib/records.ts).
 */
const records = defineCollection({
  loader: glob({
    pattern: ["runs.md", "experiments/README.md", "experiments/*/README.md", "experiments/*/results.md"],
    base: ".",
    generateId: ({ entry }) => entry.replace(/\.md$/, ""),
  }),
  schema: z.object({}),
});

export const collections = { docs, records };
