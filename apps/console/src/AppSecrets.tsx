import { defaultCopy } from "@humagen/components";
import type { Client, ToolCredentialInput } from "./api.ts";
import { field, Label, Segmented } from "./ui.tsx";

const words = defaultCopy.installedApps.credentials;

/**
 * Where an app's credentials come from: the platform's own configuration,
 * this workspace's secret store, or a name in the server's environment the
 * platform gave this workspace.
 */
export type SecretSource = "platform" | "stored" | "reference";

/** One secret an app needs: its name, how one starts, and what a reference to one looks like. */
export interface SecretAsk<K extends string = string> {
  id: K;
  label: string;
  hint?: string;
  starts?: string;
  reference: string;
  /** Written over several lines, as a private key is. */
  lines?: boolean;
}

/** What an app that is sent events needs: the token it acts with and the secret its events are signed with. */
export function webhookAsks(surface: Client["surface"]): SecretAsk<"token" | "signing_secret">[] {
  const github = surface === "github";
  return [
    {
      id: "token",
      label: github ? words.key : words.bot,
      hint: github ? words.keyHint : undefined,
      starts: github ? undefined : "xoxb-",
      reference: github ? "env:HUMAGEN_GITHUB_TOKEN" : "env:HUMAGEN_SLACK_TOKEN",
      lines: github,
    },
    {
      id: "signing_secret",
      label: github ? words.webhook : words.signing,
      reference: github ? "env:HUMAGEN_GITHUB_WEBHOOK_SECRET" : "env:HUMAGEN_SLACK_SIGNING_SECRET",
    },
  ];
}

/** What was typed, as the API takes it. One left empty is left out, so the one in use stays. */
export function secretInputs<K extends string>(
  source: SecretSource,
  given: Partial<Record<K, string>>,
): Partial<Record<K, ToolCredentialInput>> {
  const out: Partial<Record<K, ToolCredentialInput>> = {};
  for (const id of Object.keys(given) as K[]) {
    const text = given[id]?.trim();
    if (text) out[id] = source === "reference" ? { ref: text } : { value: text };
  }
  return out;
}

/** The one choice of where an app's credentials come from, and a field for each it then needs. */
export function SecretFields<K extends string>({
  asks,
  sources,
  source,
  given,
  keep = false,
  onChange,
}: {
  asks: SecretAsk<K>[];
  sources: SecretSource[];
  source: SecretSource;
  given: Partial<Record<K, string>>;
  /** The app has credentials already, so an empty field changes nothing. */
  keep?: boolean;
  onChange: (source: SecretSource, given: Partial<Record<K, string>>) => void;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex min-w-0 flex-col items-start gap-1">
        <span aria-hidden className="font-medium text-aui-muted text-aui-xs">
          {words.source}
        </span>
        <Segmented<SecretSource>
          label={words.source}
          value={source}
          options={sources.map((id) => ({ id, label: words.sources[id] }))}
          // What was typed as a secret is never shown again as a reference.
          onChange={(next) => onChange(next, {})}
        />
        <span className="text-aui-2xs text-aui-muted">{words.sourceHint[source]}</span>
      </div>
      {source !== "platform" &&
        asks.map((ask) => {
          const secret = source === "stored";
          const input = {
            autoComplete: "off",
            spellCheck: false,
            value: given[ask.id] ?? "",
            placeholder: secret ? ask.starts : ask.reference,
            onChange: (e: { target: { value: string } }) =>
              onChange(source, { ...given, [ask.id]: e.target.value }),
          };
          return (
            <Label
              key={ask.id}
              text={ask.label}
              hint={keep ? words.keep : secret ? ask.hint : undefined}
            >
              {secret && ask.lines ? (
                <textarea
                  {...input}
                  rows={4}
                  className={`${field} h-auto min-h-24 py-2 font-mono text-aui-xs`}
                />
              ) : (
                <input {...input} type={secret ? "password" : "text"} className={field} />
              )}
            </Label>
          );
        })}
    </div>
  );
}
