import assert from "node:assert/strict";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const source = readFileSync(new URL("../internal/core/resources/PiStatusExtension.js", import.meta.url), "utf8");
const { default: register } = await import(`data:text/javascript;base64,${Buffer.from(source).toString("base64")}`);
const folder = mkdtempSync(join(tmpdir(), "orchestra-pi-"));
const keys = ["ORCHESTRA_STATUS_FILE", "ORCHESTRA_AGENT_ID_FILE", "ORCHESTRA_CONTEXT_FILE"];
const saved = keys.map(key => process.env[key]);
try {
  process.env.ORCHESTRA_STATUS_FILE = join(folder, "status");
  process.env.ORCHESTRA_AGENT_ID_FILE = join(folder, "id");
  process.env.ORCHESTRA_CONTEXT_FILE = join(folder, "context");
  const handlers = new Map();
  let id = "conversation-a";
  // Pi estimates tokens and reports null right after compaction, before the next response.
  let usage = { tokens: 0, contextWindow: 200000, percent: 0 };
  const ctx = {
    sessionManager: { getSessionId: () => id },
    model: { provider: "anthropic", id: "model-a" },
    getContextUsage: () => usage,
  };
  function context(expected, label) {
    const reading = JSON.parse(readFileSync(process.env.ORCHESTRA_CONTEXT_FILE, "utf8"));
    assert.deepEqual(Object.keys(reading).sort(),
      ["contextWindow", "conversationID", "model", "observedAt", "tokens", "version"], label);
    assert.ok(reading.observedAt > 0, label);
    const { observedAt, ...rest } = reading;
    assert.deepEqual(rest, { version: 1, conversationID: id, ...expected }, label);
  }
  register({ on: (event, handler) => handlers.set(event, handler) });
  function emit(type, expected, fields = {}) {
    handlers.get(type)?.({ type, ...fields }, ctx);
    assert.equal(readFileSync(process.env.ORCHESTRA_STATUS_FILE, "utf8"), expected, type);
  }
  emit("session_start", "waiting");
  assert.equal(readFileSync(process.env.ORCHESTRA_AGENT_ID_FILE, "utf8"), id);
  context({ model: "anthropic/model-a", tokens: 0, contextWindow: 200000 }, "a genuine zero");
  emit("before_agent_start", "working");
  emit("agent_start", "working");
  usage = { tokens: 1234.4, contextWindow: 200000, percent: 0.6 };
  handlers.get("turn_start")({ type: "turn_start" }, ctx);
  context({ model: "anthropic/model-a", tokens: 1234, contextWindow: 200000 }, "turn");
  emit("agent_end", "working"); // No premature green while the harness may retry.
  emit("ui_prompt_start", "waiting");
  emit("ui_prompt_start", "waiting");
  emit("ui_prompt_end", "waiting");
  emit("ui_prompt_end", "working");
  emit("session_before_compact", "working");
  context({ model: "anthropic/model-a", tokens: null, contextWindow: null }, "compaction invalidates");
  usage = { tokens: null, contextWindow: 200000, percent: null };
  emit("session_compact", "working", { willRetry: true });
  context({ model: "anthropic/model-a", tokens: null, contextWindow: 200000 }, "unknown after compaction");
  usage = { tokens: 250000, contextWindow: 200000, percent: 125 };
  emit("agent_settled", "waiting");
  context({ model: "anthropic/model-a", tokens: 250000, contextWindow: 200000 }, "over the window");
  ctx.model = { provider: "openai", id: "model-b" };
  usage = undefined; // No model or no context window.
  handlers.get("model_select")({ type: "model_select" }, ctx);
  context({ model: "openai/model-b", tokens: null, contextWindow: null }, "model change");
  usage = { tokens: 10, contextWindow: 1000, percent: 1 };
  handlers.get("session_tree")({ type: "session_tree" }, ctx);
  context({ model: "openai/model-b", tokens: 10, contextWindow: 1000 }, "tree navigation");
  for (const result of ["session_compact", "session_compact_failed"]) {
    emit("session_before_compact", "working");
    emit(result, "waiting", { willRetry: false });
  }
  emit("session_shutdown", "waiting", { reason: "new" });
  context({ model: "openai/model-b", tokens: null, contextWindow: null }, "conversation switch invalidates");
  id = "conversation-b";
  emit("session_start", "waiting");
  assert.equal(readFileSync(process.env.ORCHESTRA_AGENT_ID_FILE, "utf8"), id);
  context({ model: "openai/model-b", tokens: 10, contextWindow: 1000 }, "new conversation");
  ctx.getContextUsage = () => { throw new Error("older Pi"); };
  handlers.get("turn_start")({ type: "turn_start" }, ctx);
  context({ model: "openai/model-b", tokens: null, contextWindow: null }, "failing API");
  delete ctx.getContextUsage;
  handlers.get("turn_start")({ type: "turn_start" }, ctx);
  context({ model: "openai/model-b", tokens: null, contextWindow: null }, "missing API");
  assert.deepEqual(readdirSync(folder).sort(), ["context", "id", "status"], "no temporary files left");
  emit("session_shutdown", "waiting", { reason: "reload" });
  emit("session_shutdown", "ended", { reason: "quit" });
  process.env.ORCHESTRA_STATUS_FILE = join(folder, "missing", "status");
  process.env.ORCHESTRA_AGENT_ID_FILE = join(folder, "missing", "id");
  process.env.ORCHESTRA_CONTEXT_FILE = join(folder, "missing", "context");
  assert.doesNotThrow(() => handlers.get("session_start")({}, ctx));
  assert.equal(existsSync(join(folder, "missing")), false);
  console.log("PASS: Pi activity, queued work, prompts, compaction, context readings, conversation IDs and cleanup");
} finally {
  keys.forEach((key, i) => {
    if (saved[i] === undefined) delete process.env[key];
    else process.env[key] = saved[i];
  });
  rmSync(folder, { recursive: true, force: true });
}
