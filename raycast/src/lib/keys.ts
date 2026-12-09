import { clean } from "./text.ts";

/** What `ocluso list --json` says about a key. Only what this extension uses; there is never a value. */
export type Key = {
  name: string;
  provider?: string;
  apiUrl?: string;
  commands: string[];
  expiresAt?: Date;
  rotationDue?: Date;
  lastCheck?: { status: string; message: string; at?: Date };
  healthStatus: string;
  healthLevel: number;
  reasons: string[];
  /** Another secret manager, an AWS login, a key file or a Kubernetes login holds it: no value to type here. */
  notReplaceableHere: boolean;
};

export type List = { keys: Key[]; agentContext: boolean };

export type Provider = { name: string; label: string; page?: string };

type Json = Record<string, unknown>;
const obj = (v: unknown): Json | undefined =>
  v && typeof v === "object" && !Array.isArray(v) ? (v as Json) : undefined;
const str = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined);
const date = (v: unknown): Date | undefined => {
  const s = str(v);
  const d = s ? new Date(s) : undefined;
  return d && !isNaN(d.getTime()) ? d : undefined;
};

export function parseList(text: string): List {
  let root: Json | undefined;
  try {
    root = obj(JSON.parse(text));
  } catch {
    root = undefined;
  }
  if (!root || !Array.isArray(root.tokens))
    throw new Error("ocluso gave an answer this extension does not understand. Update both.");
  const keys: Key[] = [];
  for (const raw of root.tokens) {
    const t = obj(raw);
    const name = str(t?.name);
    if (!t || !name) continue;
    const health = obj(t.health);
    const last = obj(t.last_check);
    keys.push({
      name,
      provider: str(t.provider),
      apiUrl: str(t.api_url),
      commands: Array.isArray(t.commands) ? t.commands.filter((c): c is string => typeof c === "string") : [],
      expiresAt: date(t.expires_at),
      rotationDue: date(health?.rotation_due),
      lastCheck: last
        ? { status: str(last.status) ?? "", message: str(last.message) ?? "", at: date(last.at) }
        : undefined,
      healthStatus: str(health?.status) ?? "unchecked",
      healthLevel: typeof health?.level === "number" ? health.level : 0,
      reasons: Array.isArray(health?.reasons) ? health.reasons.filter((r): r is string => typeof r === "string") : [],
      notReplaceableHere: Boolean(t.from || t.aws_profile || t.key_file || obj(t.kube)),
    });
  }
  return { keys, agentContext: root.agent_context === true };
}

export function parseProviders(text: string): Provider[] {
  try {
    const list = obj(JSON.parse(text))?.providers;
    if (!Array.isArray(list)) return [];
    return list.flatMap((p) => {
      const o = obj(p);
      const name = str(o?.name);
      return o && name ? [{ name, label: str(o.label) ?? name, page: str(o.page) }] : [];
    });
  } catch {
    return [];
  }
}

/** Where to make a new key. Only the provider's own https page: `api_url` is editable, so no link from it. */
export function pageFor(key: Key, providers: Provider[]): string | undefined {
  if (key.apiUrl) return undefined;
  const page = providers.find((p) => p.name === key.provider)?.page;
  if (!page) return undefined;
  try {
    return new URL(page).protocol === "https:" ? page : undefined;
  } catch {
    return undefined;
  }
}

export type Status = "expired" | "rejected" | "overdue" | "expiring" | "check_failed" | "unchecked" | "fine";

/** Worst first: this is also the list order. */
export const STATUS_ORDER: Status[] = [
  "expired",
  "rejected",
  "overdue",
  "expiring",
  "check_failed",
  "unchecked",
  "fine",
];

export const NEEDS_ATTENTION: Status[] = ["expired", "rejected", "overdue", "expiring"];

export function statusOf(k: Key): Status {
  if (k.healthStatus === "expired") return "expired";
  if (k.lastCheck?.status === "invalid" || k.healthStatus === "invalid") return "rejected";
  if (k.healthStatus === "rotation_overdue") return "overdue";
  if (k.healthStatus === "expiring" || k.healthStatus === "rotation_due") return "expiring";
  if (k.healthStatus === "check_error") return "check_failed";
  if (k.lastCheck?.status !== "valid") return "unchecked";
  return "fine";
}

export function needsAttention(k: Key): boolean {
  return NEEDS_ATTENTION.includes(statusOf(k));
}

export const LABELS: Record<Status, string> = {
  expired: "Expired",
  rejected: "Rejected",
  overdue: "Overdue",
  expiring: "Expiring",
  check_failed: "Check failed",
  unchecked: "Not checked",
  fine: "Fine",
};

/** Needs attention first, worst first; the soonest end first within a group; then by name. */
export function sortKeys(keys: Key[]): Key[] {
  const end = (k: Key) => Math.min(k.expiresAt?.getTime() ?? Infinity, k.rotationDue?.getTime() ?? Infinity);
  return [...keys].sort(
    (a, b) =>
      STATUS_ORDER.indexOf(statusOf(a)) - STATUS_ORDER.indexOf(statusOf(b)) ||
      end(a) - end(b) ||
      a.name.localeCompare(b.name),
  );
}

export function splitByAttention(keys: Key[]): { attention: Key[]; others: Key[] } {
  const sorted = sortKeys(keys);
  return { attention: sorted.filter(needsAttention), others: sorted.filter((k) => !needsAttention(k)) };
}

const day = (d: Date) => d.toISOString().slice(0, 10);

/** A short line for the list. Never longer than it needs to be. */
export function describe(k: Key, now: Date = new Date()): string {
  const days = (d: Date) => Math.round((d.getTime() - now.getTime()) / 86_400_000);
  switch (statusOf(k)) {
    case "expired":
      return k.expiresAt ? `Expired ${day(k.expiresAt)}` : "Expired";
    case "rejected":
      return clean(k.lastCheck?.message ? `Rejected: ${k.lastCheck.message}` : "Rejected by its provider", 120);
    case "overdue":
      return k.rotationDue ? `Replace it: was due ${day(k.rotationDue)}` : "Replace it: overdue";
    case "expiring": {
      const ends = [k.expiresAt, k.rotationDue]
        .filter((d): d is Date => !!d)
        .sort((a, b) => a.getTime() - b.getTime())[0];
      if (!ends) return "Expiring soon";
      const verb = k.rotationDue && ends === k.rotationDue && ends !== k.expiresAt ? "Replace by" : "Expires";
      return `${verb} ${day(ends)} (${days(ends) <= 0 ? "today" : `in ${days(ends)} days`})`;
    }
    case "check_failed":
      return "The last check could not finish";
    case "unchecked":
      return k.provider || k.lastCheck ? "Not checked yet" : "Cannot be checked";
    case "fine":
      return k.expiresAt ? `Works, until ${day(k.expiresAt)}` : "Works";
  }
}

export type CheckResult = { status: string; message: string; identity?: string };

/** What `ocluso check NAME --json` says: the first result. Provider text is cleaned. */
export function parseCheck(text: string): CheckResult {
  let r: Json | undefined;
  try {
    const first = (obj(JSON.parse(text))?.results as unknown[] | undefined)?.[0];
    r = obj(obj(first)?.result);
  } catch {
    r = undefined;
  }
  const status = str(r?.status);
  if (!r || !status) throw new Error("ocluso gave an answer this extension does not understand. Update both.");
  return {
    status,
    message: clean(str(r.message) ?? "", 200),
    identity: str(r.identity) ? clean(str(r.identity)!, 80) : undefined,
  };
}
