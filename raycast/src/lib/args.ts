// Checks and argument lists for `ocluso add` and `ocluso rotate`. Only names, dates and commands are
// ever put in an argument list: the value goes in on stdin (see run.ts).

const NAME = /^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$/; // internal/keyring: validName
const COMMAND = /^[A-Za-z0-9_][A-Za-z0-9_.+-]*$/; // internal/store: cmdRe
const RUN_OF_LETTERS_AND_DIGITS = /[A-Za-z0-9]{24,}/g;

/** A pasted key looks like a long unbroken run of letters and digits. Same idea as ocluso's own check. */
export function looksLikeKey(name: string): boolean {
  return (name.match(RUN_OF_LETTERS_AND_DIGITS) ?? []).some((r) => /\d/.test(r) && /[A-Za-z]/.test(r));
}

/** Returns what is wrong with a name, or undefined. Never repeats the name: it may be a key. */
export function nameProblem(name: string, value?: string): string | undefined {
  if (name === "") return "Give the key a name, such as GITHUB_TOKEN";
  if (name.toLowerCase().startsWith("_ocluso")) return "Names that start with _ocluso are ocluso's own";
  if (value && name === value.trim()) return "That is the key itself, not a name. Type the key in the other field";
  if (looksLikeKey(name)) return "That looks like a key, not a name. Type the key in the other field";
  if (!NAME.test(name)) return "Use letters, digits, _ . and - (up to 128, not starting with . or -)";
  return undefined;
}

export function valueProblem(value: string): string | undefined {
  const v = value.trim();
  if (v === "") return "Type or paste the key";
  if (/[\n\r\0]/.test(v)) return "A key is one line";
  if (v.length > 100_000) return "That is too long for a key";
  return undefined;
}

/** "gh, tofu" gives ["gh", "tofu"]. */
export function splitCommands(text: string): string[] {
  return text
    .split(/[,\s]+/)
    .map((c) => c.trim())
    .filter(Boolean);
}

export function commandsProblem(text: string): string | undefined {
  const bad = splitCommands(text).find((c) => !COMMAND.test(c) || c.length >= 64);
  return bad === undefined ? undefined : "Commands are program names such as gh or tofu, separated by commas";
}

/** The length of a rotation period, as ocluso reads it: 90d, 12w, 6m, 1y or a number of days. */
export function periodProblem(text: string): string | undefined {
  const t = text.trim().toLowerCase();
  if (t === "") return undefined;
  return /^[1-9][0-9]{0,3}[dwmy]?$/.test(t) ? undefined : "Use something like 90d, 12w, 6m or 1y";
}

/** An expiry date or a length of time: 2027-03-01, or 90d. */
export function expiryProblem(text: string): string | undefined {
  const t = text.trim().toLowerCase();
  if (t === "" || /^\d{4}-\d{2}-\d{2}$/.test(t)) return undefined;
  return /^[1-9][0-9]{0,3}[dwmy]$/.test(t) ? undefined : "Use a date such as 2027-03-01, or a length such as 90d";
}

export type AddInput = { name: string; commands?: string; period?: string };

/** The arguments for adding a key. The value is not here. */
export function addArgs(i: AddInput): string[] {
  const out = ["add", i.name, "--stdin"];
  const commands = splitCommands(i.commands ?? "");
  if (commands.length > 0) out.push(`--for=${commands.join(",")}`);
  const period = (i.period ?? "").trim().toLowerCase();
  if (period !== "") out.push(`--rotate-every=${period}`);
  return out;
}

export type ReplaceInput = { name: string; test?: boolean; expires?: string };

/** The arguments for replacing a key's value. The value is not here. */
export function replaceArgs(i: ReplaceInput): string[] {
  const out = ["rotate", i.name, "--stdin"];
  if (i.test) out.push("--check");
  const expires = (i.expires ?? "").trim().toLowerCase();
  if (expires !== "") out.push(`--expires=${expires}`);
  return out;
}
