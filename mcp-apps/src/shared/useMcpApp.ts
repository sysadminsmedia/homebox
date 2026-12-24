import { ref, shallowRef, onMounted } from "vue";
import {
  App,
  applyDocumentTheme,
  applyHostStyleVariables,
  applyHostFonts,
  type McpUiHostContext,
} from "@modelcontextprotocol/ext-apps";
import type { AppConfig } from "./types";

interface CallToolResponse {
  content?: Array<{ type: string; text?: string }>;
  structuredContent?: unknown;
  isError?: boolean;
}

export function extractResultData<T>(result: CallToolResponse | undefined | null): T | null {
  if (!result) return null;
  if (result.structuredContent !== undefined && result.structuredContent !== null) {
    return result.structuredContent as T;
  }
  const textBlock = result.content?.find(c => c.type === "text" && typeof c.text === "string");
  if (!textBlock?.text) return null;
  try {
    return JSON.parse(textBlock.text) as T;
  } catch {
    return null;
  }
}

export function useMcpApp<TResult = unknown>(appName: string) {
  const app = shallowRef<App | null>(null);
  const connected = ref(false);
  const toolInput = ref<Record<string, unknown> | null>(null);
  const toolResult = ref<TResult | null>(null);
  const error = ref<string | null>(null);
  const config = ref<AppConfig>({
    readonly: true,
    webUrl: "",
    appBase: "/",
    tenantId: "",
    currency: "USD",
  });

  function applyHostContext(ctx: McpUiHostContext | undefined) {
    if (!ctx) return;
    if (ctx.theme === "dark" || ctx.theme === "light") {
      applyDocumentTheme(ctx.theme);
      document.documentElement.classList.toggle("dark", ctx.theme === "dark");
    }
    if (ctx.styles?.variables) {
      applyHostStyleVariables(ctx.styles.variables);
    }
    if (ctx.styles?.css?.fonts) {
      applyHostFonts(ctx.styles.css.fonts);
    }
  }

  async function callTool<T = unknown>(name: string, args: Record<string, unknown> = {}): Promise<T> {
    if (!app.value) {
      throw new Error("MCP App is not connected");
    }
    const res = (await app.value.callServerTool({ name, arguments: args })) as CallToolResponse;
    if (res.isError) {
      const msg = res.content?.find(c => c.type === "text")?.text ?? `Tool ${name} failed`;
      throw new Error(msg);
    }
    const data = extractResultData<T>(res);
    if (data === null) {
      throw new Error(`Tool ${name} returned no structured data`);
    }
    return data;
  }

  async function openLink(url: string) {
    if (!url) return;
    try {
      if (app.value) {
        const res = (await app.value.openLink({ url })) as { isError?: boolean } | undefined;
        if (res?.isError) {
          error.value = `Host refused to open link: ${url}`;
        }
      } else {
        window.open(url, "_blank", "noopener,noreferrer");
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : String(err);
    }
  }

  onMounted(async () => {
    try {
      const instance = new App({ name: appName, version: "1.0.0" });

      instance.ontoolinput = params => {
        toolInput.value = (params?.arguments ?? null) as Record<string, unknown> | null;
      };

      instance.ontoolresult = params => {
        const data = extractResultData<TResult>(params as CallToolResponse);
        if (data !== null) {
          toolResult.value = data;
        }
      };

      instance.onhostcontextchanged = ctx => {
        applyHostContext(ctx);
      };

      instance.onerror = err => {
        error.value = err instanceof Error ? err.message : String(err);
      };

      await instance.connect();
      app.value = instance;
      connected.value = true;

      applyHostContext(instance.getHostContext?.());

      try {
        config.value = await callTool<AppConfig>("app_config_get");
      } catch {
        // Keep safe defaults (readonly: true) if config tool is unavailable.
      }
    } catch (err) {
      error.value = err instanceof Error ? err.message : String(err);
    }
  });

  return {
    app,
    connected,
    config,
    toolInput,
    toolResult,
    error,
    callTool,
    openLink,
  };
}
