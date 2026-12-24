/**
 * API URLs the service worker caches. The status ping is left out: a cached
 * reply would make an unreachable server look online. nuxt.config.ts imports
 * this file, so it must not import anything itself.
 */
export const API_CACHE_PATTERN = /\/api\/v\d+(?!\d|\/status\?ping)/;
