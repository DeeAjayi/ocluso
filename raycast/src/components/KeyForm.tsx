import { Action, ActionPanel, Form, Icon, popToRoot, showToast, Toast, useNavigation } from "@raycast/api";
import { useState } from "react";
import { commandsProblem, expiryProblem, nameProblem, periodProblem, valueProblem } from "../lib/args.ts";
import { ocluso } from "../lib/ocluso.ts";
import { fail } from "../lib/ui.ts";

// No `enableDrafts` and no `storeValue` anywhere in these forms: Raycast keeps no copy of what is typed.
// The value is read from the form once, handed to ocluso on stdin, and the field is cleared.

type Values = { name?: string; value: string; commands?: string; period?: string; test?: boolean; expires?: string };

/** Add a key, or (with `existing`) give a key a new value. */
export function KeyForm(props: { existing?: string[]; fixedName?: string; onDone?: () => void }) {
  const replacing = props.existing !== undefined || props.fixedName !== undefined;
  const { pop } = useNavigation();
  const [name, setName] = useState<string | undefined>(props.fixedName ?? props.existing?.[0]);
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [errors, setErrors] = useState<Record<string, string | undefined>>({});

  async function submit(v: Values) {
    if (busy) return;
    const key = replacing ? name : (v.name ?? "").trim();
    const found = {
      name: nameProblem(key ?? "", v.value),
      value: valueProblem(v.value),
      commands: replacing ? undefined : commandsProblem(v.commands ?? ""),
      period: replacing ? undefined : periodProblem(v.period ?? ""),
      expires: replacing ? expiryProblem(v.expires ?? "") : undefined,
    };
    setErrors(found);
    if (Object.values(found).some(Boolean) || !key) return;
    setBusy(true);
    const toast = await showToast({
      style: Toast.Style.Animated,
      title: replacing ? "Replacing the key" : "Adding the key",
    });
    try {
      const said = replacing
        ? await ocluso.replace({ name: key, test: v.test, expires: v.expires }, v.value)
        : await ocluso.add({ name: key, commands: v.commands, period: v.period }, v.value);
      setValue(""); // the value is gone from this window as soon as it is stored
      toast.style = Toast.Style.Success;
      toast.title = said;
      props.onDone?.();
      if (props.fixedName !== undefined) pop();
      else await popToRoot();
    } catch (e) {
      toast.hide();
      await fail(replacing ? "Could not replace the key" : "Could not add the key", e);
      setBusy(false); // the value stays in the field so it can be tried again
    }
  }

  return (
    <Form
      navigationTitle={replacing ? "Replace a Key" : "Add a Key"}
      isLoading={busy}
      actions={
        <ActionPanel>
          <Action.SubmitForm title={replacing ? "Replace Key" : "Add Key"} icon={Icon.Key} onSubmit={submit} />
        </ActionPanel>
      }
    >
      {props.fixedName !== undefined ? (
        <Form.Description title="Key" text={props.fixedName} />
      ) : replacing ? (
        <Form.Dropdown id="name" title="Key" value={name} onChange={setName}>
          {(props.existing ?? []).map((n) => (
            <Form.Dropdown.Item key={n} value={n} title={n} />
          ))}
        </Form.Dropdown>
      ) : (
        <Form.TextField
          id="name"
          title="Name"
          placeholder="GITHUB_TOKEN"
          error={errors.name}
          onChange={() => setErrors({})}
        />
      )}
      <Form.PasswordField
        id="value"
        title="Key"
        placeholder={replacing ? "The new value" : "Paste the key"}
        value={value}
        onChange={(v) => {
          setValue(v);
          setErrors({});
        }}
        error={errors.value ?? (replacing ? errors.name : undefined)}
        info="The value passes through Raycast on its way to Ocluso. It is not saved, not copied and not kept as a draft."
      />
      {replacing ? (
        <>
          <Form.Checkbox id="test" label="Ask the provider whether it works first" defaultValue={false} />
          <Form.TextField
            id="expires"
            title="Expires"
            placeholder="2027-03-01 or 90d (optional)"
            error={errors.expires}
            onChange={() => setErrors({})}
          />
        </>
      ) : (
        <>
          <Form.TextField
            id="commands"
            title="Commands"
            placeholder="gh, tofu (optional)"
            error={errors.commands}
            onChange={() => setErrors({})}
            info="Programs that may get this key without asking."
          />
          <Form.TextField
            id="period"
            title="Replace every"
            placeholder="90d (optional)"
            error={errors.period}
            onChange={() => setErrors({})}
          />
        </>
      )}
    </Form>
  );
}
