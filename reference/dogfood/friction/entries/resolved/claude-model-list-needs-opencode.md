---
title: "The Claude model list needs opencode"
description: "The picker took the Claude models from the opencode/claude-* rows of opencode models, so with no such row the Claude list failed and the user typed the model"
status: "Resolved 2026-12-06"
opened: 2026-12-06
decision: "Each harness profile asks its own CLI for its models (Profile.Models): claude answers one initialize control request, codex answers model/list of codex app-server, and pi prints pi --list-models; hive runs no opencode command"
---

**Issue:** The model step of bare `hive` took the Claude list from `opencode
models`: each `opencode/claude-*` row, with no prefix. That list is the
catalogue of opencode, not the models of the Claude account. When opencode
prints no such row, or opencode is not installed, the Claude list fails.

**Summary:** On 2026-12-06 `opencode models` printed no `opencode/claude-*`
row. The picker logged `opencode models: no models for claude` at least 8 times in
`~/.hive/logs/2026-12-06.jsonl`, and the user typed the model each time.

**Reproduction steps:**
1. Use an `opencode` whose `opencode models` prints no `opencode/claude-*` row, or remove `opencode` from `PATH`.
2. Run bare `hive`, select claude, and press Enter.
3. The model step shows `! model list unavailable` with the cause `opencode models: no models for claude`.
