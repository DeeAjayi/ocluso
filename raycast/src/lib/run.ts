import { execFile } from "node:child_process";
import os from "node:os";

export type Result = {
  /** null if the program did not start or was stopped. */
  code: number | null;
  stdout: string;
  stderr: string;
  timedOut: boolean;
  /** The program could not be started at all. */
  failedToStart?: string;
};

export type RunOptions = {
  /** Goes to the program's standard input, and nowhere else. */
  stdin?: string;
  timeoutMs: number;
  env: Record<string, string>;
};

const MAX_OUTPUT = 4 * 1024 * 1024;

/**
 * Starts a program with a list of arguments, never through a shell. The only way a value gets to
 * the program is stdin. Without stdin the input is closed at once, so nothing waits on it.
 */
export function run(exe: string, args: string[], opts: RunOptions): Promise<Result> {
  return new Promise((resolve) => {
    const done = (error: unknown, stdout: string, stderr: string) => {
      const e = error as (NodeJS.ErrnoException & { killed?: boolean; code?: number | string }) | null;
      if (!e) return resolve({ code: 0, stdout, stderr, timedOut: false });
      if (typeof e.code === "number") return resolve({ code: e.code, stdout, stderr, timedOut: false });
      if (e.killed) return resolve({ code: null, stdout, stderr, timedOut: true });
      resolve({ code: null, stdout, stderr, timedOut: false, failedToStart: e.code ? String(e.code) : "unknown" });
    };
    try {
      const child = execFile(
        exe,
        args,
        {
          env: opts.env,
          cwd: os.homedir(), // not a project folder: its settings are not what this is about
          timeout: opts.timeoutMs,
          killSignal: "SIGKILL",
          maxBuffer: MAX_OUTPUT,
          encoding: "utf8",
        },
        done,
      );
      // A program that stops without reading its input must not bring this down.
      child.stdin?.on("error", () => undefined);
      child.stdin?.end(opts.stdin ?? "");
    } catch (e) {
      done(e, "", ""); // some start errors are thrown, not given to the callback
    }
  });
}
