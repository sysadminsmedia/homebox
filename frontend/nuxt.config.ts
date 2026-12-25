import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { defineNuxtConfig } from "nuxt/config";

// Data pdf.js fetches at runtime: fonts and character maps a PDF relies on without
// embedding, and the decoders for the image formats scanners produce.
const pdfjsDir = dirname(createRequire(import.meta.url).resolve("pdfjs-dist/package.json"));
const pdfjsAssets = ["cmaps", "iccs", "standard_fonts", "wasm"].map(name => ({
  dir: join(pdfjsDir, name),
  baseURL: `/pdfjs/${name}`,
}));

// https://v3.nuxtjs.org/api/configuration/nuxt.config
export default defineNuxtConfig({
  ssr: false,

  components: {
    dirs: [],
  },

  build: {
    transpile: ["vue-i18n"],
  },

  modules: [
    "@nuxtjs/tailwindcss",
    "@pinia/nuxt",
    "@vueuse/nuxt",
    "@vite-pwa/nuxt",
    "unplugin-icons/nuxt",
    "shadcn-nuxt",
    "@nuxt/eslint",
  ],

  eslint: {
    config: {},
  },

  // Runtime config for OpenTelemetry
  // Note: otelEnabled is determined automatically by querying the backend status endpoint.
  // When the backend has telemetry enabled, the frontend will automatically enable it.
  runtimeConfig: {
    public: {
      // OpenTelemetry configuration (can be overridden by environment variables)
      otelServiceName: process.env.NUXT_PUBLIC_OTEL_SERVICE_NAME || "homebox-frontend",
      otelServiceVersion: process.env.NUXT_PUBLIC_OTEL_SERVICE_VERSION || "1.0.0",
      otelSampleRate: process.env.NUXT_PUBLIC_OTEL_SAMPLE_RATE || "1.0",
      otelDebug: process.env.NUXT_PUBLIC_OTEL_DEBUG || "false",
    },
  },

  nitro: {
    publicAssets: pdfjsAssets,

    // Dev proxy always runs at root — subpath is only relevant in production
    // where the Go backend handles it. Preserve Host (changeOrigin: false) so
    // the backend's same-origin CSRF check matches the browser's Origin header.
    devProxy: {
      "/api": {
        target: "http://localhost:7745/api",
        ws: true,
        changeOrigin: false,
      },
    },
  },

  app: {
    // cdnURL "./" produces relative asset paths in the built HTML (e.g. ./_nuxt/app.js).
    // These are resolved by the <base href> tag that the Go backend injects at runtime.
    cdnURL: "./",
    head: {
      script: [{ src: "./set-theme.js" }],
    },
  },

  css: ["@/assets/css/main.css"],

  pwa: {
    workbox: {
      navigateFallbackDenylist: [/\/api\/v\d+/],
      cleanupOutdatedCaches: true,
      runtimeCaching: [
        {
          // Diagnostics probes carry `_probe` and must see the network, never the cache.
          // Nor is the coverage report cached: the cache is keyed by URL alone, so it
          // would show one collection's totals under another.
          // Product lookups and the "do I already own this?" reads (`live=1`, stored
          // barcodes) stay out too: a cached inventory would pass for a complete search.
          urlPattern:
            /\/api\/v\d+(?!\d|\/coverage|\/products\/|\/entities\/fields\/values\?field=Product|\/entities[^#]*[?&]live=1|[^#]*[?&]_probe=)/,
          handler: "NetworkFirst",
          method: "GET",
          options: {
            cacheName: "api-cache",
            cacheableResponse: { statuses: [0, 200] },
            // Videos are too large to keep, and a cached full response would be
            // handed to a player asking for a byte range, which Safari refuses.
            // The plugin is copied into sw.js as source: keep it self-contained.
            plugins: [
              {
                cacheWillUpdate: async ({ response }: { response: Response }) => {
                  return response.headers.get("Content-Type")?.startsWith("video/") ? null : response;
                },
              },
            ],
            expiration: { maxAgeSeconds: 60 * 60 * 24 },
          },
        },
      ],
    },
    registerType: "autoUpdate",
    injectRegister: "script",
    injectManifest: {
      swSrc: "sw.js",
    },
    devOptions: {
      // Enable to troubleshoot during development
      enabled: false,
    },
    manifest: {
      name: "Homebox",
      short_name: "Homebox",
      description: "Home Inventory App",
      theme_color: "#5b7f67",
      start_url: "./home",
      icons: [
        {
          src: "pwa-192x192.png",
          sizes: "192x192",
          type: "image/png",
        },
        {
          src: "pwa-512x512.png",
          sizes: "512x512",
          type: "image/png",
        },
        {
          src: "pwa-512x512.png",
          sizes: "512x512",
          type: "image/png",
          purpose: "any maskable",
        },
      ],
    },
  },
  postcss: {
    plugins: {
      tailwindcss: {},
      autoprefixer: {},
    },
  },

  compatibilityDate: "2024-11-29",
});
