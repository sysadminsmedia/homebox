// The files the floor plan editor makes. Each save attaches a new SVG whose name carries the time and a random
// suffix, and the file it replaces is deleted: only a file with such a name is the editor's to delete, so a drawing
// someone attached themselves (and then set as the layout's drawing through the API or an import) stays.

const EDITOR_NAME = /^floor-plan-\d{10,}-[a-z0-9]{1,8}\.svg$/;

/** A file name no one else's upload shares: the time, then a random suffix. */
export function newDrawingTitle(now = Date.now(), random = Math.random()): string {
  return `floor-plan-${now}-${random.toString(36).slice(2, 8).padEnd(6, "0")}.svg`;
}

/** Whether an attachment is one the editor made, from its name and the plain "attachment" type it is saved with. */
export function madeByEditor(a: { title: string; type: string } | undefined): boolean {
  return !!a && a.type === "attachment" && EDITOR_NAME.test(a.title);
}
