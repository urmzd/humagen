import { defaultCopy } from "@humagen/components";
import { DrawerFooter } from "@humagen/web";
import { type FormEvent, useState } from "react";
import { SecretFields, type SecretSource, secretInputs, webhookAsks } from "./AppSecrets.tsx";
import { api, type Client } from "./api.ts";
import { refusal } from "./appFacts.ts";
import type { ConnectionPreset } from "./connectionApi.ts";
import { startConsent } from "./consentStart.ts";
import { button, field, Label, Problem, primary, Segmented } from "./ui.tsx";

const words = defaultCopy.installedApps;
const list = (text: string) =>
  text
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);

/**
 * Sets an app up: by signing in to its surface where the platform can, or
 * with its own tokens. It asks only for what the app is, its account and its
 * credentials. Everything else is configured on the app's page, where it
 * starts out following the workspace.
 */
export function AppSetup({
  surface,
  preset,
  onDone,
  onClose,
}: {
  surface: Client["surface"];
  /** The surface's own sign-in, when the platform is configured for it. */
  preset?: ConnectionPreset;
  onDone: (client: Client) => void;
  onClose: () => void;
}) {
  const [way, setWay] = useState<"signIn" | "tokens">(preset?.available ? "signIn" : "tokens");
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-5">
      {preset?.available && (
        <Segmented<"signIn" | "tokens">
          label={words.setup.way}
          value={way}
          options={[
            { id: "signIn", label: words.setup.signIn },
            { id: "tokens", label: words.setup.tokens },
          ]}
          onChange={setWay}
        />
      )}
      {preset && way === "signIn" ? (
        <SignIn surface={surface} preset={preset} onClose={onClose} />
      ) : (
        <Tokens surface={surface} onDone={onDone} onClose={onClose} />
      )}
    </div>
  );
}

function SignIn({
  surface,
  preset,
  onClose,
}: {
  surface: Client["surface"];
  preset: ConnectionPreset;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const start = async () => {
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
    <>
      <p className="text-aui-sm text-aui-muted">{words.setup.signInHint[surface]}</p>
      <Problem message={problem} />
      <DrawerFooter>
        <button type="button" className={button} onClick={onClose}>
          {words.cancel}
        </button>
        <button type="button" className={primary} disabled={busy} onClick={() => void start()}>
          {words.setup.go(words.surfaces[surface])}
        </button>
      </DrawerFooter>
    </>
  );
}

function Tokens({
  surface,
  onDone,
  onClose,
}: {
  surface: Client["surface"];
  onDone: (client: Client) => void;
  onClose: () => void;
}) {
  const slack = surface === "slack";
  const [name, setName] = useState("");
  const [account, setAccount] = useState("");
  const [app, setApp] = useState("");
  const [installation, setInstallation] = useState("");
  const [source, setSource] = useState<SecretSource>("stored");
  const [given, setGiven] = useState<Partial<Record<"token" | "signing_secret", string>>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;
    const { token, signing_secret } = secretInputs(source, given);
    if (!token || !signing_secret) return setProblem(words.credentials.bothNeeded);
    setBusy(true);
    setProblem(null);
    try {
      onDone(
        await api.createClient({
          name: name.trim(),
          surface,
          identity: {
            ...(slack ? { team: account.trim() } : { owners: list(account) }),
            ...(app.trim() ? { app_id: app.trim() } : {}),
            ...(!slack && installation.trim() ? { installation: installation.trim() } : {}),
          },
          default_agent: "",
          agents: [],
          enabled: true,
          credentials: { token, signing_secret },
        }),
      );
    } catch (e) {
      setProblem(refusal(e));
      setBusy(false);
    }
  };
  return (
    <form
      aria-label={words.setup.title(words.surfaces[surface])}
      className="flex min-w-0 flex-1 flex-col gap-4"
      onSubmit={(e) => void submit(e)}
    >
      <Problem message={problem} />
      <Label text={words.state.name}>
        <input
          className={field}
          required
          maxLength={80}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </Label>
      <Label
        text={slack ? words.setup.team : words.setup.accounts}
        hint={slack ? undefined : words.setup.accountsHint}
      >
        <input
          className={field}
          required
          spellCheck={false}
          placeholder={slack ? "T0123ABC" : undefined}
          value={account}
          onChange={(e) => setAccount(e.target.value)}
        />
      </Label>
      <Label text={words.setup.app} hint={slack ? words.setup.appHint : undefined}>
        <input
          className={field}
          spellCheck={false}
          value={app}
          onChange={(e) => setApp(e.target.value)}
        />
      </Label>
      {!slack && (
        <Label text={words.setup.installation}>
          <input
            className={field}
            inputMode="numeric"
            value={installation}
            onChange={(e) => setInstallation(e.target.value)}
          />
        </Label>
      )}
      <SecretFields
        asks={webhookAsks(surface)}
        sources={["stored", "reference"]}
        source={source}
        given={given}
        onChange={(next, typed) => {
          setSource(next);
          setGiven(typed);
        }}
      />
      <p className="text-aui-xs text-aui-muted">{words.setup.events[surface]}</p>
      <DrawerFooter>
        <button type="button" className={button} onClick={onClose}>
          {words.cancel}
        </button>
        <button type="submit" className={primary} disabled={busy}>
          {words.setUp}
        </button>
      </DrawerFooter>
    </form>
  );
}
