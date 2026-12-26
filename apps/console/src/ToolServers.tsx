import { defaultCopy } from "@humagen/components";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type FormEvent, useCallback, useEffect, useState } from "react";
import { ApiError, api, type PersonContext, type PersonToolServer } from "./api.ts";
import { whereReferences } from "./connections.ts";
import { Fold } from "./Fold.tsx";
import {
  credentialWords,
  hostOf,
  MAX_TOOL_SERVERS,
  toolServerProblem,
  withoutToolServer,
  withToolServer,
} from "./toolServers.ts";
import { button, card, Empty, field, Label, Problem, primary, rows } from "./ui.tsx";

const { toolEffects } = defaultCopy.agentSetup;

/**
 * MCPs you added by URL. They go only with runs that act for you, and hold a
 * credential reference, never the secret.
 */
export function YourToolServers({
  references,
  canConnect = true,
  allowedHosts,
}: {
  /** How references you may give start, from your connections. */
  references: string[];
  allowedHosts?: string[];
  /** May add or remove a server, which the server holds to runs:write. */
  canConnect?: boolean;
}) {
  const [context, setContext] = useState<PersonContext | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [busy, setBusy] = useState(false);

  const fail = (fallback: string) => (e: unknown) =>
    setProblem(e instanceof ApiError ? e.message : fallback);
  const reload = useCallback(() => {
    api.personContext().then(setContext).catch(fail("MCPs could not be loaded."));
  }, []);
  useEffect(reload, [reload]);

  const remove = (name: string) => {
    if (!context) return;
    setProblem(null);
    setBusy(true);
    api
      .setPersonContext(withoutToolServer(context, name))
      .then(setContext)
      .catch((e) => {
        fail("The MCP could not be removed.")(e);
        reload();
      })
      .finally(() => setBusy(false));
  };

  const [reviewing, setReviewing] = useState<PersonToolServer | null>(null);
  const review = async (server: PersonToolServer) => {
    setBusy(true);
    setProblem(null);
    try {
      setReviewing(await api.reviewPersonTools({ ...server, tools: undefined }));
    } catch (e) {
      fail("The tool list could not be loaded.")(e);
    } finally {
      setBusy(false);
    }
  };
  const approve = async () => {
    if (!context || !reviewing) return;
    setBusy(true);
    try {
      setContext(
        await api.setPersonContext({
          run: context.run,
          version: context.version,
          tool_servers: context.tool_servers.map((s) =>
            s.name === reviewing.name ? reviewing : s,
          ),
        }),
      );
      setReviewing(null);
    } catch (e) {
      fail("The tool list could not be approved.")(e);
    } finally {
      setBusy(false);
    }
  };
  const servers = context?.tool_servers ?? [];
  const full = servers.length >= MAX_TOOL_SERVERS;
  return (
    <section aria-label="Added MCPs" className="flex flex-col gap-2">
      {canConnect && context && (
        <button
          type="button"
          className={`${button} self-start`}
          aria-haspopup="dialog"
          aria-expanded={adding}
          disabled={full}
          onClick={() => setAdding(true)}
        >
          Add MCP
        </button>
      )}
      <Problem message={problem} />
      {reviewing && (
        <section aria-label="Review tool list" className={card}>
          <ToolList server={reviewing} />
          <button type="button" className={button} onClick={() => setReviewing(null)}>
            Cancel
          </button>
          <button type="button" className={primary} disabled={busy} onClick={approve}>
            Approve Tool List
          </button>
        </section>
      )}
      {servers.length > 0 && (
        <ul className={rows}>
          {servers.map((s) => (
            <li
              key={s.name}
              aria-label={s.name}
              className="flex flex-wrap items-center justify-between gap-2 py-2"
            >
              <div className="min-w-0">
                <p className="text-aui-sm font-medium text-aui-fg">
                  {s.name} <span className="font-normal text-aui-muted">{hostOf(s.url)}</span>
                </p>
                <p className="break-all text-aui-xs text-aui-muted">{credentialWords(s)}</p>
              </div>
              {canConnect && (
                <button type="button" className={button} disabled={busy} onClick={() => review(s)}>
                  Review Tools
                </button>
              )}
              {canConnect && (
                <button
                  type="button"
                  className={button}
                  disabled={busy}
                  aria-label={`Remove ${s.name}`}
                  onClick={() => remove(s.name)}
                >
                  Remove
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      <Drawer open={adding} title="Add MCP" onClose={() => setAdding(false)}>
        {context && (
          <AddToolServer
            context={context}
            references={references}
            allowedHosts={allowedHosts}
            onCancel={() => setAdding(false)}
            onAdded={(next) => {
              setContext(next);
              setAdding(false);
            }}
          />
        )}
      </Drawer>
    </section>
  );
}

/** The form that adds one server: a name, its https address and, optionally, a reference. */
export function AddToolServer({
  context,
  references,
  onCancel,
  onAdded,
  allowedHosts,
}: {
  context: PersonContext;
  references: string[];
  onCancel: () => void;
  onAdded: (next: PersonContext) => void;
  allowedHosts?: string[];
}) {
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const [credential, setCredential] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [preview, setPreview] = useState<PersonToolServer | null>(null);
  const server = { name: name.trim(), url: url.trim(), credential };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const why = toolServerProblem(server, context.tool_servers, references);
    if (why) {
      setProblem(why);
      return;
    }
    if (allowedHosts && !allowedHosts.includes(hostOf(server.url))) {
      setProblem(
        allowedHosts.length
          ? `This host is not allowed. Allowed hosts: ${allowedHosts.join(", ")}.`
          : "No MCP hosts are allowed yet. An administrator allows them in Limits.",
      );
      return;
    }
    setBusy(true);
    setProblem(null);
    const action = preview
      ? api.setPersonContext(withToolServer(context, preview)).then(onAdded)
      : api.reviewPersonTools(server).then(setPreview);
    action
      .catch((err) =>
        setProblem(err instanceof ApiError ? err.message : "The MCP could not be added."),
      )
      .finally(() => setBusy(false));
  };
  return (
    <form aria-label="New MCP" className="flex flex-col gap-3" onSubmit={submit} noValidate>
      {allowedHosts && (
        <p className="text-aui-sm text-aui-muted">
          {allowedHosts.length
            ? `Allowed hosts: ${allowedHosts.join(", ")}.`
            : "No MCP hosts are allowed yet. An administrator allows them in Limits."}
        </p>
      )}
      <Problem message={problem} />
      {preview && <ToolList server={preview} />}
      <fieldset disabled={busy || preview !== null} className="contents">
        <Label text="Name" hint="Lower case letters, digits and dashes.">
          <input
            className={field}
            required
            disabled={busy}
            maxLength={63}
            value={name}
            onChange={(e) => setName(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        </Label>
        <Label text="URL" hint="Its https address, with no user or password in it.">
          <input
            className={field}
            required
            disabled={busy}
            type="url"
            maxLength={500}
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="https://mcp.example.com/mcp"
            autoComplete="off"
            spellCheck={false}
          />
        </Label>
        <Label text="Credential reference" hint={`Optional. ${whereReferences(references)}`}>
          <input
            className={field}
            disabled={busy || references.length === 0}
            value={credential}
            onChange={(e) => setCredential(e.target.value)}
            placeholder={references[0] ? `${references[0]}…` : "op://VAULT/ITEM/FIELD"}
            autoComplete="off"
            spellCheck={false}
          />
        </Label>
      </fieldset>
      <DrawerFooter>
        <button type="button" className={button} onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className={primary} disabled={busy}>
          {preview ? "Approve Tool List" : "Review Tools"}
        </button>
      </DrawerFooter>
    </form>
  );
}

export function ToolList({ server }: { server: PersonToolServer }) {
  return (
    <div className="flex flex-col gap-2">
      <h3 className="font-medium">Tools from {server.name}</h3>
      <p className="text-aui-sm text-aui-muted">
        Read tools run with your permission. Every write tool asks for approval.
      </p>
      {server.tools?.length === 0 && <Empty inline title="No tools offered." />}
      {/* Grouped as every list of tools is (DES-198), by the server's own names: they are what is approved. */}
      {[
        { title: toolEffects.read.title, of: server.tools?.filter((t) => t.class === "read") },
        { title: toolEffects.write.title, of: server.tools?.filter((t) => t.class !== "read") },
      ].map(({ title, of = [] }) =>
        of.length === 0 ? null : (
          <section key={title} aria-label={title}>
            <h4 className="font-medium text-aui-xs">{title}</h4>
            <ul>
              {of.map((tool) => (
                <li key={tool.name} className="py-2">
                  <strong>{tool.name}</strong>
                  <p className="text-aui-sm text-aui-muted">{tool.description}</p>
                  <Fold label="Input Schema" summaryClassName="text-aui-xs">
                    <pre className="overflow-x-auto text-aui-xs">
                      {JSON.stringify(tool.input_schema, null, 2)}
                    </pre>
                  </Fold>
                </li>
              ))}
            </ul>
          </section>
        ),
      )}
    </div>
  );
}
