---
title: "A new Codex release stops a Codex spawn at the update dialog"
description: "Codex shows its update dialog at start when a newer release exists, so spawn reports blocked and sends no brief"
status: "Resolved 2026-12-13"
opened: 2026-12-02
decision: "Each Codex that hive starts gets -c check_for_update_on_startup=false, the coordinator too since 2026-12-15. Bare hive runs codex update before its picker. Independent Codex sessions keep their update settings."
---

**Issue:** When a newer Codex release exists, Codex shows an update dialog at
its start. Spawn sees `blocked`, returns outcome `partial`, and sends no
prompt. This is the documented behavior for a dialog (usage note 4 and
`AGENTS.md`, section "herdr layout"). The cost: each new Codex release stops
the next Codex spawn of an orchestration, the brief is not sent, and the
coordinator must ask the user. Hive started Codex with no update setting
(`internal/lib/harness/codex.go`, `Args` and `Trust`).

Related: [A Codex spawn in an untrusted Git directory stops at the trust
dialog](../codex-spawn-stops-at-trust-dialog.md). That entry is about a different
dialog.

**Summary:** Observed on 2026-12-02 by `hive-coordinator`:

- At 19:21 EST, `hive agent spawn --name reviewer-stop-1 --harness codex
  --model gpt-6.1-sol --prompt-file FILE --json` ran in
  `/home/penguin/source/hive`. Hive was `hive dev (commit 27707517ee9f)`.
  The installed Codex was codex-cli 0.172.0. Release 0.173.0 was available.
- Codex showed the dialog `Update available · 0.172.0 → 0.173.0` with the
  options `1. Update now`, `2. Skip`, and `3. Skip until next version`.
- Spawn returned outcome `partial`, phase `wait`, and the error `agent
  reviewer-stop-1 is blocked by a dialog in pane w1BA:pA: answer it in the
  pane; the prompt was not sent`. `hive agent list` showed the agent as
  `blocked`.
- The user updated Codex. After the update, the pane held a shell with no Codex
  process, and the record `reviewer-stop-1` was gone. The coordinator closed
  the pane and ran the spawn again. The second spawn was `ok` on codex-cli
  0.173.0.

Found on 2026-12-02, with codex-cli 0.173.0:

- `codex --help` lists no flag for the update check. It lists the command
  `codex update` and `-c key=value`, which overrides a value of
  `~/.codex/config.toml`.
- The Codex configuration reference documents the boolean
  `check_for_update_on_startup`, default `true`: "Check for Codex updates on
  startup (set to false only when updates are centrally managed)". Source:
  <https://developers.openai.com/codex/config-reference>. The Codex binary
  0.173.0 contains the string `check_for_update_on_startup`.
- `~/.codex/version.json` holds `latest_version`, `last_checked_at`, and
  `dismissed_version`.

Inferred on 2026-12-02:

- `-c check_for_update_on_startup=false` on the Codex start line would turn
  off the dialog for that process only. No live check tested it that day.
- The option `3. Skip until next version` probably sets `dismissed_version`
  in `~/.codex/version.json`. It holds only until the next release.
- The update ended the Codex process. Hive then removed the record of the dead
  agent.

Options considered on 2026-12-02:

- Add `-c check_for_update_on_startup=false` to the Codex start arguments.
  Applying it to every start would also suppress updates in bare `hive`.
- Set `check_for_update_on_startup = false` in `~/.codex/config.toml`. This
  changes the Codex of the user outside hive too.
- Keep the behavior, and have the coordinator run `codex update` before an
  orchestration that uses Codex.

**Reproduction steps:**
1. Install a Codex release older than the newest release.
2. In a herdr pane, run `hive agent spawn --name N --harness codex --model M --prompt TEXT --json`.
3. Observe the dialog `Update available` in the new pane, outcome `partial`, and the error "agent N is blocked by a dialog".

**Verification:** On 2026-12-13, with codex-cli 0.177.4 and herdr 0.9.5,
a scratch Codex home advertised 0.999.0 in `version.json` with
`CODEX_MANAGED_BY_NPM=1`. The original spawn stopped at the update dialog.
With the override, spawn reached sign-in without credentials. Bare `hive`
and direct Codex still showed the update dialog.

**Update 2026-12-15:** The setting moved from the arguments of spawn into the
start arguments of the Codex profile, so the coordinator of bare `hive` gets it
too. Bare `hive` now runs `claude update`, `codex update`, and `pi update`
before its picker, so the coordinator needs no dialog to get a new release. The
start line of a spawn did not change. Checked with codex-cli 0.178.0 and the
same scratch setup: Codex with no setting showed `Update available · 0.178.0 →
0.999.0`, and the coordinator of bare `hive` reached sign-in with no dialog,
after its own `codex update` had failed.
