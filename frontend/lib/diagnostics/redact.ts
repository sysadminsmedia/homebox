/**
 * Everything the diagnostics page shows, logs or copies goes through here. Reports get
 * pasted into public issue trackers, so the rule is to drop what is not known to be safe.
 */

const REDACTED = "[redacted]";

/** Query parameters whose values describe the request and not the user or the session. */
const SAFE_PARAMS = new Set([
  "page",
  "pageSize",
  "isLocation",
  "withItems",
  "filterChildren",
  "orderBy",
  "orderDirection",
]);

/** Response headers worth reporting. Anything else, cookies included, is dropped. */
const SAFE_HEADERS = ["content-type", "content-length", "date", "server", "x-request-id"];

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

// A label and its value. The label may be a JSON key, escaped or not, or a longer name such
// as `password_confirmation`. Only a JSON string (`"key": "value"`) has an end that can be
// trusted; any other value may hold spaces or punctuation, so the rest of the line goes.
const CREDENTIAL =
  /((?:token|password|passwd|secret|authorization|cookie|session|api_?key)[\w-]*\\?["']?\s*[:=]\s*)(?:(?<=[\w-]"\s*:\s*)"(?:\\.|[^"\\\r\n])*"(?=\s*(?:[,}\]]|$))|[^\r\n]+)/gim;

/**
 * Session and attachment tokens are 26 characters of base32. A run that long which is all
 * upper case or mixes in digits is treated as one; camelCase identifiers in stack traces
 * and hyphenated UUIDs are not matched.
 */
function looksOpaque(value: string): boolean {
  return value.length >= 20 && (/^[A-Z2-7]+$/.test(value) || (value.match(/\d/g)?.length ?? 0) >= 2);
}

export function sanitizePath(url: string): string {
  let parsed: URL;
  try {
    parsed = new URL(url, "http://localhost.invalid");
  } catch {
    return REDACTED;
  }

  const segments = parsed.pathname.split("/");
  const path = segments
    .map((segment, i) => {
      if (UUID.test(segment) || segment === "") return segment;
      if (segments[i - 1] === "invitations" || looksOpaque(segment)) return REDACTED;
      return segment;
    })
    .join("/");

  const query: string[] = [];
  parsed.searchParams.forEach((value, key) => {
    if (key === "_probe") return;
    query.push(`${key}=${SAFE_PARAMS.has(key) && /^[\w-]{0,16}$/.test(value) ? value : REDACTED}`);
  });

  return query.length > 0 ? `${path}?${query.join("&")}` : path;
}

export function redactText(text: string, max = 500): string {
  const out = text
    // Labelled credentials first: the rules below rewrite parts of a value, and what they
    // leave of it would no longer be found.
    .replace(CREDENTIAL, `$1${REDACTED}`)
    .replace(/([?&])([^=&\s"'?]+)=([^&\s#]*)/g, (match, sep: string, key: string, value: string) =>
      SAFE_PARAMS.has(key) && /^[\w-]*$/.test(value) ? match : `${sep}${key}=${REDACTED}`
    )
    .replace(/\b(Bearer|Basic)\s+[^\s"',;]+/gi, `$1 ${REDACTED}`)
    .replace(/eyJ[\w-]+\.[\w-]+\.[\w-]*/g, REDACTED)
    .replace(/\bhb(?:wi)?_[\w-]+/g, REDACTED)
    .replace(/[\w.+-]+@[\w-]+(?:\.[\w-]+)+/g, "[email]")
    .replace(/[A-Za-z0-9]{20,}/g, run => (looksOpaque(run) ? REDACTED : run));

  // Truncate last: a cut through a token would leave a piece no pattern recognises.
  return out.length > max ? `${out.slice(0, max)}…` : out;
}

export function sanitizeHeaders(headers: Headers): Record<string, string> {
  const out: Record<string, string> = {};
  for (const name of SAFE_HEADERS) {
    const value = headers.get(name);
    if (value !== null) out[name] = redactText(value, 100);
  }
  return out;
}
