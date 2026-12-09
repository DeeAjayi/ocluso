import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import {
  addArgs,
  commandsProblem,
  expiryProblem,
  looksLikeKey,
  nameProblem,
  periodProblem,
  replaceArgs,
  valueProblem,
} from "../src/lib/args.ts";
import { compareVersions, parseVersion } from "../src/lib/binary.ts";
import { AGENT_MARKERS, childEnv } from "../src/lib/env.ts";
import {
  describe,
  pageFor,
  parseCheck,
  parseList,
  parseProviders,
  sortKeys,
  splitByAttention,
  statusOf,
} from "../src/lib/keys.ts";
import { clean, sentence } from "../src/lib/text.ts";

const now = new Date("2026-12-09T12:00:00Z");
const day = (n: number) => new Date(now.getTime() + n * 86_400_000).toISOString();

function token(name: string, extra: Record<string, unknown> = {}, health: Record<string, unknown> = {}) {
  return { name, health: { level: 0, status: "ok", reasons: [], ...health }, ...extra };
}
const list = (...tokens: unknown[]) => JSON.stringify({ tokens, worst: "ok", agent_context: false });

test("keys are sorted: worst first, soonest end first, then by name", () => {
  const { keys } = parseList(
    list(
      token("FINE_B", { last_check: { status: "valid" } }),
      token("FINE_A", { last_check: { status: "valid" } }),
      token("SOON", { expires_at: day(5) }, { level: 1, status: "expiring" }),
      token("SOONER", { expires_at: day(2) }, { level: 1, status: "expiring" }),
      token("OVERDUE", { rotate_every_days: 30 }, { level: 2, status: "rotation_overdue", rotation_due: day(-3) }),
      token("REJECTED", { last_check: { status: "invalid", message: "HTTP 401" } }, { level: 2, status: "invalid" }),
      token("EXPIRED", { expires_at: day(-1) }, { level: 2, status: "expired" }),
      token("NEW", { provider: "github" }, { status: "unchecked" }),
    ),
  );
  assert.deepEqual(
    sortKeys(keys).map((k) => k.name),
    ["EXPIRED", "REJECTED", "OVERDUE", "SOONER", "SOON", "NEW", "FINE_A", "FINE_B"],
  );
  const { attention, others } = splitByAttention(keys);
  assert.equal(attention.length, 5);
  assert.deepEqual(
    others.map((k) => k.name),
    ["NEW", "FINE_A", "FINE_B"],
  );
});

test("a rejected key that also expired counts as expired; a rejection without health still counts", () => {
  const { keys } = parseList(
    list(
      token("A", { last_check: { status: "invalid" } }, { level: 2, status: "expired" }),
      token("B", { last_check: { status: "invalid" } }),
    ),
  );
  assert.deepEqual(keys.map(statusOf), ["expired", "rejected"]);
});

test("rotation due soon is expiring; a failed check is not attention", () => {
  const { keys } = parseList(
    list(
      token("A", {}, { level: 1, status: "rotation_due", rotation_due: day(4) }),
      token("B", {}, { level: 3, status: "check_error" }),
    ),
  );
  assert.deepEqual(keys.map(statusOf), ["expiring", "check_failed"]);
  assert.match(describe(keys[0], now), /^Replace by 2026-12-13 \(in 4 days\)$/);
});

test("odd input does not break parsing", () => {
  assert.throws(() => parseList("not json"));
  assert.throws(() => parseList('{"tokens":"x"}'));
  const { keys } = parseList(
    JSON.stringify({ tokens: [null, 5, { name: "" }, { name: "OK", commands: [1, "gh"], health: "x" }] }),
  );
  assert.equal(keys.length, 1);
  assert.deepEqual(keys[0].commands, ["gh"]);
  assert.equal(statusOf(keys[0]), "unchecked");
});

test("agent_context and keys held elsewhere are read", () => {
  const parsed = parseList(
    JSON.stringify({
      tokens: [token("A", { from: "vault://x" }), token("B", { key_file: {} }), token("C")],
      agent_context: true,
    }),
  );
  assert.equal(parsed.agentContext, true);
  assert.deepEqual(
    parsed.keys.map((k) => k.notReplaceableHere),
    [true, true, false],
  );
});

test("the page to make a key is the provider's own https page, never from api_url", () => {
  const providers = parseProviders(
    JSON.stringify({
      providers: [
        { name: "github", label: "GitHub", page: "https://github.com/settings/tokens" },
        { name: "evil", page: "http://x.test" },
        { name: "js", page: "javascript:alert(1)" },
      ],
    }),
  );
  const k = (provider: string, apiUrl?: string) => parseList(list(token("K", { provider, api_url: apiUrl }))).keys[0];
  assert.equal(pageFor(k("github"), providers), "https://github.com/settings/tokens");
  assert.equal(pageFor(k("github", "https://ghe.example.com"), providers), undefined);
  assert.equal(pageFor(k("evil"), providers), undefined);
  assert.equal(pageFor(k("js"), providers), undefined);
  assert.equal(pageFor(k("unknown"), providers), undefined);
  assert.deepEqual(parseProviders("garbage"), []);
});

