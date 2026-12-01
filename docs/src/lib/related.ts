import { type Page, routeKey } from "./pages";

export interface PageLink {
  url: string;
  title: string;
  crumb: string;
}

export function toLink(page: Page): PageLink {
  const crumb = page.slug && page.group !== page.tab.label ? `${page.tab.label} / ${page.group}` : page.tab.label;
  return { url: page.url, title: page.title, crumb };
}

/** Pages listed in the frontmatter `related` field. An unknown URL fails the build. */
export function relatedLinks(pages: Page[], page: Page): PageLink[] {
  const byKey = new Map(pages.map((p) => [routeKey(p.url), p]));
  return page.related.flatMap((url) => {
    const target = byKey.get(routeKey(url));
    if (!target) throw new Error(`${page.url}: related "${url}" is not a page`);
    return target.url !== page.url ? [toLink(target)] : [];
  });
}
