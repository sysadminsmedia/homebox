/** The letters of the jump rail. "#" covers digits, symbols and other scripts. */
export const ALPHABET = ["#", ..."ABCDEFGHIJKLMNOPQRSTUVWXYZ"];

export type SortDirection = "asc" | "desc";

/** The rail letter a name is filed under. */
export function alphaKey(name: string): string {
  const first = name.trim().normalize("NFD").charAt(0).toUpperCase();
  return first >= "A" && first <= "Z" ? first : "#";
}

export function availableLetters(names: string[]): Set<string> {
  return new Set(names.map(alphaKey));
}

/**
 * The position in `names`, sorted ascending, to jump to for `letter`: the first
 * name filed under it or a later letter, else the last name. -1 when empty.
 */
export function jumpIndex(names: string[], letter: string): number {
  const index = names.findIndex(name => {
    const key = alphaKey(name);
    return letter === "#" ? key === "#" : key !== "#" && key >= letter;
  });
  if (index !== -1) return index;
  // "#" leads an ascending list, so without such names it means the top.
  return letter === "#" ? Math.min(0, names.length - 1) : names.length - 1;
}

/**
 * The position of `letter` in a list the server sorts by name, ignoring case.
 * `countBefore` asks the server how many names sort before a value.
 *
 * Where "#" names land depends on the database collation, and on SQLite names
 * with non-ASCII initials sort after "z", so those two are approximate.
 */
export async function serverJumpOffset(
  letter: string,
  direction: SortDirection,
  total: number,
  countBefore: (value: string) => Promise<number>
): Promise<number> {
  let offset: number;
  if (direction === "asc") {
    offset = letter === "#" ? 0 : await countBefore(letter.toLowerCase());
  } else if (letter === "Z") {
    // Nothing portable sorts after "z", and Z names lead a descending list.
    offset = 0;
  } else {
    // Skip every name from the next letter on.
    const next = letter === "#" ? "a" : String.fromCharCode(letter.charCodeAt(0) + 1).toLowerCase();
    offset = total - (await countBefore(next));
  }
  return Math.max(0, Math.min(offset, total - 1));
}

/** The 1-based page holding the item at `offset`, and its index on that page. */
export function pagePosition(offset: number, pageSize: number): { page: number; index: number } {
  return { page: Math.floor(offset / pageSize) + 1, index: offset % pageSize };
}

/** Scrolls so that `element` sits just below the sticky header. */
export function scrollBelowHeader(element: HTMLElement) {
  element.style.scrollMarginTop = "calc(var(--header-height-mobile) + 0.5rem)";
  element.scrollIntoView({ block: "start", behavior: "auto" });
}
