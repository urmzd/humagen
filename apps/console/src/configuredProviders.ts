import { useEffect, useState } from "react";
import { api } from "./api.ts";
import type { ConfiguredProvider } from "./models.ts";

// Apart from ModelChain, so the composer's approval toggle reads the providers
// without loading the model chain's editor with Home.

let configuredRead: Promise<ConfiguredProvider[]> | null = null;

/**
 * The providers agents may run on, read once per page load: the ones the deployment declares
 * and the ones an administrator set up. Null while loading.
 */
export function useConfiguredProviders(): ConfiguredProvider[] | null {
  const [list, setList] = useState<ConfiguredProvider[] | null>(null);
  useEffect(() => {
    let live = true;
    configuredRead ??= api
      .modelProviders()
      .then((all) => all.filter((p) => p.declared).map((p) => ({ name: p.name, kind: p.kind })))
      .catch(() => {
        configuredRead = null;
        return [];
      });
    configuredRead.then((c) => live && setList(c));
    return () => {
      live = false;
    };
  }, []);
  return list;
}

/** Forget the providers read, so the next picker reads them again (after one is set up). */
export function forgetConfiguredProviders() {
  configuredRead = null;
}
