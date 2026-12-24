import { type ConnectionPreset, connectionApi } from "./connectionApi.ts";

/**
 * Sends the person to a service's own sign-in, to come back with its consent.
 * What was asked for is kept for the way back, which Connections completes.
 */
export async function startConsent(
  preset: ConnectionPreset,
  scope: "person" | "workspace",
  posting = false,
): Promise<void> {
  const auth = await connectionApi.authorize(preset.id, {
    ...(posting ? { posting: true } : {}),
    scope,
    ...(preset.endpoint ? { endpoint: preset.endpoint } : {}),
  });
  sessionStorage.setItem("humagen.connection.provider", auth.provider ?? preset.id);
  window.location.assign(auth.url);
}
