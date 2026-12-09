// Loads the installed extension with a stand-in for pi and fires the events
// of one session at it. Usage: node drive.mjs EXTENSION
const handlers = {};
const pi = { on: (name, handler) => (handlers[name] = handler) };
const ctx = { cwd: "/repo", isIdle: () => false, sessionManager: { getSessionId: () => "s1" } };
const text = (t) => ({ role: "assistant", stopReason: "stop", content: [{ type: "text", text: t }] });

(await import(process.argv[2])).default(pi);
const fire = (name, event = {}) => handlers[name]?.(event, ctx);

await fire("session_start", { reason: "startup" });
await fire("before_agent_start", { messageType: "user", prompt: "fix the build" });
await fire("agent_start");
await fire("ui_prompt_start", { kind: "confirm", title: "Run rm -rf build?" });
await fire("ui_prompt_end");
await fire("agent_end", { messages: [{ role: "user" }, text("\nAll tests pass.\nDetails follow.")] });
await fire("agent_settled", { aborted: false });
await fire("agent_start");
await fire("agent_end", { messages: [{ role: "assistant", stopReason: "error", errorMessage: "rate limited", content: [] }] });
await fire("agent_settled", { aborted: false });
await fire("agent_start");
await fire("agent_settled", { aborted: true });
await fire("session_shutdown", { reason: "reload" });
await fire("session_shutdown", { reason: "quit" });
