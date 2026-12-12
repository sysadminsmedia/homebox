// The steps of an edit, for undo of a drag that reports many positions but is one change.
/** The history of an edit: the start, then one step per change. */
export class EditHistory<T> {
  private readonly steps: T[];
  constructor(start: T) {
    this.steps = [start];
  }
  get start(): T {
    return this.steps[0]!;
  }
  get current(): T {
    return this.steps[this.steps.length - 1]!;
  }
  get canUndo(): boolean {
    return this.steps.length > 1;
  }
  push(next: T): void {
    if (next !== this.current) this.steps.push(next);
  }
  /** Replaces the latest step, for a drag that reports many positions but is one change. */
  replace(next: T): void {
    if (this.steps.length > 1) this.steps[this.steps.length - 1] = next;
    else this.push(next);
  }
  undo(): T {
    if (this.canUndo) this.steps.pop();
    return this.current;
  }
}
