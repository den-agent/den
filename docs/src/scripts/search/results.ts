import type { PagefindData } from "./pagefind";

export interface Hit {
  url: string;
  section: string;
  title: string;
  crumb: string;
  excerpt: string;
  subs: { title: string; url: string; excerpt: string }[];
}

/** Turn Pagefind pages into hits, each with up to two matching headings. */
export function toHits(data: PagefindData[]): Hit[] {
  return data.map((page) => ({
    url: page.url,
    section: page.filters.section?.[0] ?? "",
    title: page.meta.title ?? page.url,
    crumb: page.meta.crumb ?? "",
    excerpt: page.excerpt,
    subs: page.sub_results
      .filter((s) => s.url.includes("#") && s.title !== page.meta.title)
      .slice(0, 2)
      .map((s) => ({ title: s.title, url: s.url, excerpt: s.excerpt })),
  }));
}

const escapeHtml = (text: string) => text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

/** Escape `text` and wrap query words in <mark class="hl">. */
export function highlight(text: string, query: string): string {
  const words = query
    .trim()
    .split(/\s+/)
    .filter((w) => w.length > 1)
    .map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  if (words.length === 0) return escapeHtml(text);
  // split() with a capture group puts the matches at odd indexes.
  return text
    .split(new RegExp(`(${words.join("|")})`, "giu"))
    .map((part, i) => (i % 2 ? `<mark class="hl">${escapeHtml(part)}</mark>` : escapeHtml(part)))
    .join("");
}
