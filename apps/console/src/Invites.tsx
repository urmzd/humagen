import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type FormEvent, useEffect, useState } from "react";
import { ApiError } from "./api.ts";
import {
  cancelInvite,
  checkAddress,
  type Invite,
  invite,
  resendInvite,
  type SentInvite,
} from "./invitesApi.ts";
import {
  ago,
  button,
  Confirm,
  FlashNote,
  field,
  Label,
  MoreMenu,
  Problem,
  primary,
  rows,
  useFlash,
} from "./ui.tsx";

const words = defaultCopy.directory.invite;
const said = (e: unknown, otherwise: string) => (e instanceof ApiError ? e.message : otherwise);

/**
 * Invites someone: their address and one of the roles the reader may give.
 * A server that sends no email, or could not, gives the link to pass on in
 * place of the form, this once (DES-195).
 */
export function InviteDrawer({
  open,
  toGive,
  emails,
  sent,
  onSent,
  onClose,
}: {
  open: boolean;
  toGive: string[];
  /** Whether the server sends email. */
  emails: boolean;
  /** An invite whose link is to be copied, in place of the form. */
  sent: SentInvite | null;
  onSent: (sent: SentInvite) => void;
  onClose: () => void;
}) {
  return (
    <Drawer open={open} title={sent?.link ? words.link : words.title} onClose={onClose}>
      {sent?.link ? (
        <InviteLink link={sent.link} address={sent.invite.address} onClose={onClose} />
      ) : (
        <InviteForm toGive={toGive} emails={emails} onSent={onSent} onClose={onClose} />
      )}
    </Drawer>
  );
}

function InviteForm({
  toGive,
  emails,
  onSent,
  onClose,
}: {
  toGive: string[];
  emails: boolean;
  onSent: (sent: SentInvite) => void;
  onClose: () => void;
}) {
  const [address, setAddress] = useState("");
  const [role, setRole] = useState(toGive[0] ?? "");
  const [only, setOnly] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const typed = address.trim();

  // The warning is a help: a check that fails says nothing.
  useEffect(() => {
    setOnly(null);
    if (!/^[^@\s]+@[^@\s]+\.[^@\s.]+$/.test(typed)) return;
    let live = true;
    const timer = window.setTimeout(() => {
      checkAddress(typed).then(
        (r) => live && setOnly(r.blocked ? (r.domain ?? null) : null),
        () => {},
      );
    }, 300);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [typed]);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setProblem(null);
    invite(typed, role)
      .then(onSent)
      .catch((e) => setProblem(said(e, words.failed)))
      .finally(() => setBusy(false));
  };
  return (
    <form className="flex min-w-0 flex-col gap-5" onSubmit={submit}>
      <Label text={words.address}>
        <input
          className={field}
          type="email"
          value={address}
          maxLength={254}
          required
          autoComplete="off"
          onChange={(e) => setAddress(e.target.value)}
        />
      </Label>
      {only && (
        <p role="status" className="text-aui-sm text-aui-warn">
          {words.blocked(only)}
        </p>
      )}
      <Label text={words.role}>
        <NativeSelect value={role} onChange={(e) => setRole(e.target.value)}>
          {toGive.map((r) => (
            <NativeSelectOption key={r} value={r}>
              {defaultCopy.directory.role([r])}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Label>
      <p className="text-aui-xs text-aui-muted">{words.terms}</p>
      <Problem message={problem} />
      <DrawerFooter>
        <button type="button" className={button} onClick={onClose}>
          {words.cancel}
        </button>
        <button type="submit" className={primary} disabled={busy || !typed || !role}>
          {emails ? words.send : words.create}
        </button>
      </DrawerFooter>
    </form>
  );
}

/** The link, to be passed on by hand. */
function InviteLink({
  link,
  address,
  onClose,
}: {
  link: string;
  address: string;
  onClose: () => void;
}) {
  const { flash, say } = useFlash();
  const copy = () =>
    navigator.clipboard.writeText(link).then(
      () => say(words.copied),
      () => say(words.copyFailed, true),
    );
  return (
    <div className="flex min-w-0 flex-col gap-5">
      <p className="break-words text-aui-sm text-aui-fg">{words.linkFor(address)}</p>
      <Label text={words.link}>
        <input className={field} readOnly value={link} onFocus={(e) => e.currentTarget.select()} />
      </Label>
      <p className="text-aui-xs text-aui-muted">{words.terms}</p>
      <DrawerFooter>
        <button type="button" className={button} onClick={onClose}>
          {words.done}
        </button>
        <span className="relative">
          <button type="button" className={primary} onClick={() => void copy()}>
            {words.copy}
          </button>
          <FlashNote flash={flash} align="right" />
        </span>
      </DrawerFooter>
    </div>
  );
}

/** The invites nobody has used yet, each sent again or cancelled from its row. */
export function OpenInvites({
  invites,
  emails,
  onSent,
  onCancelled,
}: {
  invites: Invite[];
  emails: boolean;
  onSent: (sent: SentInvite) => void;
  onCancelled: (invite: Invite) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState<string | null>(null);
  const [problem, setProblem] = useState<{ id: string; message: string } | null>(null);
  const change = <T,>(id: string, work: Promise<T>, done: (out: T) => void) => {
    setBusy(true);
    setProblem(null);
    work
      .then(done)
      .catch((e) => setProblem({ id, message: said(e, words.changeFailed) }))
      .finally(() => setBusy(false));
  };
  if (invites.length === 0) return null;
  return (
    <section aria-label={words.open} className="flex flex-col gap-1">
      <h2 className="text-aui-xs text-aui-muted">{words.open}</h2>
      <ul className={rows}>
        {invites.map((i) => (
          <li key={i.id} className="flex items-center gap-3 py-2.5" data-invite={i.id}>
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <span className="truncate text-aui-sm text-aui-fg">{i.address}</span>
              <span className="flex flex-wrap gap-x-3 text-aui-xs text-aui-muted">
                <span>{defaultCopy.directory.role([i.role])}</span>
                <span>{words.expires(ago(i.expires_at))}</span>
              </span>
              <Problem message={problem?.id === i.id ? problem.message : null} />
              {asking === i.id && (
                <Confirm
                  question={words.ask}
                  action={words.withdraw}
                  onConfirm={() => {
                    setAsking(null);
                    change(i.id, cancelInvite(i.id), () => onCancelled(i));
                  }}
                  onKeep={() => setAsking(null)}
                />
              )}
            </div>
            <MoreMenu
              describedBy={i.address}
              items={[
                {
                  label: emails ? words.resend : words.renew,
                  disabled: busy,
                  onSelect: () => change(i.id, resendInvite(i.id), onSent),
                },
                {
                  label: words.withdraw,
                  destructive: true,
                  disabled: busy,
                  onSelect: () => setAsking(i.id),
                },
              ]}
            />
          </li>
        ))}
      </ul>
    </section>
  );
}
