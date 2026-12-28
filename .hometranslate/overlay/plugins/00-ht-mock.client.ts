/* eslint-disable */
// Answers Homebox's API calls from recorded demo data, so the preview needs no
// backend and nothing a translator clicks can change anything.
import { currentSession } from "~/lib/ht-bridge";

type Fixture = { status: number; body: unknown };

const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/gi;

function sorted(url: URL) {
  const q = new URLSearchParams(url.search);
  q.sort();
  const s = q.toString();
  return url.pathname + (s ? "?" + s : "");
}

export default defineNuxtPlugin({
  name: "ht-mock",
  order: -50,
  async setup() {
    const w = window as any;
    const cfg = (w.__HT__ ||= {});

    // The session cookie only tells the UI which screens to show.
    const signedOut = currentSession() === "signed-out";
    document.cookie = "hb.auth.session=" + (signedOut ? "; Max-Age=0" : "true") + "; path=/; SameSite=Lax";
    if (cfg.record) return;

    const realFetch = window.fetch.bind(window);
    const data = await realFetch(new URL("__ht/fixtures.json", document.baseURI)).then(r => r.json());
    const exact: Record<string, Fixture> = data.responses;
    const byPath: Record<string, Fixture> = {};
    const byShape: Record<string, Fixture> = {};
    for (const [k, v] of Object.entries(exact)) {
      const path = k.split("?")[0]!;
      byPath[path] ??= v;
      byShape[path.replace(UUID, ":id")] ??= v;
    }

    window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      const raw = input instanceof Request ? input.url : String(input);
      const url = new URL(raw, document.baseURI);
      const at = url.pathname.indexOf("/api/v1/");
      if (at < 0) return realFetch(input, init);
      url.pathname = url.pathname.slice(at); // a static copy may live under a longer path

      const method = (init?.method || (input instanceof Request ? input.method : "GET")).toUpperCase();
      const reply = (status: number, body: unknown) =>
        new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
      if (method !== "GET") return reply(422, { error: "This is a preview, so nothing is saved." });

      const path = url.pathname;
      const hit = exact[sorted(url)] || byPath[path] || byShape[path.replace(UUID, ":id")];
      return hit ? reply(hit.status, hit.body) : reply(404, { error: "not recorded" });
    };
  },
});
