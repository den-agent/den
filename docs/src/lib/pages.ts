import { type CollectionEntry, getCollection } from "astro:content";
import { recordPages } from "./records";
import { TABS, type Tab } from "./tabs";

export type DocEntry = CollectionEntry<"docs">;
export type RecordEntry = CollectionEntry<"records">;

/** One routed page: a hand-written MDX page or an eval record. */
export interface Page {
  tab: Tab;
  /** Path inside the tab: "" for the tab landing, "experiments/0001-tool-line-hints". */
  slug: string;
  /** Root-relative URL with a trailing slash: "/eval/runs/". */
  url: string;
  title: string;
  /** Shorter text for the left nav; the title when unset. */
  navLabel?: string;
  description: string;
  group: string;
  groupOrder: number;
  order: number;
  related: string[];
  toc: boolean;
  entry: DocEntry | RecordEntry;
  /** Rendered below the entry under a "Runs" heading: an experiment's results.md. */
  extra?: RecordEntry;
}

export interface NavGroup {
  label: string;
  order: number;
  pages: Page[];
}

export const pageUrl = (tab: string, slug: string) => (slug ? `/${tab}/${slug}/` : `/${tab}/`);

let cache: Page[] | undefined;

export async function getPages(): Promise<Page[]> {
  if (cache) return cache;
  const pages: Page[] = [];
  for (const entry of await getCollection("docs")) {
    const [tabId, ...rest] = entry.id.split("/");
    const tab = TABS.find((t) => t.id === tabId);
    if (!tab) throw new Error(`${entry.filePath}: "${tabId}" is not a tab (src/lib/tabs.ts)`);
    const slug = rest.join("/");
    const d = entry.data;
    pages.push({
      tab,
      slug,
      url: pageUrl(tab.id, slug),
      title: d.title,
      description: d.description,
      group: d.group ?? tab.label,
      groupOrder: d.groupOrder,
      order: d.order,
      related: d.related ?? [],
      toc: d.toc,
      entry,
    });
  }
  pages.push(...recordPages(await getCollection("records")));
  cache = pages;
  return pages;
}

/** Frontmatter order; a tab landing first among equals. */
export function sortPages(a: Page, b: Page): number {
  return (
    a.groupOrder - b.groupOrder ||
    a.order - b.order ||
    Number(b.slug === "") - Number(a.slug === "") ||
    a.title.localeCompare(b.title)
  );
}

/** Left-nav groups of one tab. */
export function navFor(pages: Page[], tabId: string): NavGroup[] {
  const groups = new Map<string, NavGroup>();
  for (const page of pages.filter((p) => p.tab.id === tabId).sort(sortPages)) {
    const group = groups.get(page.group) ?? { label: page.group, order: page.groupOrder, pages: [] };
    group.pages.push(page);
    groups.set(page.group, group);
  }
  return [...groups.values()].sort((a, b) => a.order - b.order);
}

/** A URL without its hash and trailing slash, to compare routes. */
export const routeKey = (url: string) => (url.split("#")[0] ?? url).replace(/\/+$/, "") || "/";
