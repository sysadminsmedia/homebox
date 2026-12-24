import { useI18n } from "vue-i18n";

import { PtouchError } from "~/lib/ptouch/driver";

/** A failed P-touch print, in words for the person at the printer. */
export function usePtouchMessage() {
  const { t } = useI18n();
  const key = "components.label_template.ptouch_error";

  return (error: unknown, neededMm: number): string => {
    if (!(error instanceof PtouchError)) return t("components.label_template.toast.print_failed");
    switch (error.kind) {
      case "wrong_tape":
        // Found on connecting, we know what is loaded; later, the printer's own words say it.
        if (error.loadedMm === undefined) return error.message;
        return error.loadedMm === 0
          ? t(`${key}.no_tape`, { needed: neededMm })
          : t(`${key}.wrong_tape`, { loaded: error.loadedMm, needed: neededMm });
      case "printer":
        return t(`${key}.printer`, { detail: error.message });
      case "unconfirmed":
        return t(`${key}.unconfirmed`);
      case "unexpected_model":
        return t(`${key}.unexpected_model`);
      default:
        return t(`${key}.unreachable`);
    }
  };
}
