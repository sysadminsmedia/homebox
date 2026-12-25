export type Category =
  | "ok"
  | "unexpected_content"
  | "unauthorized"
  | "forbidden"
  | "not_found"
  | "rate_limited"
  | "client_error"
  | "server_error"
  | "timeout"
  | "offline"
  | "network";

export type Outcome = {
  /** Absent when the request never got a response. */
  status?: number | null;
  /** `name` of the error `fetch` rejected with. */
  errorName?: string;
  contentType?: string | null;
  online?: boolean;
};

export function categorize({ status, errorName, contentType, online }: Outcome): Category {
  if (!status) {
    if (errorName === "AbortError" || errorName === "TimeoutError") return "timeout";
    // DNS, CORS, TLS and a refused connection all reject the same way in a browser.
    return online === false ? "offline" : "network";
  }

  if (status >= 200 && status < 300) {
    // Every probed endpoint answers JSON. A captive portal or a proxy does something else.
    return contentType?.startsWith("application/json") ? "ok" : "unexpected_content";
  }

  if (status === 401) return "unauthorized";
  if (status === 403) return "forbidden";
  if (status === 404) return "not_found";
  if (status === 429) return "rate_limited";
  if (status >= 500) return "server_error";
  return "client_error";
}

export function isPass(category: Category): boolean {
  return category === "ok";
}
