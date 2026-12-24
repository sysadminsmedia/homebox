import { route } from "../api/base/urls";

const TIMEOUT_MS = 10_000;

export type PingResult = { online: boolean; latencyMs: number | null };

export function pingUrl(now: number): string {
  return route("/status", { ping: now });
}

export async function ping(
  fetchFn: (url: string, init: RequestInit) => Promise<Response>,
  clock: () => number
): Promise<PingResult> {
  try {
    const start = clock();
    const response = await fetchFn(pingUrl(Date.now()), {
      cache: "no-store",
      signal: AbortSignal.timeout(TIMEOUT_MS),
    });
    const latencyMs = Math.round(clock() - start);
    if (response.ok && (await response.json()).health === true) {
      return { online: true, latencyMs };
    }
  } catch {
    // Unreachable, timed out, or not our server's reply.
  }
  return { online: false, latencyMs: null };
}
