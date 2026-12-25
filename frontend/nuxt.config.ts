import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { defineNuxtConfig } from "nuxt/config";
import { API_CACHE, IMAGE_CACHE } from "./lib/offline/cache.ts";
import {
  apiCacheKey,
  fromCache,
  gatewayIsOffline,
  imageCacheKey,
  isApiRequest,
  isImageRequest,
  jsonOnly,
  noteStart,
  skipNetworkWhenOffline,
  smallImagesOnly,
} from "./lib/offline/sw-plugins.ts";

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
      // viewport-fit=cover exposes env(safe-area-inset-*) to main.css and the layouts
      viewport: "width=device-width, initial-scale=1, viewport-fit=cover",
      meta: [
        { name: "mobile-web-app-capable", content: "yes" },
        { name: "apple-mobile-web-app-capable", content: "yes" },
        // opaque: white status text over the page would be unreadable in light themes
        { name: "apple-mobile-web-app-status-bar-style", content: "default" },
      ],
      script: [{ src: "./set-theme.js" }],
    },
  },

  css: ["@/assets/css/main.css"],

  pwa: {
    workbox: {
      // The app shell. Per-route copies of index.html are not needed, and the
      // pdf.js data is too large to fetch before anyone opens a PDF.
      globPatterns: ["index.html", "_nuxt/**/*.{js,mjs,css,json,wasm,woff2}", "*.{png,svg,ico,jpg,js,webmanifest}"],
      globIgnores: ["sw.js", "workbox-*.js"],
      maximumFileSizeToCacheInBytes: 8 * 1024 * 1024,
      // The module's default rewrites index.html to "/", which is the wrong
      // page when HomeBox is served under a sub-path.
      manifestTransforms: [entries => ({ manifest: entries, warnings: [] })],
      navigateFallback: "index.html",
      // Pages the server renders itself.
      navigateFallbackDenylist: [/\/(api|swagger|mcp|\.well-known)(\/|$)/],
      cleanupOutdatedCaches: true,
      skipWaiting: true,
      clientsClaim: true,
      // Only GETs are cached; writes and anything unmatched go to the network.
      runtimeCaching: [
        {
          urlPattern: isImageRequest,
          handler: "StaleWhileRevalidate",
          method: "GET",
          options: {
            cacheName: IMAGE_CACHE,
            expiration: { maxEntries: 300, maxAgeSeconds: 60 * 60 * 24 * 30, purgeOnQuotaError: true },
            plugins: [
              {
                cacheKeyWillBeUsed: imageCacheKey,
                requestWillFetch: noteStart,
                cacheWillUpdate: smallImagesOnly,
                cachedResponseWillBeUsed: fromCache,
              },
            ],
          },
        },
        {
          urlPattern: isApiRequest,
          handler: "NetworkFirst",
          method: "GET",
          options: {
            cacheName: API_CACHE,
            networkTimeoutSeconds: 5,
            expiration: { maxEntries: 500, maxAgeSeconds: 60 * 60 * 24 * 30, purgeOnQuotaError: true },
            plugins: [
              {
                cacheKeyWillBeUsed: apiCacheKey,
                cacheWillUpdate: jsonOnly,
                requestWillFetch: skipNetworkWhenOffline,
                fetchDidSucceed: gatewayIsOffline,
                cachedResponseWillBeUsed: fromCache,
              },
            ],
          },
        },
      ],
    },
    registerType: "autoUpdate",
    // Registered by plugins/connectivity.client.ts, which knows the sub-path.
    injectRegister: false,
    client: {
      registerPlugin: false,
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
