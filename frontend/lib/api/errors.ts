import type { TResponse } from "~~/lib/requests";

type Translate = (key: string, ...args: never[]) => string;

/**
 * A user-facing message for a failed API call: the server's error text
 * when it sent one (for example which permission is missing), otherwise
 * the generic failure message.
 */
export function apiErrorMessage(t: Translate, res: TResponse<unknown>): string {
  const data = res.data as { error?: unknown } | undefined;
  const detail = data && typeof data === "object" && typeof data.error === "string" ? data.error : "";
  if (res.status === 403) {
    return detail ? `${t("errors.forbidden")}: ${detail}` : t("errors.forbidden");
  }
  return detail ? `${t("errors.api_failure")}${detail}` : `${t("errors.api_failure")}${res.status}`;
}
