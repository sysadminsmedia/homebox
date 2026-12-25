import { redactText } from "./redact";

/**
 * Reads what a failed response says about itself. Only the fields the API uses for errors
 * are taken from JSON, so a body that echoes back user data is not copied wholesale.
 */
export async function describeErrorBody(response: Response): Promise<string> {
  let text: string;
  try {
    text = await response.text();
  } catch {
    return "";
  }

  if (response.headers.get("Content-Type")?.startsWith("application/json")) {
    try {
      const body = JSON.parse(text) as { error?: unknown; message?: unknown; fields?: unknown } | null;
      const parts = [body?.error, body?.message].filter((v): v is string => typeof v === "string" && v !== "");
      if (body?.fields && typeof body.fields === "object") {
        parts.push(`fields: ${Object.keys(body.fields).join(", ")}`);
      }
      return redactText(parts.join("; "), 300);
    } catch {
      return "";
    }
  }

  // An HTML error page from a proxy: the visible words are the useful part.
  const plain = text
    .replace(/<(script|style)[\s\S]*?<\/\1>/gi, " ")
    .replace(/<[^>]*>/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  return redactText(plain, 200);
}
