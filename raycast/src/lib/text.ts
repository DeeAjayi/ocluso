/** Text from another program or from a provider: no control characters, a limit, and no secret. */
export function clean(text: string, max = 300, secrets: string[] = []): string {
  let s = text;
  for (const v of secrets) {
    if (v.length >= 4) s = s.split(v).join("[removed]");
  }
  // eslint-disable-next-line no-control-regex
  s = s.replace(/\x1b\[[0-9;]*[A-Za-z]/g, "").replace(/[\x00-\x08\x0b-\x1f\x7f]/g, "");
  s = s
    .replace(/[ \t]+/g, " ")
    .replace(/\n{3,}/g, "\n\n")
    .trim();
  return s.length > max ? s.slice(0, max).trimEnd() + "…" : s;
}

/** An error line from ocluso, as a short sentence: no "ocluso: " in front, a capital letter at the start. */
export function sentence(stderr: string, secrets: string[] = []): string {
  let s = clean(stderr, 600, secrets);
  for (const prefix of ["ocluso: ", "error: "]) {
    if (s.startsWith(prefix)) s = s.slice(prefix.length);
  }
  // The help that follows an error is for a terminal.
  s = s.split("\n\n")[0].trim();
  const first = s.split(/\s/)[0] ?? "";
  // A sentence starts with a capital, but a key name stays as it is.
  return /^[A-Za-z]+$/.test(first) ? s.charAt(0).toUpperCase() + s.slice(1) : s;
}
