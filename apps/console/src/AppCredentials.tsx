import { defaultCopy } from "@humagen/components";
import { toast } from "@humagen/renderweb/ui/sonner";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type FormEvent, useEffect, useState } from "react";
import {
  type SecretAsk,
  SecretFields,
  type SecretSource,
  secretInputs,
  webhookAsks,
} from "./AppSecrets.tsx";
import { api, type Client, type SecretRef } from "./api.ts";
import { appApi } from "./appApi.ts";
import { refusal } from "./appFacts.ts";
import { type ConnectionPreset, connectionApi } from "./connectionApi.ts";
import { startConsent } from "./consentStart.ts";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { button, Problem, primary } from "./ui.tsx";

const words = defaultCopy.installedApps.credentials;
const said = defaultCopy.installedApps;

/**
 * What an app signs in to its surface with, and how to change it. A secret is
 * written and never read back, so a row says only where it comes from: the
 * platform, this workspace, or a name in the server's environment. An
 * installation has what its sign-in granted, renewed by signing in again.
 */
export function AppCredentials({
  client,
  canWrite,
  onChanged,
}: {
  client: Client;
  canWrite: boolean;
  onChanged: (client: Client) => void;
}) {
  const [open, setOpen] = useState(false);
  if (client.managed === "installation") return <Granted client={client} canWrite={canWrite} />;
  return (
    <SettingsGroup
      title={words.title}
      actions={
        canWrite && (
          <button type="button" className={button} onClick={() => setOpen(true)}>
            {words.change}
          </button>
        )
      }
    >
      {keptBy(client).map(({ ask, ref }) => (
        <SettingRow
          key={ask.id}
          label={ask.label}
          control={
            <span className="break-all text-aui-sm text-aui-muted">
              {ref?.ref ??
                (client.managed && !(client.managed === "app" && ref?.set)
                  ? words.sources.platform
                  : ref?.set
                    ? words.stored
                    : words.missing)}
            </span>
          }
        />
      ))}
      <Drawer open={open} title={words.changeTitle} onClose={() => setOpen(false)}>
        <ChangeForm
          client={client}
          onClose={() => setOpen(false)}
          onSaved={(saved) => {
            setOpen(false);
            onChanged(saved);
            toast.success(client.managed === "app" ? words.restarting : words.saved);
          }}
        />
      </Drawer>
    </SettingsGroup>
  );
}

type Secret = "bot_token" | "app_token" | "token" | "signing_secret";

/** The Slack app the server starts signs in with two tokens and is sent no events, so it has no signing secret. */
const SERVER_ASKS: SecretAsk<Secret>[] = [
  {
    id: "bot_token",
    label: words.bot,
    starts: "xoxb-",
    reference: "env:HUMAGEN_SLACK_BOT_TOKEN",
  },
  {
    id: "app_token",
    label: words.appToken,
    starts: "xapp-",
    reference: "env:HUMAGEN_SLACK_APP_TOKEN",
  },
];

/** Each credential an app has, with where the one in use is kept. */
function keptBy(client: Client): { ask: SecretAsk<Secret>; ref?: SecretRef }[] {
  const { token, signing_secret, app_token } = client.credentials;
  const refs: Record<Secret, SecretRef | undefined> = {
    bot_token: token,
    app_token,
    token,
    signing_secret,
  };
  const asks: SecretAsk<Secret>[] =
    client.managed === "app" ? SERVER_ASKS : webhookAsks(client.surface);
  return asks.map((ask) => ({ ask, ref: refs[ask.id] }));
}

function ChangeForm({
  client,
  onClose,
  onSaved,
}: {
  client: Client;
  onClose: () => void;
  onSaved: (client: Client) => void;
}) {
  const served = client.managed === "app";
  const kept = keptBy(client);
  const set = kept.filter((k) => k.ref?.set);
  const [source, setSource] = useState<SecretSource>(
    served && !set.length ? "platform" : set.some((k) => k.ref?.ref) ? "reference" : "stored",
  );
  const [given, setGiven] = useState<Partial<Record<Secret, string>>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;
    const { bot_token, app_token, token, signing_secret } = secretInputs(source, given);
    // Already the platform's: there is nothing to change.
    if (source === "platform" && !set.length) return onClose();
    if (source !== "platform" && !bot_token && !app_token && !token && !signing_secret)
      return setProblem(words.oneNeeded);
    setBusy(true);
    setProblem(null);
    try {
      onSaved(
        source === "platform"
          ? await appApi.resetAppTokens(client.id)
          : served
            ? await appApi.setAppTokens(client.id, { bot_token, app_token })
            : await api.saveClient(client, client.enabled, { token, signing_secret }),
      );
    } catch (e) {
      setProblem(refusal(e));
      setBusy(false);
    }
  };
  return (
    <form
      aria-label={words.changeTitle}
      className="flex min-w-0 flex-1 flex-col gap-4"
      onSubmit={(e) => void submit(e)}
    >
      <Problem message={problem} />
      <SecretFields
        asks={kept.map((k) => k.ask)}
        sources={served ? ["platform", "stored", "reference"] : ["stored", "reference"]}
        source={source}
        given={given}
        keep
        onChange={(next, typed) => {
          setSource(next);
          setGiven(typed);
        }}
      />
      {served && source !== "platform" && (
        <p className="text-aui-xs text-aui-muted">{words.checked}</p>
      )}
      <DrawerFooter>
        <button type="button" className={button} onClick={onClose}>
          {said.cancel}
        </button>
        <button type="submit" className={primary} disabled={busy}>
          {words.save}
        </button>
      </DrawerFooter>
    </form>
  );
}

/** An installation's access, given by signing in to the surface and renewed the same way. */
function Granted({ client, canWrite }: { client: Client; canWrite: boolean }) {
  const [preset, setPreset] = useState<ConnectionPreset | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    connectionApi
      .presets()
      .then((all) => live && setPreset(all.find((p) => p.id === client.surface) ?? null))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [client.surface]);
  const reconnect = async () => {
    if (!preset) return;
    setBusy(true);
    setProblem(null);
    try {
      await startConsent(preset, "workspace");
    } catch (e) {
      setProblem(refusal(e));
      setBusy(false);
    }
  };
  return (
    <SettingsGroup title={words.title}>
      <Problem message={problem} />
      <SettingRow
        label={words.granted}
        hint={words.consent[client.surface]}
        control={
          canWrite &&
          preset?.available && (
            <button
              type="button"
              className={button}
              disabled={busy}
              onClick={() => void reconnect()}
            >
              {words.reconnect}
            </button>
          )
        }
      />
    </SettingsGroup>
  );
}
