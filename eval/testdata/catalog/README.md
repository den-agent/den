# Real MCP catalogues

Each file is the `tools/list` of a public MCP server as published, used
by the large catalogue scenarios (`eval/catalog_scenarios_test.go`):
names, descriptions, schemas and annotations as the server gives them.
Only the eval's handlers are made up.

| File | Server | Version | License |
|---|---|---|---|
| `github.json` | github/github-mcp-server, every toolset in its README (tool snapshots in `pkg/github/__toolsnaps__`) | commit 0f01201 | [MIT](https://github.com/github/github-mcp-server/blob/main/LICENSE) |
| `sentry.json` | `@sentry/mcp-server` (getsentry/sentry-mcp) | 4.6.0 | [FSL-1.1-Apache-2.0](https://github.com/getsentry/sentry-mcp/blob/main/LICENSE.md) |
| `supabase.json` | `@supabase/mcp-server-supabase` (supabase-community/supabase-mcp) | 0.21.0 | [Apache-2.0](https://github.com/supabase-community/supabase-mcp/blob/main/LICENSE) |
| `playwright.json` | `@playwright/mcp` (microsoft/playwright-mcp) | 0.0.86 | [Apache-2.0](https://github.com/microsoft/playwright-mcp/blob/main/LICENSE) |
| `notion.json` | `@notionhq/notion-mcp-server` (makenotion/notion-mcp-server) | 2.6.1 | [MIT](https://github.com/makenotion/notion-mcp-server/blob/main/LICENSE) |

Each file is a part of its server and stays under the server's license,
linked above, not den's. Copyright notices: Copyright (c) 2025 GitHub;
Copyright 2008-2024 Functional Software, Inc. dba Sentry; Copyright (c)
2025 Notion Labs, Inc.; Supabase's and Microsoft's as their Apache 2.0
licenses give them. Sentry's license permits any use but a competing
commercial product (non-commercial research among them, as here) and
asks a copy keep its notice and a link to its terms.
