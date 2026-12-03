---
title: "A hive message shows in full in a Claude pane"
description: "Claude Code shows a plain cross-session user message with its full text, a header, and a caution paragraph, so each hive agent send fills the pane of a Claude receiver"
status: "Resolved 2026-12-02"
opened: 2026-12-02
decision: "The claude delivery of hive agent send wraps the delivered text in the cross-session message envelope of Claude Code: <cross-session-message from-name=\"SENDER\">, a newline, the text, a newline, </cross-session-message>. Claude Code 2.1.335 then shows one line Message from @SENDER: FIRST LINE (ctrl+o to expand), and the model still gets the full text. The envelope is an internal format of Claude Code; a changed format shows the tags in full. A TEXT with the end tag fails the claude delivery. The codex and pi deliveries are unchanged. Upstream: https://github.com/anthropics/claude-code/issues/93720"
---

**Issue:** `hive agent send` wrote `{"type":"user","message":{"role":"user","content":"⬢ SENDER: TEXT"}}`
to the inbox socket of a Claude agent. Claude Code 2.1.335 shows such a
message in full in the pane: the header `Another Claude session sent a
message:`, each line of the text, and a caution paragraph
(https://github.com/anthropics/claude-code/issues/93720). A Claude Code
SendMessage shows as one line that the user can expand, because its content is
a `<cross-session-message …>` envelope.

**Summary:** On 2026-12-02 the coordinator panes filled with the full text of
each report. A probe on Claude Code 2.1.335 showed that the envelope alone,
written by a process that is not Claude, gives the one-line preview.

**Reproduction steps:**
1. Start a Claude agent: `hive agent spawn --harness claude --model claude-haiku-5-5 --name NAME`.
2. Send a text of two lines in bash: `hive agent send NAME $'TEXT\nTEXT'`.
3. The pane of NAME shows both lines, the header, and the caution paragraph.
