import { defaultCopy } from "@humagen/components";
import { Input } from "@humagen/renderweb/ui/input";
import { type FormEvent, useRef, useState } from "react";
import { ApiError, apiError, type Branding, call } from "./api.ts";
import { BrandMark, CompanyMark } from "./BrandMark.tsx";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { boxedRows, button, Problem, pageTitle, primary } from "./ui.tsx";

const words = defaultCopy.brandingSettings;

type Slot = "logo" | "logo-dark" | "company-logo" | "company-logo-dark";
type Choice = { name: string; accent_light: string; accent_dark: string };

// Kept here rather than in api.ts, which Home loads: only this page asks.
const save = (next: Choice) => call<Branding>("PUT", "/api/v1/branding", next);
const at = (slot: Slot) => `/api/v1/branding/logos/${slot}`;
const removeLogo = (slot: Slot) => call<Branding>("DELETE", at(slot));
/** Sent as its own bytes, as a profile picture is: the server decides what it is. */
async function uploadLogo(slot: Slot, file: Blob): Promise<Branding> {
  const res = await fetch(at(slot), { method: "PUT", credentials: "same-origin", body: file });
  const data = (await res.json().catch(() => ({}))) as Branding;
  if (!res.ok) throw apiError(res.status, data, words.uploadFailed);
  return data;
}

const NONE = { name: "", accent_light: "", accent_dark: "", logos: [] as string[] };

/**
 * Settings → Branding, for the workspace's owners: its name, accent and
 * logos, over what the deployment's files set. Each change is everyone's
 * from their next page, and this person's at once.
 */
export function BrandingSettings({
  branding,
  onBranding,
}: {
  branding: Branding;
  onBranding: (next: Branding) => void;
}) {
  const chosen = branding.chosen ?? NONE;
  const [draft, setDraft] = useState<Partial<typeof NONE>>({});
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const now = { ...chosen, ...draft };
  const changed =
    now.name.trim() !== chosen.name ||
    now.accent_light !== chosen.accent_light ||
    now.accent_dark !== chosen.accent_dark;

  const change = (ask: Promise<Branding>, after?: () => void) => {
    setProblem(null);
    setBusy(true);
    ask
      .then((next) => {
        onBranding(next);
        after?.();
      })
      .catch((e: unknown) => setProblem(e instanceof ApiError ? e.message : words.failed))
      .finally(() => setBusy(false));
  };

  const accent = (key: "accent_light" | "accent_dark", label: string) => (
    <SettingRow
      id={`branding-${key}`}
      label={label}
      field
      control={
        <span className="flex items-center gap-2">
          {/* Dashed while the deployment's accent stands, so no color is claimed for it. */}
          <span
            className={`relative size-9 shrink-0 overflow-hidden rounded-aui-md border border-aui-border focus-within:outline-2 focus-within:outline-aui-accent focus-within:outline-offset-2 pointer-coarse:size-11 ${now[key] ? "" : "border-dashed"}`}
            style={{ background: now[key] || undefined }}
          >
            <input
              type="color"
              aria-label={words.pick(label)}
              // The browser's picker takes only #rrggbb.
              value={/^#[0-9a-f]{6}$/i.test(now[key]) ? now[key] : "#808080"}
              onChange={(e) => setDraft({ ...draft, [key]: e.target.value })}
              className="absolute inset-0 size-full cursor-pointer opacity-0"
            />
          </span>
          <Input
            id={`branding-${key}`}
            placeholder={words.unset}
            maxLength={7}
            spellCheck={false}
            value={now[key]}
            onChange={(e) => setDraft({ ...draft, [key]: e.target.value.trim() })}
          />
        </span>
      }
    />
  );

  const logo = (slot: Slot, src?: string | null) => (
    <LogoRow
      slot={slot}
      src={src}
      uploaded={chosen.logos.includes(slot)}
      busy={busy}
      onPick={(file) => change(uploadLogo(slot, file))}
      onRemove={() => change(removeLogo(slot))}
    />
  );

  return (
    <div className="flex min-w-0 flex-col gap-6">
      <header className="flex flex-col gap-3 pb-2">
        <h1 className={pageTitle}>{words.title}</h1>
        <div
          role="img"
          aria-label={words.preview}
          className="flex h-16 items-center gap-2.5 overflow-hidden rounded-aui-lg border border-aui-border px-4"
        >
          <CompanyMark branding={branding} />
          <BrandMark branding={branding} />
          <span className="truncate font-semibold">{branding.wordmark}</span>
        </div>
      </header>
      <Problem message={problem} />
      <form
        className="flex flex-col gap-3"
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          change(
            save({
              name: now.name.trim(),
              accent_light: now.accent_light,
              accent_dark: now.accent_dark,
            }),
            () => setDraft({}),
          );
        }}
      >
        <div className={boxedRows}>
          <SettingRow
            id="branding-name"
            label={words.name}
            hint={words.nameHint}
            field
            control={
              <Input
                id="branding-name"
                aria-describedby="branding-name-hint"
                placeholder={branding.name}
                maxLength={80}
                value={now.name}
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              />
            }
          />
          {accent("accent_light", words.accentLight)}
          {accent("accent_dark", words.accentDark)}
        </div>
        <div className="flex justify-end">
          <button type="submit" className={primary} disabled={!changed || busy}>
            {words.save}
          </button>
        </div>
      </form>
      <SettingsGroup title={words.logos} hint={words.logosHint}>
        {logo("logo", branding.logo)}
        {/* A dark variant is of the logo uploaded with it, never of the files'. */}
        {chosen.logos.includes("logo") && logo("logo-dark", branding.logo_dark)}
        {logo("company-logo", branding.company_logo)}
        {chosen.logos.includes("company-logo") &&
          logo("company-logo-dark", branding.company_logo_dark)}
      </SettingsGroup>
    </div>
  );
}

function LogoRow({
  slot,
  src,
  uploaded,
  busy,
  onPick,
  onRemove,
}: {
  slot: Slot;
  src?: string | null;
  uploaded: boolean;
  busy: boolean;
  onPick: (file: File) => void;
  onRemove: () => void;
}) {
  const file = useRef<HTMLInputElement>(null);
  const label = words.slots[slot];
  return (
    <SettingRow
      label={
        <span className="flex items-center gap-3">
          {/* On the ground its theme draws it on, whatever theme this page is in. */}
          <span
            data-theme={slot.endsWith("-dark") ? "dark" : "light"}
            className="flex h-10 w-14 shrink-0 items-center justify-center overflow-hidden rounded-aui-md border border-aui-border bg-aui-bg p-1.5"
          >
            {src && <img src={src} alt="" className="max-h-full max-w-full object-contain" />}
          </span>
          {label}
        </span>
      }
      control={
        <>
          <input
            ref={file}
            type="file"
            accept="image/svg+xml,image/png,image/jpeg,image/webp"
            className="sr-only"
            tabIndex={-1}
            aria-label={words.choose(label)}
            onChange={(e) => {
              const picked = e.target.files?.[0];
              e.target.value = "";
              if (picked) onPick(picked);
            }}
          />
          {uploaded && (
            <button
              type="button"
              className={button}
              aria-label={words.removeNamed(label)}
              disabled={busy}
              onClick={onRemove}
            >
              {words.remove}
            </button>
          )}
          <button
            type="button"
            className={button}
            aria-label={words.uploadNamed(label)}
            disabled={busy}
            onClick={() => file.current?.click()}
          >
            {words.upload}
          </button>
        </>
      }
    />
  );
}
