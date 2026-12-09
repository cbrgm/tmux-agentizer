// tmux-agentizer: reports what pi is doing to the tmux pane it runs in.
// Installed by "tmux-agentizer install pi", removed by "tmux-agentizer uninstall pi".
import { execFile } from "node:child_process";
import type { ExtensionAPI, ExtensionContext } from "@earendil-works/pi-coding-agent";

const bin = "tmux-agentizer";

export default function (pi: ExtensionAPI) {
	if (!process.env.TMUX_PANE) return;

	// One report at a time, so they reach tmux in the order they happened.
	let queue = Promise.resolve();
	function report(ctx: ExtensionContext, state: string, flags: Record<string, string | undefined> = {}) {
		const args = ["report", "--agent", "pi", "--session", ctx.sessionManager.getSessionId(), "--path", ctx.cwd];
		for (const [flag, value] of Object.entries(flags)) {
			if (value) args.push("--" + flag, value);
		}
		queue = queue.then(() => new Promise<void>((done) => execFile(bin, [...args, state], () => done())));
	}

	// What the run ended with, kept until pi says it will not continue.
	let said = "";
	let failed = "";

	pi.on("session_start", async (_event, ctx) => report(ctx, "idle"));

	pi.on("before_agent_start", async (event, ctx) => {
		report(ctx, "working", { subject: event.messageType === "user" ? event.prompt : undefined });
	});

	pi.on("agent_start", async (_event, ctx) => report(ctx, "working"));

	// A question from pi or from an extension, e.g. one that confirms commands.
	pi.on("ui_prompt_start", async (event, ctx) => {
		if (!ctx.isIdle()) report(ctx, "blocked", { reason: event.title ?? event.kind });
	});

	pi.on("ui_prompt_end", async (_event, ctx) => {
		if (!ctx.isIdle()) report(ctx, "working");
	});

	pi.on("agent_end", async (event) => {
		const last = event.messages.findLast((message) => message.role === "assistant");
		if (!last) return;
		failed = last.stopReason === "error" ? (last.errorMessage ?? "error") : "";
		said = last.content.findLast((part) => part.type === "text")?.text ?? "";
	});

	// agent_end can be followed by a retry or a queued message. This one is final.
	pi.on("agent_settled", async (event, ctx) => {
		if (event.aborted) report(ctx, "idle");
		else if (failed) report(ctx, "error", { reason: failed });
		else report(ctx, "done", { result: said.split("\n").find((line) => line.trim()) });
	});

	pi.on("session_shutdown", async (event, ctx) => {
		if (event.reason === "quit") report(ctx, "clear");
	});
}
