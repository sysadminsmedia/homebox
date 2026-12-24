import { expect, test } from "vitest";
import { recentQuery } from "./recent";

const base = { page: 1, pageSize: 5, orderDirection: "desc" };

test("each mode asks the server for the newest five", () => {
  expect(recentQuery("added")).toEqual({ ...base, orderBy: "createdAt" });
  expect(recentQuery("modified")).toEqual({ ...base, orderBy: "updatedAt" });
  expect(recentQuery("archived")).toEqual({ ...base, orderBy: "updatedAt", onlyArchived: true });
});
