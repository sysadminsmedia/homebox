import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";

import type { NewEntry } from "~/lib/label-queue";

/** Add to the print queue, and say so with a way to get there. */
export function useQueueLabels() {
  const queue = useLabelQueue();
  const { t } = useI18n();

  return (added: NewEntry[]) => {
    const count = queue.add(added);
    const capped = count < added.reduce((sum, entry) => sum + entry.copies, 0);
    const message = count
      ? t("components.label_template.queue.added", { count })
      : t("components.label_template.queue.nothing_added");
    toast[count ? "success" : "info"](message, {
      description: capped ? t("components.label_template.queue.capped") : undefined,
      action: {
        label: t("components.label_template.queue.view"),
        onClick: () => void navigateTo("/label-templates/queue"),
      },
    });
  };
}
