import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { after, before, test } from "node:test";
import { bundledPaths, findBinary, installPaths, parseVersion } from "../src/lib/binary.ts";
import { childEnv } from "../src/lib/env.ts";
import { createClient, INSTALL_HINT, OclusoError } from "../src/lib/ocluso.ts";
import { run } from "../src/lib/run.ts";

// Everything here runs against test/fake-ocluso.sh in a temporary HOME. No real ocluso is started.
const FAKE = path.join(process.cwd(), "test", "fake-ocluso.sh");
const VALUE = "sk-test-0123456789abcdef-VALUE";

let home: string;
let fakeDir: string;
let exe: string;

before(() => {
  home = fs.mkdtempSync(path.join(os.tmpdir(), "raycast-ocluso-"));
  fakeDir = path.join(home, "fake");
  fs.mkdirSync(fakeDir);
  fs.mkdirSync(path.join(home, ".local", "bin"), { recursive: true });
  exe = path.join(home, ".local", "bin", "ocluso");
  fs.copyFileSync(FAKE, exe);
  fs.chmodSync(exe, 0o755);
});
after(() => fs.rmSync(home, { recursive: true, force: true }));

function env(mode = "", extra: Record<string, string> = {}) {
  return () => ({
    ...childEnv({ PATH: "/usr/bin:/bin", HOME: home, ...extra }, home),
    FAKE_DIR: fakeDir,
    FAKE_MODE: mode,
  });
}
function client(mode = "", extra: Record<string, string> = {}, read = 5000) {
  return createClient({
    find: () => findBinary({ installed: [exe], bundled: [] }),
    env: env(mode, extra),
    timeouts: { read, check: read, write: read },
  });
}
function calls() {
  return fs
    .readdirSync(fakeDir)
    .filter((f) => f.startsWith("call-"))
    .sort((a, b) => Number(a.slice(5)) - Number(b.slice(5)))
    .map((d) => ({
      args: fs
        .readFileSync(path.join(fakeDir, d, "args"), "utf8")
        .split("\n")
        .slice(0, -1),
      stdin: fs.readFileSync(path.join(fakeDir, d, "stdin"), "utf8"),
      env: fs.readFileSync(path.join(fakeDir, d, "env"), "utf8"),
    }));
}
const last = () => calls().at(-1)!;
function everythingOnDisk(): string {
  // What the fake recorded is the only place a value may be: its stdin file. Not args, not env.
  return calls()
    .map((c) => c.args.join(" ") + c.env)
    .join("\n");
}

test("the default places are the ones the Mac app looks in", () => {
  assert.deepEqual(installPaths("/h"), ["/h/.local/bin/ocluso", "/opt/homebrew/bin/ocluso", "/usr/local/bin/ocluso"]);
  assert.ok(bundledPaths("/h")[1].startsWith("/h/Applications/"));
});

test("the binary is found in HOME, or reported missing", async () => {
  assert.equal(await findBinary({ installed: [exe], bundled: [] }), exe);
  const empty = fs.mkdtempSync(path.join(os.tmpdir(), "raycast-empty-"));
  try {
    assert.equal(await findBinary({ installed: [path.join(empty, "nothing")], bundled: [] }), undefined);
    await assert.rejects(
      createClient({ find: () => findBinary({ installed: [path.join(empty, "nothing")], bundled: [] }) }).list(),
      (e: Error) => e instanceof OclusoError && e.message === INSTALL_HINT,
    );
  } finally {
    fs.rmSync(empty, { recursive: true, force: true });
  }
});

test("a file that is not executable, or a folder, is not a binary", async () => {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), "raycast-nx-"));
  try {
    fs.mkdirSync(path.join(d, ".local", "bin"), { recursive: true });
    fs.writeFileSync(path.join(d, ".local", "bin", "ocluso"), "#!/bin/sh\n", { mode: 0o644 });
    fs.mkdirSync(path.join(d, "dir", "ocluso"), { recursive: true });
    assert.equal(
      await findBinary({
        installed: [path.join(d, ".local", "bin", "ocluso"), path.join(d, "dir", "ocluso")],
        bundled: [],
      }),
      undefined,
    );
  } finally {
    fs.rmSync(d, { recursive: true, force: true });
  }
});

test("of several installed copies the newest wins; the first on a tie", async () => {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), "raycast-two-"));
  try {
    const a = path.join(d, "a"),
      b = path.join(d, "b"),
      c = path.join(d, "c");
    for (const p of [a, b, c]) fs.writeFileSync(p, "#!/bin/sh\n", { mode: 0o755 });
    const versions: Record<string, string> = { [a]: "0.9.0", [b]: "0.10.0", [c]: "0.10.0" };
    const version = async (p: string) => versions[p];
    assert.equal(await findBinary({ installed: [a, b, c], bundled: [], version }), b);
    assert.equal(await findBinary({ installed: [a, b], bundled: ["/nowhere"], version }), b);
    assert.equal(await findBinary({ installed: ["/nowhere"], bundled: [c] }), c); // the app's own copy only as a last resort
  } finally {
    fs.rmSync(d, { recursive: true, force: true });
  }
});

test("the fake answers `version` like the real one", async () => {
  const r = await run(exe, ["version"], { timeoutMs: 5000, env: env("")() });
  assert.equal(parseVersion(r.stdout), "0.10.0");
});

test("list and providers", async () => {
  const c = client();
  const list = await c.list();
  assert.equal(list.keys[0].name, "GITHUB_TOKEN");
  assert.deepEqual(last().args, ["list", "--json"]);
  assert.equal((await c.providers())[0].page, "https://github.com/settings/tokens");
});

