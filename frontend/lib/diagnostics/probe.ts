import { route, type QueryValue } from "../api/base/urls";
import type { ApiLogEntry } from "./api-log";
import { categorize, isPass, type Category } from "./categorize";
import { describeErrorBody } from "./detail";
import { redactText, sanitizeHeaders, sanitizePath } from "./redact";

export const PROBE_TIMEOUT_MS = 10_000;

export type Probe = {
  /** i18n key under `diagnostics.probes`. */
  key: "status" | "self" | "group" | "groups" | "locations" | "tags" | "items";
  path: string;
  params?: Record<string, QueryValue>;
};

// Locations and items are both entities in this server.
export const PROBES: Probe[] = [
  { key: "status", path: "/status" },
  { key: "self", path: "/users/self" },
  { key: "group", path: "/groups" },
  { key: "groups", path: "/groups/all" },
  { key: "locations", path: "/entities", params: { isLocation: true, page: 1, pageSize: 1 } },
  { key: "tags", path: "/tags" },
  { key: "items", path: "/entities", params: { page: 1, pageSize: 1 } },
];

export type ProbeResult = {
  key: Probe["key"];
  path: string;
  status: number | null;
  latencyMs: number;
  category: Category;
  passed: boolean;
  detail: string;
  /** From `/status` only. */
  server?: { version: string; commit: string };
};

export type ProbeOptions = {
  headers?: Record<string, string>;
  timeoutMs?: number;
  fetch?: typeof fetch;
  online?: () => boolean;
};

/** Version strings and commit hashes, so they can be reported without being mistaken for tokens. */
export function safeVersion(value: unknown): string {
  return typeof value === "string" && /^[\w.+-]{1,64}$/.test(value) ? value : "unknown";
}

const isObject = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === "object" && !Array.isArray(value);
const hasId = (value: unknown) => isObject(value) && typeof value.id === "string";
const isPage = (value: unknown) => isObject(value) && typeof value.total === "number" && Array.isArray(value.items);

// Just enough of each response to tell it from a proxy or captive portal answering 200
// with JSON of its own.
const EXPECTED: Record<Probe["key"], (body: unknown) => boolean> = {
  status: body => isObject(body) && typeof body.health === "boolean" && isObject(body.build),
  self: body => isObject(body) && hasId(body.item),
  group: hasId,
  groups: body => Array.isArray(body) && body.every(hasId),
  locations: isPage,
  tags: body => Array.isArray(body) && body.every(hasId),
  items: isPage,
};

/** What a good response held, described without repeating any of the user's data. */
function summarize(key: Probe["key"], body: unknown): string {
  if (Array.isArray(body)) return `${body.length} entries`;
  if (!body || typeof body !== "object") return "";

  const record = body as { items?: unknown; total?: unknown; health?: unknown };
  if (key === "status") return `health: ${record.health === true}`;
  if (Array.isArray(record.items)) {
    return typeof record.total === "number" ? `total: ${record.total}` : `${record.items.length} entries`;
  }
  return `fields: ${Object.keys(body).join(", ")}`;
}

/**
 * Calls one endpoint with plain `fetch`. Going through `Requests` would run the app's
 * interceptors, which sign the user out on a 401 in the middle of the diagnosis.
 */
export async function runProbe(probe: Probe, options: ProbeOptions = {}): Promise<ProbeResult> {
  const doFetch = options.fetch ?? fetch;
  const isOnline = options.online ?? (() => globalThis.navigator?.onLine !== false);
  // `_probe` keeps the service worker from answering out of its cache (see nuxt.config.ts).
  const url = route(probe.path, { ...probe.params, _probe: Date.now() });
  const base = { key: probe.key, path: sanitizePath(url) };

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), options.timeoutMs ?? PROBE_TIMEOUT_MS);
  const started = performance.now();
  const elapsed = () => Math.round(performance.now() - started);
  let status: number | null = null;

  try {
    const response = await doFetch(url, { headers: options.headers, cache: "no-store", signal: controller.signal });
    status = response.status;
    const latencyMs = elapsed();
    const contentType = response.headers.get("Content-Type");
    const category = categorize({ status, contentType });
    const result = { ...base, status, latencyMs, category, passed: isPass(category) };

    if (!result.passed) {
      const headers = Object.entries(sanitizeHeaders(response.headers)).map(([name, value]) => `${name}: ${value}`);
      const body = await describeErrorBody(response);
      return { ...result, detail: [body, ...headers].filter(Boolean).join("\n") };
    }

    if (status === 204) return { ...result, detail: "" };

    const body: unknown = await response.json();
    if (!EXPECTED[probe.key](body)) {
      return { ...result, category: "unexpected_content", passed: false, detail: summarize(probe.key, body) };
    }
    if (probe.key === "status" && (body as { health: boolean }).health !== true) {
      return { ...result, category: "server_error", passed: false, detail: summarize(probe.key, body) };
    }
    const build = (body as { build?: { version?: unknown; commit?: unknown } }).build;
    return {
      ...result,
      detail: summarize(probe.key, body),
      ...(probe.key === "status" && build
        ? { server: { version: safeVersion(build.version), commit: safeVersion(build.commit) } }
        : {}),
    };
  } catch (error) {
    const { name, message } = (error ?? {}) as { name?: string; message?: string };
    // A timeout or a truncated body after the headers arrived is a failure too.
    const category = controller.signal.aborted
      ? "timeout"
      : status === null
        ? categorize({ errorName: name, online: isOnline() })
        : "unexpected_content";
    return {
      ...base,
      status,
      latencyMs: elapsed(),
      category,
      passed: false,
      detail: redactText(`${name ?? "Error"}: ${message ?? ""}`, 300),
    };
  } finally {
    clearTimeout(timer);
  }
}

export type ReportEnvironment = {
  appUrl: string;
  buildId: string;
  userAgent: string;
  online: boolean;
  serviceWorker: boolean;
};

/** Plain text, written to be pasted into a bug report. Always English. */
export function buildReport(results: ProbeResult[], log: ApiLogEntry[], env: ReportEnvironment): string {
  const server = results.find(r => r.server)?.server;
  const lines = [
    "HomeBox diagnostic report",
    `Generated: ${new Date().toISOString()}`,
    `App URL: ${env.appUrl}`,
    `Server version: ${server?.version ?? "unknown"} (commit ${server?.commit ?? "unknown"})`,
    `App build: ${safeVersion(env.buildId)}`,
    `Browser: ${env.userAgent}`,
    `Online: ${env.online ? "yes" : "no"}; service worker: ${env.serviceWorker ? "active" : "none"}`,
    "",
    "Probes:",
  ];

  if (results.length === 0) lines.push("(not run)");
  for (const r of results) {
    lines.push(
      `[${r.passed ? "PASS" : "FAIL"}] GET ${r.path} -> ${r.status ?? "no response"} in ${r.latencyMs} ms (${r.category})`
    );
    for (const line of r.detail.split("\n").filter(Boolean)) lines.push(`    ${line}`);
  }

  if (log.length > 0) {
    lines.push("", "API log (newest first):");
    for (const e of log) {
      lines.push(
        `${new Date(e.timestamp).toISOString()} ${e.method} ${e.path} -> ${e.status ?? e.outcome} ${e.durationMs} ms` +
          (e.error ? ` | ${e.error}` : "")
      );
    }
  }

  return lines.join("\n");
}
