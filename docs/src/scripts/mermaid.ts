/**
 * Renders ```mermaid figures (see src/lib/markdown/remark-mermaid.ts). Mermaid is loaded
 * only on pages that have a diagram, and every diagram is drawn again when the theme flips,
 * because Mermaid bakes its colours into the SVG.
 */
type Mermaid = typeof import("mermaid").default;

// The prebuilt bundle carries its own copy of langium's dependencies. The package entry
// would resolve them from node_modules, where @astrojs/check hoists an incompatible
// vscode-jsonrpc.
const load = () =>
  // @ts-expect-error the bundle ships no type declarations; the type comes from the package entry
  import("mermaid/dist/mermaid.esm.min.mjs").then((m: { default: Mermaid }) => m.default);

let mermaid: Promise<Mermaid> | undefined;
let run = 0;

function token(style: CSSStyleDeclaration, name: string): string {
  return style.getPropertyValue(name).trim();
}

function themeVariables() {
  const s = getComputedStyle(document.documentElement);
  const node = token(s, "--diagram-node");
  const line = token(s, "--diagram-line");
  const text = token(s, "--diagram-text");
  const edge = token(s, "--diagram-edge");
  const store = token(s, "--diagram-store");
  const note = token(s, "--diagram-note");
  const noteLine = token(s, "--diagram-note-line");
  const page = token(s, "--bg-page");
  return {
    fontFamily: '"IBM Plex Sans Variable", ui-sans-serif, system-ui, sans-serif',
    fontSize: "14px",
    background: page,
    // Flat boxes: no shadows or gradients.
    dropShadow: "none",
    useGradient: false,
    primaryColor: node,
    primaryBorderColor: line,
    primaryTextColor: text,
    secondaryColor: store,
    secondaryBorderColor: line,
    secondaryTextColor: text,
    tertiaryColor: store,
    tertiaryBorderColor: line,
    tertiaryTextColor: text,
    lineColor: edge,
    textColor: text,
    mainBkg: node,
    nodeBorder: line,
    nodeTextColor: text,
    clusterBkg: store,
    clusterBorder: line,
    titleColor: text,
    edgeLabelBackground: page,
    // sequenceDiagram
    actorBkg: node,
    actorBorder: line,
    actorTextColor: text,
    actorLineColor: edge,
    signalColor: text,
    signalTextColor: text,
    labelBoxBkgColor: store,
    labelBoxBorderColor: line,
    labelTextColor: text,
    loopTextColor: text,
    noteBkgColor: note,
    noteBorderColor: noteLine,
    noteTextColor: text,
    activationBkgColor: store,
    activationBorderColor: line,
    sequenceNumberColor: token(s, "--on-brand"),
    // stateDiagram-v2
    labelColor: text,
    altBackground: store,
    compositeBackground: page,
    compositeTitleBackground: store,
    compositeBorder: line,
    stateBkg: node,
    stateBorder: line,
    stateLabelColor: text,
    transitionColor: edge,
    transitionLabelColor: text,
    specialStateColor: edge,
    innerEndBackground: edge,
  };
}

async function renderAll() {
  const figures = [...document.querySelectorAll<HTMLElement>("[data-diagram]")];
  if (figures.length === 0) return;
  mermaid ??= load();
  // Mermaid sizes boxes from measured text: measure with the site font, not a fallback.
  await Promise.all([document.fonts.load('14px "IBM Plex Sans Variable"'), document.fonts.ready]).catch(
    () => undefined,
  );
  const m = await mermaid;
  const pass = ++run;
  m.initialize({
    startOnLoad: false,
    theme: "base",
    themeVariables: themeVariables(),
    securityLevel: "strict",
    flowchart: { curve: "basis", padding: 14, nodeSpacing: 36, rankSpacing: 44, htmlLabels: true },
    sequence: { actorMargin: 56, boxMargin: 8, mirrorActors: false, showSequenceNumbers: true },
    state: { padding: 10 },
  });
  for (const [i, figure] of figures.entries()) {
    const source = figure.querySelector<HTMLElement>("[data-diagram-src]")?.textContent ?? "";
    try {
      const { svg } = await m.render(`diagram-${pass}-${i}`, source);
      if (pass !== run) return;
      let canvas = figure.querySelector<HTMLElement>(".diagram-canvas");
      if (!canvas) {
        canvas = document.createElement("div");
        canvas.className = "diagram-canvas";
        figure.prepend(canvas);
      }
      canvas.innerHTML = svg;
      // Phones show the diagram at its natural width and scroll it (src/styles/diagram.css).
      const drawn = canvas.querySelector("svg");
      if (drawn?.style.maxWidth) canvas.style.setProperty("--natural-w", drawn.style.maxWidth);
      figure.dataset.rendered = "";
    } catch (error) {
      console.error("diagram failed to render", error);
    }
  }
}

new MutationObserver(() => void renderAll()).observe(document.documentElement, {
  attributes: true,
  attributeFilter: ["data-theme"],
});

export function initDiagrams() {
  void renderAll();
}
