import { Detail } from "@raycast/api";
import { usePromise } from "@raycast/utils";
import { KeyForm } from "./components/KeyForm.tsx";
import { ocluso } from "./lib/ocluso.ts";
import { message } from "./lib/ui.ts";

export default function ReplaceKey() {
  const { data, error, isLoading } = usePromise(() => ocluso.list(), []);
  if (isLoading) return <Detail isLoading markdown="" />;
  if (error || !data) return <Detail markdown={`# Could not read your keys\n\n${message(error)}`} />;
  const names = data.keys.filter((k) => !k.notReplaceableHere).map((k) => k.name);
  if (names.length === 0) return <Detail markdown="# No keys to replace here\n\nAdd one with the Add a Key command." />;
  return <KeyForm existing={names} />;
}
