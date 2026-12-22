// hive-inbox: the native message path of hive agent send for pi. hive writes
// one JSON line {"text": "⬢ SENDER: TEXT"} to $XDG_RUNTIME_DIR/hive-pi/<pid>.sock.
// On Windows it writes to a named pipe of the herdr pane, because herdr can
// report the PID of a launcher of pi there.
import { createHash } from "node:crypto";
import * as fs from "node:fs";
import * as net from "node:net";
import * as os from "node:os";
import * as path from "node:path";
import { isContextOverflow, isRetryableAssistantError } from "@earendil-works/pi-ai";
import type { CustomMessageEntryDraft, ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";
import { replaceControlCharacters, stripTerminalSequences, Text, truncateToWidth, visibleWidth } from "@earendil-works/pi-tui";

const customType = "hive-inbox";
const amber = (text: string) => `\x1b[38;2;245;185;66m${text}\x1b[39m`; // style.Accent

export default function (pi: ExtensionAPI) {
	const dir = path.join(process.env.XDG_RUNTIME_DIR || os.tmpdir(), "hive-pi");
	const onWindows = process.platform === "win32";
	// piPipe of hive makes the same name.
	const pane = createHash("sha256").update(`${process.env.HERDR_SOCKET_PATH}\0${process.env.HERDR_PANE_ID}`).digest("hex");
	const socket = onWindows ? `\\\\.\\pipe\\hive-pi-${pane.slice(0, 32)}` : path.join(dir, `${process.pid}.sock`);
	let ctx: ExtensionContext | undefined;
	let server: net.Server | undefined;

	pi.registerMessageRenderer(customType, (message, { expanded, keyText, outputPad }, theme) => {
		// Match Pi's Text tab width before cleanup merges adjacent controls.
		const lines = String(message.content).split("\n")
			.map((line) => replaceControlCharacters(stripTerminalSequences(line).replaceAll("\t", "   ")));
		// Text calls its line style after wrapping. Earlier ANSI codes can change word breaks.
		if (expanded) return new Text(lines.join("\n"), outputPad, 0, amber);

		const first = lines[0];
		const key = keyText("app.tools.expand");
		const hint = key && theme.fg("dim", ` (${key} to expand)`);
		const label = first.slice(0, first.indexOf(":") + 1);
		const minWidthWithHint = visibleWidth(label + " …" + hint);
		const preview = first.trimEnd() + " …";
		return {
			render(width) {
				const space = Math.max(1, width - 2 * outputPad);
				const pad = " ".repeat(Math.min(outputPad, width - 1));
				if (lines.length === 1 && visibleWidth(first) <= space) return [pad + amber(first)];
				const suffix = minWidthWithHint <= space ? hint : "";
				const clipped = truncateToWidth(preview, space - visibleWidth(suffix), "…");
				// Pi inserts resets around the ellipsis, even for plain text.
				return [pad + amber(stripTerminalSequences(clipped)) + suffix];
			},
			invalidate() {},
		};
	});

	// Restoring queued input in Pi also clears invisible steering messages.
	// Keep reports here until Pi can start a run or append them after tools.
	const queue: CustomMessageEntryDraft[] = [];
	let run: "active" | "cancelled" | undefined; // from agent_start to agent_settled
	let failedTurn: { id: string; appended: boolean; canRetry: boolean } | undefined;
	let timer: ReturnType<typeof setTimeout> | undefined; // at most one
	let active = false; // from session_start to session_shutdown
	const pump = () => {
		clearTimeout(timer);
		timer = undefined;
		if (run || !queue.length) return;
		if (ctx?.isIdle()) pi.sendMessage(queue.shift()!, { triggerTurn: true });
		else timer = setTimeout(pump, 250); // e.g. manual compaction
	};
	const receive = (line: string) => {
		try {
			const text = JSON.parse(line).text;
			if (typeof text === "string") queue.push({ type: "custom_message", customType, content: text, display: true });
		} catch {
			// Skip a line that is not a hive message.
		}
	};
	pi.on("agent_start", () => {
		run = "active";
		failedTurn = undefined;
	});
	pi.on("turn_end", ({ entries, outcome, messageEntryId, message }) => {
		// Pi can skip a threshold summary and continue in the same run.
		run = "active";
		if (outcome === "error" && message.role === "assistant") {
			const canRetry = !isContextOverflow(message) && isRetryableAssistantError(message);
			failedTurn = { id: messageEntryId, appended: queue.length > 0, canRetry };
		}
		if (!queue.length) return;
		// With no tool calls or typed input, Pi needs an explicit continuation.
		return { entries: [...entries, ...queue.splice(0)], continue: outcome === "completed" };
	});
	pi.on("session_compact_failed", ({ aborted }) => {
		if (run && aborted) run = "cancelled";
	});
	pi.on("agent_before_settle", ({ context }) => {
		if (!failedTurn || run === "cancelled") return;
		// Pi ignores turn_end continuation on error. A retry starts a new run.
		// Both Esc during retry backoff and overflow recovery omit the failed
		// message with aborted=false. Only the former cancels delivery.
		const { id, appended, canRetry } = failedTurn;
		if (canRetry && context.contextEntries.some((e) => e.sourceEntry.id === id && !e.messages.length)) run = "cancelled";
		else if (appended) return { continue: true };
	});
	pi.on("agent_settled", ({ aborted }) => {
		if (aborted || run === "cancelled") {
			for (const message of queue.splice(0)) pi.sendMessage(message);
		}
		run = undefined;
		pump();
	});
	pi.on("session_start", (_event, context) => {
		ctx = context;
		active = true;
		if (server) return;
		if (!onWindows) {
			fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
			fs.rmSync(socket, { force: true });
		}
		server = net.createServer((conn) => {
			let data = "";
			conn.setEncoding("utf8"); // keeps a character split across chunks
			conn.on("data", (chunk) => (data += chunk));
			conn.on("error", () => {});
			// Only a newline ends a record: drop a record cut before its newline.
			conn.on("end", () => {
				if (!active) return;
				data.split("\n").slice(0, -1).filter(Boolean).forEach(receive);
				pump();
			});
		});
		if (onWindows) {
			// The pipe of an earlier session in the pane can close late.
			const listening = server;
			listening.on("error", () => {
				setTimeout(() => server === listening && listening.listen(socket), 250).unref();
			});
		}
		server.listen(socket);
	});
	// A session ends all of its work: its queue, its timer, and its socket.
	pi.on("session_shutdown", () => {
		active = false;
		queue.length = 0;
		clearTimeout(timer);
		timer = undefined;
		server?.close();
		server = undefined;
		if (!onWindows) fs.rmSync(socket, { force: true });
	});
}
