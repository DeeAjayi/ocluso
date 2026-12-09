import { Action, ActionPanel, Color, Icon, Keyboard, List, showToast, Toast } from "@raycast/api";
import { usePromise } from "@raycast/utils";
import { KeyForm } from "./components/KeyForm.tsx";
import {
  describe,
  LABELS,
  pageFor,
  splitByAttention,
  statusOf,
  type Key,
  type Provider,
  type Status,
} from "./lib/keys.ts";
import { ocluso } from "./lib/ocluso.ts";
import { fail, message, openApp } from "./lib/ui.ts";

const COLORS: Record<Status, Color> = {
  expired: Color.Red,
  rejected: Color.Red,
  overdue: Color.Orange,
  expiring: Color.Orange,
  check_failed: Color.Yellow,
  unchecked: Color.SecondaryText,
  fine: Color.Green,
};

async function load() {
  const [list, providers] = await Promise.all([ocluso.list(), ocluso.providers()]);
  return { keys: list.keys, providers };
}

export default function Keys() {
  const { data, error, isLoading, revalidate } = usePromise(load, []);
  const { attention, others } = splitByAttention(data?.keys ?? []);

  async function check(name: string) {
    const toast = await showToast({ style: Toast.Style.Animated, title: `Checking ${name}` });
    try {
      const r = await ocluso.check(name);
      toast.style = r.status === "valid" ? Toast.Style.Success : Toast.Style.Failure;
      toast.title = r.status === "valid" ? `${name} works` : `${name}: ${r.status}`;
      toast.message = r.message || r.identity;
    } catch (e) {
      toast.hide();
      await fail(`Could not check ${name}`, e);
    }
    revalidate();
  }

  const row = (k: Key, providers: Provider[]) => {
    const status = statusOf(k);
    const page = pageFor(k, providers);
    return (
      <List.Item
        key={k.name}
        title={k.name}
        subtitle={describe(k)}
        keywords={[LABELS[status], k.provider ?? "", ...k.commands]}
        accessories={[{ tag: { value: LABELS[status], color: COLORS[status] } }]}
        actions={
          <ActionPanel>
            <Action title="Check Key" icon={Icon.CheckCircle} onAction={() => check(k.name)} />
            {!k.notReplaceableHere && (
              <Action.Push
                title="Replace Key"
                icon={Icon.ArrowClockwise}
                shortcut={{ modifiers: ["cmd", "opt"], key: "r" }}
                target={<KeyForm fixedName={k.name} onDone={revalidate} />}
              />
            )}
            {page && (
              <Action.OpenInBrowser
                title="Open the Page to Make a New Key"
                url={page}
                shortcut={Keyboard.Shortcut.Common.Open}
              />
            )}
            <Action
              title="Open the Ocluso App"
              icon={Icon.AppWindow}
              onAction={openApp}
              shortcut={Keyboard.Shortcut.Common.OpenWith}
            />
            <Action
              title="Reload"
              icon={Icon.RotateClockwise}
              onAction={revalidate}
              shortcut={Keyboard.Shortcut.Common.Refresh}
            />
          </ActionPanel>
        }
      />
    );
  };

  return (
    <List isLoading={isLoading} searchBarPlaceholder="Search your keys">
      {error ? (
        <List.EmptyView icon={Icon.ExclamationMark} title="Could not read your keys" description={message(error)} />
      ) : (
        <>
          <List.Section title="Needs attention">{attention.map((k) => row(k, data?.providers ?? []))}</List.Section>
          <List.Section title="Other keys">{others.map((k) => row(k, data?.providers ?? []))}</List.Section>
          <List.EmptyView title="No keys yet" description="Add one with the Add a Key command." />
        </>
      )}
    </List>
  );
}
