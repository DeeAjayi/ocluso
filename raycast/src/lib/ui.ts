import { getApplications, open, showToast, Toast } from "@raycast/api";
import { OclusoError } from "./ocluso.ts";

/** The bundle id of the Mac app (gui/build-app.sh). */
const APP_ID = "dev.ocluso.app";

/** An error as a short line for a toast. Anything that is not ours gets a plain sentence: it may carry text we did not write. */
export function message(e: unknown): string {
  return e instanceof OclusoError ? e.message : "Something went wrong. Try again.";
}

export async function fail(title: string, e: unknown): Promise<void> {
  await showToast({ style: Toast.Style.Failure, title, message: message(e) });
}

export async function openApp(): Promise<void> {
  try {
    const app = (await getApplications()).find((a) => a.bundleId === APP_ID);
    if (!app) throw new Error("not installed");
    await open(app.path);
  } catch {
    await showToast({ style: Toast.Style.Failure, title: "The Ocluso app was not found" });
  }
}
