/** What the editor changes when a different label preset is picked. */

interface Preset {
  key: string;
  height: number;
  tapeMm?: number;
}

interface Saved {
  preset: string;
  width: number;
  height: number;
  dpi: number;
  autoLength: boolean;
}

export function changePreset(key: string, saved: Saved, presets: Preset[]) {
  const preset = presets.find(p => p.key === key);
  // Tape has one printable height and resolution, and its length follows the content.
  const tape = preset?.tapeMm ? { height: preset.height, dpi: 180 } : undefined;

  if (key === saved.preset) {
    // Picking another preset may have changed these; put the saved ones back.
    const restored = { height: saved.height, dpi: saved.dpi, ...tape };
    return {
      settings: tape ? { width: saved.width, ...restored } : restored,
      autoLength: saved.autoLength,
      dropSheetLayout: false,
    };
  }
  return { settings: tape ?? {}, autoLength: !!tape, dropSheetLayout: true };
}
