import { useI18n } from "vue-i18n";
import { toast } from "@/components/ui/sonner";

import type { NewEntry } from "~/lib/label-queue";

/** Add to the print queue, and say so with a way to get there. */
export function useQueueLabels() {
  const queue = useLabelQueue();
  const { t } = useI18n();

  return (added: NewEntry[]) => {
    queue.add(added);
    const count = added.reduce((sum, entry) => sum + entry.copies, 0);
    toast.success(t("components.label_template.queue.added", { count }), {
      action: {
        label: t("components.label_template.queue.view"),
        onClick: () => void navigateTo("/label-templates/queue"),
      },
    });
  };
}
