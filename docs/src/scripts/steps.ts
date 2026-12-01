/** Steps: tick a step off; the tick is remembered per page in this browser. */
const key = (index: number) => `docs-steps:${location.pathname}:${index}`;

function read(index: number): boolean {
  try {
    return localStorage.getItem(key(index)) === "1";
  } catch {
    return false;
  }
}

function write(index: number, done: boolean) {
  try {
    if (done) localStorage.setItem(key(index), "1");
    else localStorage.removeItem(key(index));
  } catch {
    /* storage unavailable: ticks last for this visit only */
  }
}

function render(root: HTMLElement, offset: number) {
  root.querySelectorAll<HTMLElement>("[data-step]").forEach((step, i) => {
    const done = read(offset + i);
    step.classList.toggle("is-done", done);
    const marker = step.querySelector<HTMLElement>("[data-step-marker]");
    marker?.setAttribute("aria-pressed", String(done));
    marker?.setAttribute("aria-label", `Mark step ${i + 1} as done`);
  });
}

export function initSteps() {
  let offset = 0;
  for (const root of document.querySelectorAll<HTMLElement>("[data-steps]")) {
    root.dataset.offset = String(offset);
    render(root, offset);
    offset += root.querySelectorAll("[data-step]").length;
  }
}

document.addEventListener("click", (event) => {
  const marker = (event.target as Element).closest("[data-step-marker]");
  const root = marker?.closest<HTMLElement>("[data-steps]");
  if (!marker || !root) return;
  const steps = [...root.querySelectorAll("[data-step]")];
  const index = steps.indexOf(marker.closest("[data-step]") as Element);
  const offset = Number(root.dataset.offset ?? 0);
  write(offset + index, !read(offset + index));
  render(root, offset);
});