test("check results are parsed and cleaned", () => {
  const r = parseCheck(
    JSON.stringify({
      results: [{ result: { status: "invalid", message: "bad\u001b[31m red\u0007", identity: "octo" } }],
    }),
  );
  assert.deepEqual(r, { status: "invalid", message: "bad red", identity: "octo" });
  assert.throws(() => parseCheck("{}"));
  assert.throws(() => parseCheck("nope"));
});

test("names: a key pasted as a name is refused and never repeated", () => {
  assert.equal(nameProblem("GITHUB_TOKEN"), undefined);
  assert.equal(nameProblem("my-key.2"), undefined);
  const pasted = "ghp1234567890abcdefghijklmnopqrstuv";
  assert.ok(looksLikeKey(pasted));
  const why = nameProblem(pasted);
  assert.ok(why && !why.includes(pasted));
  assert.ok(nameProblem("short", "short"));
  for (const bad of ["", "-rf", ".x", "a b", "a/b", "a;b", "$(x)", "_ocluso_x", "x".repeat(129)])
    assert.ok(nameProblem(bad), JSON.stringify(bad));
});

test("values: one line, not empty", () => {
  assert.equal(valueProblem("abc"), undefined);
  assert.ok(valueProblem(""));
  assert.ok(valueProblem("   "));
  assert.ok(valueProblem("a\nb"));
  assert.ok(valueProblem("a\0b"));
});

test("commands, periods and expiry", () => {
  assert.equal(commandsProblem("gh, tofu"), undefined);
  assert.equal(commandsProblem(""), undefined);
  assert.ok(commandsProblem("gh; rm -rf"));
  assert.ok(commandsProblem("$(x)"));
  for (const ok of ["", "90d", "12w", "6m", "1y", "30"]) assert.equal(periodProblem(ok), undefined, ok);
  for (const bad of ["0", "-1d", "d", "90 days", "1e3", "99999d"]) assert.ok(periodProblem(bad), bad);
  for (const ok of ["", "2027-03-01", "90d"]) assert.equal(expiryProblem(ok), undefined, ok);
  for (const bad of ["tomorrow", "30", "--check"]) assert.ok(expiryProblem(bad), bad);
});

test("arguments: names and options only, as separate words", () => {
  assert.deepEqual(addArgs({ name: "GITHUB_TOKEN" }), ["add", "GITHUB_TOKEN", "--stdin"]);
  assert.deepEqual(addArgs({ name: "K", commands: "gh, tofu", period: "90D" }), [
    "add",
    "K",
    "--stdin",
    "--for=gh,tofu",
    "--rotate-every=90d",
  ]);
  assert.deepEqual(replaceArgs({ name: "K" }), ["rotate", "K", "--stdin"]);
  assert.deepEqual(replaceArgs({ name: "K", test: true, expires: "2027-03-01" }), [
    "rotate",
    "K",
    "--stdin",
    "--check",
    "--expires=2027-03-01",
  ]);
});

test("text from outside is cleaned and has no secret in it", () => {
  assert.equal(clean("a\u001b[1mb\u0000c\n\n\n\nd"), "abc\n\nd");
  assert.equal(clean("x".repeat(500), 10), "xxxxxxxxxx…");
  assert.equal(clean("the key is s3cr3t-value ok", 100, ["s3cr3t-value"]), "the key is [removed] ok");
  assert.equal(
    sentence("ocluso: token FOO already exists; use rotate\n\nUsage: ..."),
    "Token FOO already exists; use rotate",
  );
  assert.equal(sentence("error: bad expiry"), "Bad expiry");
});

test("versions", () => {
  assert.equal(parseVersion("ocluso 0.10.0\n"), "0.10.0");
  assert.equal(parseVersion("hello"), undefined);
  assert.ok(compareVersions("0.10.0", "0.9.0") > 0);
  assert.ok(compareVersions("0.9.0", "0.9") === 0);
});

test("the environment for ocluso has no agent marker and finds the usual folders", () => {
  const env = childEnv(
    { PATH: "/usr/bin", CLAUDECODE: "1", OCLUSO_AGENT: "x", CODEX_CI: "1", SHLVL: "3", KEEP: "yes", UNDEF: undefined },
    "/home/x",
  );
  for (const m of AGENT_MARKERS) assert.equal(env[m], undefined, m);
  assert.equal(env.SHLVL, undefined);
  assert.equal(env.KEEP, "yes");
  assert.ok(env.PATH.split(":").includes("/opt/homebrew/bin"));
  assert.ok(env.PATH.split(":").includes("/home/x/.local/bin"));
  assert.ok(env.PATH.endsWith("/usr/bin"));
});

test("the marker list matches the one in ocluso", { skip: !fs.existsSync(detect()) }, () => {
  const source = fs.readFileSync(detect(), "utf8");
  const theirs = [...source.matchAll(/\{"([A-Z0-9_]+)",/g)].map((m) => m[1]);
  assert.ok(theirs.length > 5);
  assert.deepEqual([...AGENT_MARKERS].sort(), theirs.sort());
});

function detect(): string {
  return path.join(process.cwd(), "..", "internal", "agent", "detect.go"); // `npm test` runs in raycast/
}
