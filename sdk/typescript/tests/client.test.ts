import assert from "node:assert/strict";
import http from "node:http";
import { test } from "node:test";
import { Uniflot } from "../src/client.ts";

async function withServer(
  handler: (req: http.IncomingMessage, res: http.ServerResponse) => void,
  fn: (baseURL: string) => Promise<void>,
): Promise<void> {
  const server = http.createServer(handler);
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  if (!addr || typeof addr === "string") throw new Error("no addr");
  try {
    await fn(`http://127.0.0.1:${addr.port}`);
  } finally {
    await new Promise<void>((resolve, reject) =>
      server.close((err) => (err ? reject(err) : resolve())),
    );
  }
}

test("Uniflot chat captures X-Uniflot headers", async () => {
  await withServer((req, res) => {
    let body = "";
    req.on("data", (c) => (body += c));
    req.on("end", () => {
      assert.ok(req.url?.includes("/v1/chat/completions"));
      assert.ok(body.includes("bonjour") || body.includes("hi") || body.length > 0);
      const payload = JSON.stringify({
        id: "chatcmpl-test",
        object: "chat.completion",
        created: 1,
        model: "code",
        choices: [
          {
            index: 0,
            message: { role: "assistant", content: "bonjour" },
            finish_reason: "stop",
          },
        ],
      });
      res.writeHead(200, {
        "Content-Type": "application/json",
        "X-Uniflot-Service": "svc-a",
        "X-Uniflot-OpenAI-Compat": "basic",
      });
      res.end(payload);
    });
  }, async (baseURL) => {
    const client = new Uniflot({ baseURL, apiKey: "demo-key", maxRetries: 1 });
    const resp = await client.chat.completions.create({
      model: "code",
      messages: [{ role: "user", content: "hi" }],
    });
    assert.equal(resp.choices[0]?.message?.content, "bonjour");
    assert.equal(client.lastHeaders["X-Uniflot-Service"], "svc-a");
    assert.equal(client.uniflotHeader("service"), "svc-a");
    assert.equal(client.uniflotHeader("openai-compat"), "basic");
  });
});

test("requires credentials", () => {
  assert.throws(() => new Uniflot({ baseURL: "http://localhost:8080" }), /apiKey/);
});
