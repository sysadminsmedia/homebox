export type ServerNamePreference = { mode: "hostname" | "custom"; name: string };

/**
 * The server's name on the overview. Choosing "custom" is for privacy in
 * screenshots, so it never falls back to the hostname.
 */
export function serverDisplayName(preference: ServerNamePreference, hostname: string): string {
  if (preference.mode === "hostname") return hostname;
  return preference.name.trim() || "Homebox";
}
