---
title: "A Claude agent that herdr resumes can lack the hive start arguments"
description: "After a restart, herdr ran claude --resume ID without the hive settings, so hive agent send refused delivery"
status: "Open"
opened: 2026-11-02
decision: ""
---

**Issue:** After a server restart, herdr can start Claude in the same pane
without the arguments that hive supplied. `hive agent send` still finds the
pane. It refuses delivery before writing to the inbox because the new
process lacks `--settings '{"crossSessionInbound":"accept"}'`.

**Summary:** One scratch restart on 2026-12-13 reproduced the failure with
hive at `e6e4949d`, herdr 0.9.5 (protocol 22, Claude integration v11) and
Claude Code 2.1.346.

- Hive started Claude with the inbound setting, `--model sonnet`, the hive
  guide in `--append-system-prompt`, `--dangerously-skip-permissions` and
  `CLAUDE_CODE_SANDBOXED=1`. The first send returned `ok`. Claude echoed
  the unique marker in the pane and transcript. The transcript recorded
  `claude-sonnet-5-5`.
- The saved pane in `session.json` had the Claude session ID and no
  `agent_resume` command. With the default `resume_agents_on_restore = true`,
  herdr ran only `claude --resume ID` with that same ID in the same pane.
  The new process also lacked `CLAUDE_CODE_SANDBOXED`.
- Claude stopped at the folder trust dialog. `hive agent list` showed
  `blocked` and the recorded model `sonnet`. The second send exited 1 with
  outcome `failed` in phase `deliver` and reported the missing `--settings`
  argument. The second marker appeared in neither the pane nor the transcript.

**Not verified:** The trust dialog stayed unanswered. The session ID and
the hive record do not establish whether Claude loaded the conversation or
which model it would use.

**Recovery:** Save the work and any handoff notes before stopping the agent.
Use `hive agent stop NAME`, then spawn a fresh agent through hive with the
original model and brief. Check receipt with a new marker. This starts a new
conversation. The check stopped the blocked agent without testing a new spawn.

**Reproduction steps:**
1. Use a private named herdr session, home, Claude integration and
   `HIVE_HOME`. Verify that the hook and commands target the scratch socket.
2. Run `hive agent spawn --name NAME --harness claude --model sonnet
   --directory DIR` for an empty scratch directory. Send a unique marker
   with `hive agent send NAME TEXT` and check the reply. Record the pane and
   Claude session IDs from `herdr pane get PANE` and the arguments from
   `herdr pane process-info --pane PANE`.
3. Stop only the verified scratch server and start the same session again.
   Compare the pane ID, session ID and process arguments.
4. Send a different marker while the trust dialog is open. Check the error,
   pane and transcript. Leave the dialog unanswered and clean up the scratch
   agent and server.
