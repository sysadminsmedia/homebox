import { readonly, ref, shallowRef } from "vue";
import type { Exchange } from "../requests/requests";
import { describeErrorBody } from "./detail";
import { redactText, sanitizePath } from "./redact";

export type ApiLogOutcome = "ok" | "http_error" | "network_error" | "aborted";

export type ApiLogEntry = {
  id: number;
  timestamp: number;
  method: string;
  path: string;
  status: number | null;
  durationMs: number;
  outcome: ApiLogOutcome;
  error?: string;
};

export const API_LOG_CAPACITY = 100;
export const API_LOG_ENABLED_KEY = "homebox/diagnostics/api-log-enabled";

type FlagStorage = Pick<Storage, "getItem" | "setItem">;

function defaultStorage(): FlagStorage | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    // Blocked storage throws on access; the toggle then lasts until reload.
    return undefined;
  }
}

/**
 * A bounded, newest-first record of API traffic. Entries live in memory only; just the
 * on/off switch is stored. Request headers and bodies are never given to it.
 */
export function createApiLog({ capacity = API_LOG_CAPACITY, storage = defaultStorage() } = {}) {
  function storedFlag(): boolean {
    try {
      return storage?.getItem(API_LOG_ENABLED_KEY) === "true";
    } catch {
      return false;
    }
  }

  const enabled = ref(storedFlag());
  const entries = shallowRef<ApiLogEntry[]>([]);
  let nextId = 1;

  function setEnabled(value: boolean) {
    enabled.value = value;
    try {
      storage?.setItem(API_LOG_ENABLED_KEY, String(value));
    } catch {
      // Private browsing: keep the choice for this page only.
    }
  }

  function record(exchange: Exchange) {
    if (!enabled.value) return;

    const { response, error } = exchange;
    const id = nextId++;
    const entry: ApiLogEntry = {
      id,
      timestamp: Date.now(),
      method: exchange.method,
      path: sanitizePath(exchange.url),
      status: response?.status ?? null,
      durationMs: Math.round(exchange.durationMs),
      outcome: "ok",
    };

    if (!response) {
      const { name, message } = (error ?? {}) as { name?: string; message?: string };
      entry.outcome = name === "AbortError" ? "aborted" : "network_error";
      entry.error = redactText(`${name ?? "Error"}: ${message ?? ""}`, 300);
    } else if (!response.ok) {
      entry.outcome = "http_error";
    }

    entries.value = [entry, ...entries.value].slice(0, capacity);

    if (response && !response.ok) {
      // Cloned now, before the caller consumes the body. The text arrives later and is
      // patched in by id, so it cannot bring back an entry that was cleared meanwhile.
      void describeErrorBody(response.clone()).then(detail => {
        if (!detail) return;
        entries.value = entries.value.map(e => (e.id === id ? { ...e, error: detail } : e));
      });
    }
  }

  function clear() {
    entries.value = [];
  }

  return { enabled: readonly(enabled), entries, setEnabled, record, clear };
}

export const apiLog = createApiLog();
