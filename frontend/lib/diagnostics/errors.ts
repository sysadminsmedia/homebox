import { redactText, sanitizePath } from "./redact";

// Vue passes `errorCaptured` a description in development and a link ending in the code in
// production: setup, render, async component loader, component update.
const RENDER_INFO = new Set(["setup function", "render function", "async component loader", "component update"]);
const RENDER_INFO_PRODUCTION = /#runtime-(0|1|13|15)$/;

/**
 * Whether an error means the component could not be drawn. An allowlist on purpose: a
 * failed request in an event handler, watcher or async lifecycle hook leaves the page
 * usable, and replacing it with a crash screen would make things worse.
 */
export function isRenderCrash(info: string): boolean {
  return RENDER_INFO.has(info) || RENDER_INFO_PRODUCTION.test(info);
}

export type CrashDetails = {
  message: string;
  stack: string;
  /** Component names, innermost first. */
  components: string;
  info: string;
  route: string;
};

type NamedInstance = {
  $options?: { __name?: string; name?: string };
  $parent?: NamedInstance | null;
} | null;

export function componentChain(instance: unknown): string {
  const names: string[] = [];
  for (let at = instance as NamedInstance; at && names.length < 12; at = at.$parent ?? null) {
    const name = at.$options?.__name ?? at.$options?.name;
    if (name) names.push(name);
  }
  return names.join(" < ");
}

export function describeCrash(
  error: unknown,
  context: { info?: string; components?: string; route?: string } = {}
): CrashDetails {
  const { message, stack } = (error ?? {}) as { message?: unknown; stack?: unknown };
  return {
    message: redactText(typeof message === "string" && message !== "" ? message : String(error), 500),
    stack: redactText(typeof stack === "string" ? stack : "", 4000),
    components: context.components ?? "",
    info: context.info ?? "",
    route: context.route ? sanitizePath(context.route) : "",
  };
}

export function formatCrashReport(details: CrashDetails, build: { app: string; server: string }): string {
  return [
    "HomeBox error report",
    `Generated: ${new Date().toISOString()}`,
    `App build: ${build.app}`,
    `Server: ${build.server}`,
    `Route: ${details.route || "unknown"}`,
    `Component: ${details.components || "unknown"}`,
    `Where: ${details.info || "unknown"}`,
    `Error: ${details.message}`,
    "",
    details.stack,
  ].join("\n");
}