test("the program is told this is not an agent: markers are dropped from its environment", async () => {
  await client("", { CLAUDECODE: "1", OCLUSO_AGENT: "claude-code", CODEX_CI: "1", SHLVL: "2" }).list();
  const seen = last().env;
  assert.doesNotMatch(seen, /CLAUDECODE|OCLUSO_AGENT|CODEX_CI/);
  assert.match(seen, /PATH=.*\/opt\/homebrew\/bin/);
  assert.match(seen, new RegExp(`PWD=${fs.realpathSync(os.homedir()).replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`));
});

test("an agent context in the answer is reported, not hidden", async () => {
  const d = fs.mkdtempSync(path.join(os.tmpdir(), "raycast-agent-"));
  try {
    fs.mkdirSync(path.join(d, ".local", "bin"), { recursive: true });
    const p = path.join(d, ".local", "bin", "ocluso");
    fs.writeFileSync(p, `#!/bin/sh\necho '{"tokens":[],"agent_context":true}'\n`, { mode: 0o755 });
    await assert.rejects(createClient({ find: async () => p, env: env("") }).list(), /AI agent/);
  } finally {
    fs.rmSync(d, { recursive: true, force: true });
  }
});

test("add: the value goes on stdin, and nowhere else", async () => {
  const msg = await client().add({ name: "OPENAI_API_KEY", commands: "python, node", period: "90d" }, `  ${VALUE}\n`);
  assert.equal(msg, "Stored OPENAI_API_KEY in this Mac's keychain.");
  const c = last();
  assert.deepEqual(c.args, ["add", "OPENAI_API_KEY", "--stdin", "--for=python,node", "--rotate-every=90d"]);
  assert.equal(c.stdin, VALUE);
  assert.ok(!everythingOnDisk().includes(VALUE));
});

test("replace: the value goes on stdin; the check flag is passed on", async () => {
  await client().replace({ name: "OPENAI_API_KEY", test: true, expires: "90d" }, VALUE);
  const c = last();
  assert.deepEqual(c.args, ["rotate", "OPENAI_API_KEY", "--stdin", "--check", "--expires=90d"]);
  assert.equal(c.stdin, VALUE);
  assert.ok(!everythingOnDisk().includes(VALUE));
});

test("a bad name or value never starts the program", async () => {
  const before = calls().length;
  const c = client();
  await assert.rejects(c.add({ name: "-x" }, VALUE), OclusoError);
  await assert.rejects(c.add({ name: "OK" }, ""), OclusoError);
  await assert.rejects(c.add({ name: "OK" }, "a\nb"), OclusoError);
  await assert.rejects(
    c.add({ name: VALUE.replace(/-/g, "") + "X1" }, VALUE),
    (e: Error) => !e.message.includes("0123456789abcdef"),
  );
  await assert.rejects(c.replace({ name: "a b" }, VALUE), OclusoError);
  await assert.rejects(c.check("--all"), OclusoError);
  assert.equal(calls().length, before);
});

test("shell characters in a name or a command are refused, never run", async () => {
  const marker = path.join(home, "pwned");
  const before = calls().length;
  await assert.rejects(client().add({ name: `X;touch ${marker}` }, VALUE), OclusoError);
  await assert.rejects(client().add({ name: "OK", commands: `gh;touch ${marker}` }, VALUE), OclusoError);
  await assert.rejects(client().add({ name: "OK", period: "$(touch x)" }, VALUE), OclusoError);
  await assert.rejects(client().replace({ name: "OK", expires: "--force" }, VALUE), OclusoError);
  assert.equal(calls().length, before);
  assert.ok(!fs.existsSync(marker));
});

test("an error that repeats the value is cleaned, and short", async () => {
  await assert.rejects(client("fail").add({ name: "K" }, VALUE), (e: Error) => {
    assert.ok(!e.message.includes(VALUE));
    assert.equal(e.message, "That went wrong with [removed] in it");
    return true;
  });
  await assert.rejects(client("fail").replace({ name: "K" }, VALUE), (e: Error) => !e.message.includes(VALUE));
});

test("check: a rejected key is an answer, not an error", async () => {
  assert.deepEqual(await client().check("GITHUB_TOKEN"), { status: "valid", message: "works", identity: "octo" });
  assert.deepEqual(last().args, ["check", "GITHUB_TOKEN", "--json"]);
  const r = await client("rejected").check("GITHUB_TOKEN");
  assert.equal(r.status, "invalid");
  assert.equal(r.message, "HTTP 401: Bad credentials");
});

test("a program that never answers is stopped", async () => {
  const t = Date.now();
  await assert.rejects(client("slow", {}, 300).add({ name: "K" }, VALUE), /did not finish in time/);
  assert.ok(Date.now() - t < 5000);
  await assert.rejects(client("slow", {}, 300).list(), /did not finish in time/);
});

test("a program that cannot be started is reported", async () => {
  const p = path.join(home, "broken");
  fs.writeFileSync(p, "not a program\n", { mode: 0o755 });
  await assert.rejects(createClient({ find: async () => p, env: env("") }).list(), /could not be started/);
});

test("a program that stops reading its input does not break the extension", async () => {
  const p = path.join(home, "deaf");
  fs.writeFileSync(p, "#!/bin/sh\necho 'ocluso: not today' >&2\nexit 1\n", { mode: 0o755 });
  const big = "x".repeat(90_000);
  await assert.rejects(createClient({ find: async () => p, env: env("") }).add({ name: "K" }, big), /Not today/);
});
