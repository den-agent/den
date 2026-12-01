export type TabId = "start" | "guides" | "design" | "api" | "operations" | "eval";

export interface Tab {
  id: TabId;
  label: string;
  /** One sentence on the home page. */
  blurb: string;
}

/** Top tabs, in order. Each is a folder under src/content/docs/. */
export const TABS: Tab[] = [
  { id: "start", label: "Get started", blurb: "Run den, connect a model and give the agent its first API." },
  {
    id: "guides",
    label: "Guides",
    blurb: "Write tools, skills and instructions that models use well, and call den from any language.",
  },
  { id: "design", label: "Design", blurb: "How the harness is built: the loop, the sandbox, tool sources and skills." },
  { id: "api", label: "API", blurb: "The HTTP API a product calls to start turns, stream them and answer tool calls." },
  { id: "operations", label: "Operations", blurb: "Deploy, configure and watch den in production." },
  {
    id: "eval",
    label: "Evaluation",
    blurb: "The eval suite, the experiments behind each change and every recorded run.",
  },
];

export function findTab(id: string): Tab | undefined {
  return TABS.find((tab) => tab.id === id);
}
