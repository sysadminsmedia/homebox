/**
 * One renderer per label of a batch, each called just before its label prints.
 * `render` must not read anything the user can change while the batch runs.
 */
export function batchLabels(ids: string[], render: (id: string) => Promise<Blob>): Array<() => Promise<Blob>> {
  // Render each entity once, however many copies it needs.
  const rendered = new Map<string, Promise<Blob>>();
  return ids.map(id => () => {
    const blob = rendered.get(id) ?? render(id);
    rendered.set(id, blob);
    return blob;
  });
}
