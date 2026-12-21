import { apiError, type Branding, call, type Preferences } from "./api.ts";

// The pictures Settings uploads. Kept out of api.ts, which Home loads.

/** Send a picture as its own bytes: the server decides what it is. */
async function upload<T>(path: string, file: Blob, failed: string): Promise<T> {
  const res = await fetch(path, { method: "PUT", credentials: "same-origin", body: file });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw apiError(res.status, data, failed);
  return data as T;
}

const PHOTO = "/api/v1/preferences/photo";
export const uploadPhoto = (file: Blob) =>
  upload<Preferences>(PHOTO, file, "The picture could not be uploaded.");
export const removePhoto = () => call<Preferences>("DELETE", PHOTO);

export type LogoSlot = "logo" | "logo-dark" | "company-logo" | "company-logo-dark";
const logo = (slot: LogoSlot) => `/api/v1/branding/logos/${slot}`;
export const uploadLogo = (slot: LogoSlot, file: Blob, failed: string) =>
  upload<Branding>(logo(slot), file, failed);
export const removeLogo = (slot: LogoSlot) => call<Branding>("DELETE", logo(slot));
