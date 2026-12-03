---
name: nested-metadata
description: Metadata with lists and maps in it, as many published skills have.
metadata:
  author: Acme
  priority: 8
  docs:
    - https://example.com/docs
  openclaw:
    os: [darwin, linux]
  requires:
    bins:
      - jq
    env:
      - ACME_TOKEN
---
Body.
