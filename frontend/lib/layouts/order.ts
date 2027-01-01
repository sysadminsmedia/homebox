/** The ids with the one at `from` moved to `to`, the others keeping their order. Out-of-range moves change nothing. */
export function moveTo<T>(list: T[], from: number, to: number): T[] {
  if (from === to || from < 0 || to < 0 || from >= list.length || to >= list.length) {
    return list;
  }
  const out = list.slice();
  const [it] = out.splice(from, 1);
  out.splice(to, 0, it as T);
  return out;
}

/** The ids with `id` moved one place up (-1) or down (+1); unchanged at either end or when it is not listed. */
export function moveBy(ids: string[], id: string, delta: -1 | 1): string[] {
  const i = ids.indexOf(id);
  return i < 0 ? ids : moveTo(ids, i, i + delta);
}
