export interface Sighting {
  value: string;
  isMatch: boolean;
}

/**
 * Turns a stream of per-frame detections into events: a label counts once until
 * it has been out of view for a while. All labels of the target share one
 * sighting, so a box carrying two codes is announced once.
 */
export class SightingTracker {
  private lastSeen = new Map<string, number>();
  private lastTick = -Infinity;
  private others = new Set<string>();

  constructor(
    public forgetAfterMs = 3000,
    private minTickGapMs = 400
  ) {}

  /** Distinct non-target values seen since the last reset. */
  get checkedCount(): number {
    return this.others.size;
  }

  observe(codes: Sighting[], now: number): "match" | "other" | null {
    let newMatch = false;
    let newOther = false;

    for (const code of codes) {
      const key = code.isMatch ? "match" : `other:${code.value}`;
      const seen = this.lastSeen.get(key);
      const isNew = seen === undefined || now - seen >= this.forgetAfterMs;
      this.lastSeen.set(key, now);

      if (!code.isMatch) this.others.add(code.value);
      if (!isNew) continue;
      if (code.isMatch) newMatch = true;
      else newOther = true;
    }

    if (newMatch) return "match";
    if (newOther && now - this.lastTick >= this.minTickGapMs) {
      this.lastTick = now;
      return "other";
    }
    return null;
  }

  reset(): void {
    this.lastSeen.clear();
    this.others.clear();
    this.lastTick = -Infinity;
  }
}
