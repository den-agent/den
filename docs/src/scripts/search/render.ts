import { withBase } from "../../lib/base";
import { type Hit, highlight } from "./results";

export interface Scope {
  id: string;
  label: string;
}

const escapeAttr = (text: string) => text.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`);

function item(opts: {
  url: string;
  title: string;
  crumb: string;
  excerpt: string;
  query: string;
  sub?: boolean;
}): string {
  return `<a href="${escapeAttr(withBase(opts.url))}" class="search-item${opts.sub ? " search-item-sub" : ""}" role="option" data-search-option data-search-result>
    <span class="flex-1 min-w-0">
      <span class="search-item-title"><span>${highlight(opts.title, opts.query)}</span></span>
      ${opts.crumb ? `<span class="search-item-crumb">${highlight(opts.crumb, opts.query)}</span>` : ""}
      ${opts.excerpt ? `<span class="search-item-excerpt search-excerpt">${opts.excerpt}</span>` : ""}
    </span>
  </a>`;
}

/** Results grouped by tab, each page followed by up to two matching headings. */
export function renderHits(hits: Hit[], scopes: Scope[], query: string): string {
  // Tabs appear in the order of their best-ranked hit.
  const rank = (id: string) => hits.findIndex((h) => h.section === id);
  return scopes
    .filter((scope) => rank(scope.id) >= 0)
    .sort((a, b) => rank(a.id) - rank(b.id))
    .map((scope) => {
      const rows = hits
        .filter((h) => h.section === scope.id)
        .flatMap((hit) => [
          item({ url: hit.url, title: hit.title, crumb: hit.crumb, excerpt: hit.excerpt, query }),
          ...hit.subs.map((sub) => item({ ...sub, crumb: "", query, sub: true })),
        ]);
      return `<p class="search-group">${escapeAttr(scope.label)}</p>${rows.join("")}`;
    })
    .join("");
}

export function renderRecent(recent: string[]): string {
  return recent
    .map(
      (
        q,
      ) => `<button type="button" class="search-item search-item-compact" role="option" data-search-option data-recent="${escapeAttr(q)}">
      <span class="flex-1 text-left text-[14px] text-body truncate">${escapeAttr(q)}</span>
      <span class="search-item-remove" role="button" aria-label="Remove" data-recent-remove="${escapeAttr(q)}">remove</span>
    </button>`,
    )
    .join("");
}
