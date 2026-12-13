# Friction log

This folder records each bug, missing capability, and workaround that an agent
finds when it uses hive, herdr, or a harness. The section "Friction log" in
`AGENTS.md` gives the procedure. `_template.md` gives the fields of an entry.

Each entry has one line in this file, under `## Open` or `## Resolved`:
`- [TITLE](entries/SLUG.md) — DESCRIPTION`. The title and the description are
the same as in the frontmatter of the entry. `friction_test.go` fails when this
file and the entry files do not agree.

The entries from before the teardown are at the tag `pre-teardown`, below
`reference/dogfood/friction/`.

## Open

- [A Codex spawn in an untrusted Git directory stops at the trust dialog](entries/codex-spawn-stops-at-trust-dialog.md) — Codex shows its folder trust dialog in a Git repository with no saved trust, and hive has no per-process trust method
- [A message to a Claude coordinator can be lost with outcome ok](entries/send-lost-after-session-change.md) — hive agent send writes to the inbox socket and reports ok, but after the Claude session changed in the same process no message appeared
- [The old ID of a moved pane stops working after a herdr restart](entries/moved-pane-id-lost-after-restart.md) — herdr resolves the ID of a pane before a pane.move only until the server restarts, so a hive record of a moved agent then shows the agent as gone
- [A Claude agent that herdr resumes can lack the hive start arguments](entries/resumed-claude-lacks-hive-settings.md) — After a herdr restart, herdr resumes Claude as claude --resume ID, probably without --settings crossSessionInbound, so hive agent send to it can fail
- [A message to a busy Codex agent waits until its turn ends](entries/codex-message-waits-for-turn-end.md) — codex queue holds a hive agent send until the turn of the target ends, so a Codex agent that polls gets its reports in one late burst

## Resolved

- [The Claude model list needs opencode](entries/resolved/claude-model-list-needs-opencode.md) — The picker took the Claude models from the opencode/claude-* rows of opencode models, so with no such row the Claude list failed and the user typed the model
- [A hive message shows in full in a Claude pane](entries/resolved/claude-send-shows-in-full.md) — Claude Code shows a plain cross-session user message with its full text, a header, and a caution paragraph, so each hive agent send fills the pane of a Claude receiver
- [Hive has no command to stop all agents](entries/resolved/no-stop-all-command.md) — hive agent stop takes one NAME, so the end of a session means one stop for each agent
- [A restart can silently run a stale hive binary](entries/resolved/restart-runs-stale-binary.md) — Bare hive and agents run the hive on PATH, and nothing compares it with the home checkout
- [Agents make scratch directories and workspaces in places the user did not approve](entries/resolved/agent-places-unapproved.md) — The guide had no rule for scratch files or agent places, so agents made ~/stenographer-acceptance and started agents there with --directory, each in its own top-level workspace
- [The record of a closed pane stays until a stop](entries/resolved/gone-pane-records-stay.md) — When a pane closes without hive agent stop, its agent record stays, and each agent list and each graph refresh queries the gone pane again
- [An open hive agent graph fills the daily log](entries/resolved/graph-log-volume.md) — The graph refreshes each second and logs each herdr call, each git call, and each list result, so one open graph writes most of the daily log
- [herdr can misdetect a running Claude agent as another agent](entries/resolved/herdr-misdetects-running-claude.md) — herdr reported agent opencode with status unknown for a pane whose foreground process was claude, so hive agent list showed a live agent as unknown
- [herdr does not resize the terminal of a pane in a background tab](entries/resolved/herdr-background-tab-not-resized.md) — A pane split or resize in an unfocused tab can change the pane rect while the terminal keeps its old size
- [A spawn worktree name cannot contain a slash](entries/resolved/worktree-name-no-slash.md) — hive agent spawn --worktree rejects a name with /, so a branch such as friction/SLUG needs a push with HEAD:friction/SLUG
- [herdr agent.start can cut a long command line at 4095 bytes](entries/resolved/agent-start-line-cut-at-4095-bytes.md) — A start command line above 4095 bytes can reach the new pane shell cut short, so the harness never starts
- [hive agent send can split a message that the user types](entries/resolved/send-splits-typed-message.md) — agent.prompt pastes text and presses Enter into a prompt that already holds the partial text of the user
- [A report sent to a pane with an open dialog is lost](entries/resolved/send-blocked-by-dialog.md) — hive agent send refuses a target that a dialog blocks, and a worker that ends its turn never sends the report again
- [A new Codex release stops a Codex spawn at the update dialog](entries/resolved/codex-update-dialog-blocks-spawn.md) — Codex shows its update dialog at start when a newer release exists, so spawn reports blocked and sends no brief
- [Claude Code in bypass mode still asks before a dangerous rm](entries/resolved/bypass-still-prompts-dangerous-rm.md) — A Claude agent that runs rm on a variable path stops at a dialog despite --dangerously-skip-permissions
- [A test TMPDIR below the home lets tests reach the real home](entries/resolved/test-tmpdir-reaches-real-home.md) — Home discovery picks the outermost marker, so a t.TempDir() below the home resolves to the real home
- [TestWithLockWaiterIsNotStarved fails at times in the full gate run](entries/resolved/lock-waiter-test-flakes.md) — The 100 ms waiter deadline can expire while the whole test suite runs in parallel
- [A harness can export NO_COLOR=1 and fail the colour tests of a project](entries/resolved/no-color-fails-colour-tests.md) — Hive neither sets nor clears NO_COLOR, so the test run of a spawned agent can fail on colour assertions
- [An agent can send a message with user authority](entries/resolved/send-gives-user-authority.md) — hive agent send labels the sender user when the caller pane has no record or HERDR_PANE_ID is empty
