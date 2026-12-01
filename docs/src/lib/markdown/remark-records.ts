import { existsSync, statSync } from "node:fs";
import { dirname, join, posix, relative, sep } from "node:path";
import type { Heading, Link, Root, RootContent } from "mdast";
import { visit } from "unist-util-visit";
import { REPO } from "../site";

/** Repository files that have a page on the site (other than the records themselves). */
const PAGES: Record<string, string> = {
  "docs/eval.md": "/eval/",
  "ARCHITECTURE.md": "/design/",
};

/**
 * The eval records (docs/runs.md, docs/experiments/**.md) are written for GitHub.
 * On the site: the first `# heading` is the page title, so it leaves the body; an
 * experiment's `Status:` line moves to the page header; results.md headings go one
 * level down (they sit under a "Runs" heading); raw HTML such as `<names>` shows as
 * text; relative links point at the page, or at GitHub for files that are not pages.
 */
export function remarkRecords({ docsDir }: { docsDir: string }) {
  const repoDir = dirname(docsDir);
  return (tree: Root, file: { path?: string }) => {
    if (!file.path) return;
    const rel = relative(docsDir, file.path).split(sep).join("/");
    if (rel !== "runs.md" && !/^experiments\/.+\.md$/.test(rel)) return;

    const first = tree.children.findIndex((n) => n.type === "heading" && n.depth === 1);
    if (first >= 0) tree.children.splice(first, 1);
    const next = tree.children[first];
    if (rel.endsWith("/README.md") && next && isStatus(next)) tree.children.splice(first, 1);
    if (rel.endsWith("/results.md")) {
      visit(tree, "heading", (h: Heading) => {
        h.depth = Math.min(6, h.depth + 1) as Heading["depth"];
      });
    }
    visit(tree, "html", (node, index, parent) => {
      if (parent && index !== undefined) parent.children[index] = { type: "text", value: node.value } as never;
    });

    const fileDir = posix.dirname(`docs/${rel}`);
    visit(tree, "link", (link: Link) => {
      link.url = rewrite(link.url, fileDir, repoDir);
    });
  };
}

function isStatus(node: RootContent): boolean {
  if (node.type !== "paragraph") return false;
  const text = node.children[0];
  return text?.type === "text" && text.value.startsWith("Status:");
}

/** A link from a record at `fileDir` (repo-relative) to its site URL. */
function rewrite(url: string, fileDir: string, repoDir: string): string {
  if (/^[a-z][a-z0-9+.-]*:|^#|^\//i.test(url)) return url;
  const [pathPart = "", hash = ""] = url.split("#");
  const target = posix.normalize(posix.join(fileDir, pathPart)).replace(/\/+$/, "");
  const anchor = hash ? `#${hash}` : "";
  if (target.startsWith("..")) return url;

  if (PAGES[target]) return PAGES[target] + anchor;
  if (target === "docs/runs.md") return `/eval/runs/${anchor}`;
  if (target === "docs/experiments" || target === "docs/experiments/README.md") return `/eval/experiments/${anchor}`;
  const exp = /^docs\/experiments\/([^/]+)(?:\/(README|results)\.md)?$/.exec(target);
  if (exp) {
    const folder = exp[1] ?? "";
    const hasReadme = existsSync(join(repoDir, "docs/experiments", folder, "README.md"));
    const hasResults = existsSync(join(repoDir, "docs/experiments", folder, "results.md"));
    if (hasReadme || hasResults) {
      const runs = exp[2] === "results" && hasReadme ? "#runs" : "";
      return `/eval/experiments/${folder}/${anchor || runs}`;
    }
  }
  const full = join(repoDir, target);
  const kind = existsSync(full) && statSync(full).isDirectory() ? "tree" : "blob";
  return `${REPO}/${kind}/main/${target}${anchor}`;
}
