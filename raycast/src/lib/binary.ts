import fs from "node:fs/promises";
import { constants } from "node:fs";
import os from "node:os";

/** Where an installed ocluso is looked for (the same places as the Mac app). */
export function installPaths(home: string = os.homedir()): string[] {
  return [`${home}/.local/bin/ocluso`, "/opt/homebrew/bin/ocluso", "/usr/local/bin/ocluso"];
}

/** The copy inside the Mac app, used only if none is installed. */
export function bundledPaths(home: string = os.homedir()): string[] {
  return [
    "/Applications/Ocluso.app/Contents/Resources/ocluso",
    `${home}/Applications/Ocluso.app/Contents/Resources/ocluso`,
  ];
}

export async function isExecutable(path: string): Promise<boolean> {
  try {
    if (!(await fs.stat(path)).isFile()) return false;
    await fs.access(path, constants.X_OK);
    return true;
  } catch {
    return false;
  }
}

/** "ocluso 0.9.0" gives "0.9.0". */
export function parseVersion(output: string): string | undefined {
  const last = output.trim().split(/\s+/).pop();
  return last && /^\d/.test(last) ? last : undefined;
}

/** Compares "0.10.0" with "0.9.0" number by number. */
export function compareVersions(a: string, b: string): number {
  const x = a.split(/[.-]/).map((n) => parseInt(n, 10) || 0);
  const y = b.split(/[.-]/).map((n) => parseInt(n, 10) || 0);
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = (x[i] ?? 0) - (y[i] ?? 0);
    if (d !== 0) return d;
  }
  return 0;
}

export type FindOptions = {
  installed?: string[];
  bundled?: string[];
  /** Asks a program for its version. Only called when more than one is installed. */
  version?: (path: string) => Promise<string | undefined>;
};

/**
 * An installed ocluso wins over the copy in the app, because shims and agent settings point at the
 * one that wrote them. Of several installed, the newest wins; on a tie, the first. Same as the app.
 */
export async function findBinary(opts: FindOptions = {}): Promise<string | undefined> {
  const found: string[] = [];
  for (const p of opts.installed ?? installPaths()) if (await isExecutable(p)) found.push(p);
  if (found.length === 1 || (found.length > 1 && !opts.version)) return found[0];
  if (found.length > 1) {
    const versions = await Promise.all(found.map((p) => opts.version!(p).catch(() => undefined)));
    let best = 0;
    for (let i = 1; i < found.length; i++) {
      if (compareVersions(versions[i] ?? "", versions[best] ?? "") > 0) best = i;
    }
    return found[best];
  }
  for (const p of opts.bundled ?? bundledPaths()) if (await isExecutable(p)) return p;
  return undefined;
}
