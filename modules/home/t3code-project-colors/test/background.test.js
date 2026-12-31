const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const PET = require("../pet.js");

const state = (id) => ({ changed: [{ alive: true, snapshot: { agents: [{ integrator: true, threadId: id }], glance: { now: { kind: "idle" } } } }] });

// Runs background.js with a fake Chrome; answers maps "local" and "remote" to a fetch result.
function load(answers) {
  const calls = { local: 0, remote: 0 };
  let listener;
  const event = { addListener() {} };
  const fetch = (url) => {
    const where = url.startsWith("http://127.0.0.1:") ? "local" : "remote";
    calls[where]++;
    return answers[where]();
  };
  const chrome = { commands: { onCommand: event }, runtime: { onInstalled: event, onMessage: { addListener: (f) => (listener = f) } } };
  vm.runInNewContext(fs.readFileSync(path.join(__dirname, "../background.js"), "utf8"), { chrome, fetch, PET, AbortSignal, importScripts() {} });
  const ask = () => new Promise((reply) => listener("integrators", null, reply));
  return { calls, ask, ids: async () => Array.from(await ask(), (b) => b.threadId) };
}
const ok = (id) => async () => ({ ok: true, json: async () => state(id) });
const down = async () => { throw new Error("refused"); };

test("another computer gets the integrator over Tailscale", async () => {
  const { ids, calls } = load({ local: down, remote: ok("wsl") });
  assert.deepEqual(await ids(), ["wsl"]);
  assert.deepEqual(await ids(), ["wsl"]);
  assert.deepEqual(calls, { local: 2, remote: 1 }); // the remote one is asked less often
});

test("the dashboard link is the address that answered", async () => {
  const pages = async (answers) => Array.from(await load(answers).ask(), (b) => b.page);
  assert.deepEqual(await pages({ local: down, remote: ok("wsl") }), ["https://nixos-wsl.tail6c627.ts.net:4780/"]);
  assert.deepEqual(await pages({ local: ok("wsl"), remote: down }), ["http://127.0.0.1:4780/"]);
});

test("both are shown, and none is no pet", async () => {
  assert.deepEqual(await load({ local: ok("here"), remote: ok("wsl") }).ids(), ["here", "wsl"]);
  assert.deepEqual(await load({ local: down, remote: down }).ids(), []);
});
