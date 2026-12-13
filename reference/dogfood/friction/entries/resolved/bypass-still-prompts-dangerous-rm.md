---
title: "Claude Code in bypass mode still asks before a dangerous rm"
description: "A Claude agent that runs rm on a variable path stops at a dialog despite --dangerously-skip-permissions"
status: "Resolved 2026-12-13"
opened: 2026-10-19
decision: "Keep the Claude warning and the current trust settings. Use literal paths or quoted variables guarded against empty values for cleanup. Both forms avoided the warning in the recorded runs."
---

**Issue:** Hive starts Claude Code with `--dangerously-skip-permissions`.
Claude Code can still show the dialog
"Dangerous rm operation on possibly-empty variable path" for commands such as
`rm -rf $S/*`. The dialog denies the command by itself after about two minutes.
While the dialog is open, herdr reports the agent as `blocked`.
At the time, `hive agent send` refused the message with "agent N is blocked
by a dialog". It now writes to the [Claude inbox](send-blocked-by-dialog.md).
Claude queues the message until the dialog closes. If the dialog stays open,
`--wait` reports `partial` with status `blocked`.

**Summary:** From 2026-10-19 to 2026-10-27, Claude agents hit this dialog more
than 15 times, in hive and stenographer tasks. The commands were `rm -rf $S/*`,
`rm -f $S/*.txt`, `rm -f -- "$S"/*.txt`, and `rm -rf $S/$r-wt`. The dialog also
held commits and pushes that agents chained in the same command. Rules in briefs
did not stop the pattern. A manager declined the dialog with
`herdr pane send-keys PANE esc` and then `enter`. The key name `Return` did not
register. Commands with literal paths or `"${VAR:?}"` did not show the dialog.

**Reproduction steps (historical):**
1. A Claude agent started by `hive agent spawn` tried to remove files under
   a possibly empty variable path.
2. Claude Code showed the dangerous rm dialog. `hive agent list` showed
   the agent as `blocked`.
