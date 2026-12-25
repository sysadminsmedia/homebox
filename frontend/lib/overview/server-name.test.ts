import { expect, test } from "vitest";
import { serverDisplayName } from "./server-name";

test("shows the hostname or the chosen name, never the hostname when custom is chosen", () => {
  expect(serverDisplayName({ mode: "hostname", name: "Home" }, "hb.example.com")).toBe("hb.example.com");
  expect(serverDisplayName({ mode: "custom", name: " Home " }, "hb.example.com")).toBe("Home");
  expect(serverDisplayName({ mode: "custom", name: "  " }, "hb.example.com")).toBe("Homebox");
});
