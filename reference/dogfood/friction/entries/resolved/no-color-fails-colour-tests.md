---
title: "A harness can export NO_COLOR=1 and fail the colour tests of a project"
description: "Hive neither sets nor clears NO_COLOR, so the test run of a spawned agent can fail on colour assertions"
status: "Resolved 2026-12-13"
opened: 2026-10-27
decision: "Leave NO_COLOR unchanged in Hive. Projects that test colour output can unset it for those tests with env -u NO_COLOR in the project gate."
---

**Issue:** The harness environment of a spawned agent had `NO_COLOR=1`. Tests
that assert colour output then fail, and the failure is not a code defect. Hive
neither sets nor clears `NO_COLOR` for the agents it starts.

**Summary:** On 2026-10-27, the verifier of stenographer task
`192-live-meter-data` (harness codex) ran the project gate with `NO_COLOR=1`, and
four colour tests failed. With `NO_COLOR` unset, the gate passed. On 2026-10-28,
the verifier of task `205-changelog-v0170` again had `NO_COLOR=1`, and six colour
tests in `tests/cli/hub/` failed. The same tests fail on base `31d955c` with
`NO_COLOR=1` and pass with `env -u NO_COLOR`.

**Reproduction steps:**
1. In a project whose CLI honours `NO_COLOR`, run tests that expect colour
   output with `NO_COLOR=1`. The colour assertions fail.
2. Run the same tests with `env -u NO_COLOR` and observe a pass.
