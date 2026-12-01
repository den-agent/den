import type { CollectionEntry } from "astro:content";
import type { Page } from "./pages";
import { findTab } from "./tabs";

/**
 * Pages made from the eval records (docs/runs.md, docs/experiments): written for
 * GitHub, without frontmatter. Their first heading becomes the title and
 * src/lib/markdown/remark-records.ts drops it from the body and fixes their links.
 */
type RecordEntry = CollectionEntry<"records">;

export const EXPERIMENTS_GROUP = { label: "Experiments", order: 900 };
export const RUNS_GROUP = { label: "Runs", order: 910 };

const heading = (entry: RecordEntry) => /^# (.+)$/m.exec(entry.body ?? "")?.[1]?.trim() ?? entry.id;
const status = (entry: RecordEntry) => /^Status: (.+)$/m.exec(entry.body ?? "")?.[1]?.trim();

export function recordPages(entries: RecordEntry[]): Page[] {
  const tab = findTab("eval");
  if (!tab) return [];
  const byId = new Map(entries.map((e) => [e.id, e]));
  const base = { tab, related: [], toc: true };
  const pages: Page[] = [];

  const runs = byId.get("runs");
  if (runs) {
    pages.push({
      ...base,
      slug: "runs",
      url: "/eval/runs/",
      title: heading(runs),
      navLabel: "All runs",
      description: "Every experiment and every recorded eval run, generated from docs/experiments.",
      group: RUNS_GROUP.label,
      groupOrder: RUNS_GROUP.order,
      order: 0,
      entry: runs,
    });
  }
  const about = byId.get("experiments/README");
  if (about) {
    pages.push({
      ...base,
      slug: "experiments",
      url: "/eval/experiments/",
      title: heading(about),
      navLabel: "About experiments",
      description: "What an experiment is, where its numbers live and how a run is recorded.",
      group: EXPERIMENTS_GROUP.label,
      groupOrder: EXPERIMENTS_GROUP.order,
      order: 0,
      entry: about,
    });
  }

  const folders = new Set(
    entries.map((e) => /^experiments\/([^/]+)\/(?:README|results)$/.exec(e.id)?.[1]).filter((f) => f !== undefined),
  );
  for (const folder of folders) {
    const readme = byId.get(`experiments/${folder}/README`);
    const results = byId.get(`experiments/${folder}/results`);
    const slug = `experiments/${folder}`;
    const url = `/eval/${slug}/`;
    if (readme) {
      // "# 0001 Tool lines show …"
      const match = /^(\d{4}) (.+)$/.exec(heading(readme));
      const number = match?.[1] ?? folder;
      const title = match?.[2] ?? heading(readme);
      const state = status(readme);
      pages.push({
        ...base,
        slug,
        url,
        title,
        navLabel: `${number} ${title}`,
        description: `Experiment ${number}${state ? `, ${state}` : ""}.`,
        group: EXPERIMENTS_GROUP.label,
        groupOrder: EXPERIMENTS_GROUP.order,
        order: Number(number) || 9999,
        entry: readme,
        extra: results,
      });
    } else if (results) {
      // A folder of runs that test no experiment, such as suite/.
      pages.push({
        ...base,
        slug,
        url,
        title: heading(results),
        description:
          folder === "suite"
            ? "Runs of the whole suite that test no single experiment."
            : `Runs recorded in docs/experiments/${folder}.`,
        group: RUNS_GROUP.label,
        groupOrder: RUNS_GROUP.order,
        order: 1,
        entry: results,
      });
    }
  }
  return pages;
}
