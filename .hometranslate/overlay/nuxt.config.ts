// Wraps Homebox's own config (renamed by build.sh). Only things that would get
// in the way of an embedded, backend-less preview are changed.
import { defineNuxtConfig } from "nuxt/config";
// The extension matters: without it Node cannot load this natively.
import homebox from "./nuxt.config.homebox.ts";

export default defineNuxtConfig({
  ...homebox,
  pwa: { ...homebox.pwa, disable: true },
  telemetry: false,
});
