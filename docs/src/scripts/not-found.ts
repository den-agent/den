import { stripBase, withBase } from "../lib/base";
import { loadPagefind, searchPages } from "./search/pagefind";
import { toHits } from "./search/results";

/** 404: show the broken path and the three pages whose content best matches the words in it. */
export async function guessPages() {
  const route = stripBase(location.pathname);
  const path = document.querySelector("[data-404-path]");
  if (path) path.textContent = location.pathname;

  const words = route
    .split("/")
    .filter((part) => part && part !== "404")
    .slice(-2)
    .join(" ")
    .replace(/[-_.]+/g, " ")
    .replace(/\b(html?|mdx?|index|readme)\b/gi, " ")
    .trim();
  const list = document.querySelector<HTMLElement>("[data-404-guesses]");
  const template = document.querySelector<HTMLTemplateElement>("template[data-404-guess]");
  if (!words || !list || !template) return;

  const api = await loadPagefind();
  if (!api) return;
  const hits = toHits(await searchPages(api, words, 3));
  list.replaceChildren(
    ...hits.map((hit) => {
      const node = template.content.firstElementChild?.cloneNode(true) as HTMLAnchorElement;
      node.href = withBase(hit.url);
      const title = node.querySelector("[data-guess-title]");
      const crumb = node.querySelector("[data-guess-crumb]");
      if (title) title.textContent = hit.title;
      if (crumb) crumb.textContent = hit.crumb;
      return node;
    }),
  );
}
