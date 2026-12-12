---
title: "Agents make scratch directories and workspaces in places the user did not approve"
description: "The guide had no rule for scratch files or agent places, so agents made ~/stenographer-acceptance and started agents there with --directory, each in its own top-level workspace"
status: "Resolved 2026-11-12"
opened: 2026-11-12
decision: "Spawn and bare hive create <home>/tmp/<project>/ and set HIVE_TMP to it; guide note 10 tells agents to put scratch files below $HIVE_TMP, to use their workspace or --branch scratch/NAME, and to ask the user before they use another place. Since 2026-12-12, spawn --directory on a directory with no workspace opens a tab in the workspace of the caller pane, also for a caller with no hive record, fails when herdr does not know that pane, and creates a workspace only for a caller with no herdr pane"
---

**Issue:** The startup guide had no rule for the place of scratch files or for
the place of an agent. Hive gave an agent no scratch directory. An agent that
needed a directory for its work made one where it chose, and `spawn
--directory` with a plain directory outside the repository gave each such
directory its own top-level herdr workspace.

**Summary:** Agents of the stenographer project made the directory
`~/stenographer-acceptance` and started agents in it with `hive agent spawn
--directory`. The user did not approve that path. Each plain directory gave a
separate top-level herdr workspace.

**Reproduction steps:**
1. Give an agent work that needs a directory of scratch files, with no place named in its brief.
2. The agent makes a directory of its choice, for example below `~`, and runs `hive agent spawn --directory` with it.
3. Herdr shows a new top-level workspace for that directory.

**Recurrence on 2026-12-12:** A session that USER started with `claude`, and
not with `hive`, had no guide, so note 10 did not reach it. Its pane had no
hive record. It ran `hive agent spawn --directory
/tmp/claude-1000/s/660226243037/scratchpad/world-redesign` for the agent
`world-astra-2`. No workspace was open on that directory and no pane had its
shell there, so hive made the top-level workspace "world-redesign" (log
`~/.hive/logs/2026-12-12.jsonl`, request `r-84e3d84a`). The guide rule
alone cannot stop this, so the fix is a rule in the code: for a directory with
no workspace, spawn opens the tab in the workspace of the caller pane, and
makes a workspace only for a caller with no herdr pane.
