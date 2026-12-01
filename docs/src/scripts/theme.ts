/** System / Light / Dark theme, saved in this browser. */
type Pref = "system" | "light" | "dark";

const KEY = "docs-theme";
const ORDER: Pref[] = ["system", "light", "dark"];
const media = matchMedia("(prefers-color-scheme: dark)");

export function currentPref(): Pref {
  const value = document.documentElement.dataset.themePref;
  return value === "light" || value === "dark" ? value : "system";
}

function resolve(pref: Pref): "light" | "dark" {
  return pref === "dark" || (pref === "system" && media.matches) ? "dark" : "light";
}

function apply(pref: Pref) {
  const root = document.documentElement;
  root.dataset.theme = resolve(pref);
  root.dataset.themePref = pref;
  try {
    localStorage.setItem(KEY, pref);
  } catch {
    /* private mode: the choice lasts for this page only */
  }
  syncControls();
}

export function syncControls() {
  const pref = currentPref();
  for (const button of document.querySelectorAll<HTMLElement>("[data-theme-set]")) {
    button.setAttribute("aria-pressed", String(button.dataset.themeSet === pref));
  }
  for (const button of document.querySelectorAll<HTMLElement>("[data-theme-cycle]")) {
    button.setAttribute("aria-label", `Theme: ${pref}`);
    button.setAttribute("title", `Theme: ${pref} (system, light, dark)`);
  }
}

document.addEventListener("click", (event) => {
  const target = event.target as Element;
  const cycle = target.closest("[data-theme-cycle]");
  if (cycle) {
    const next = ORDER[(ORDER.indexOf(currentPref()) + 1) % ORDER.length] ?? "system";
    apply(next);
    return;
  }
  const set = target.closest<HTMLElement>("[data-theme-set]");
  if (set) apply(set.dataset.themeSet as Pref);
});

media.addEventListener("change", () => {
  if (currentPref() === "system") apply("system");
});
