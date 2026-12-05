import assert from "node:assert/strict";
import { test } from "node:test";
import { filterUniflotHeaders } from "../src/headers.ts";

test("filterUniflotHeaders keeps only X-Uniflot-*", () => {
  const got = filterUniflotHeaders({
    "x-uniflot-service": "svc-a",
    "X-Uniflot-OpenAI-Compat": "tools,json",
    "Content-Type": "application/json",
  });
  assert.equal(got["X-Uniflot-Service"], "svc-a");
  assert.ok(Object.keys(got).some((k) => k.toLowerCase() === "x-uniflot-openai-compat"));
  assert.equal(Object.keys(got).length, 2);
});
