import type { EntitySummary } from "~~/lib/api/types/data-contracts";
import type { UserClient } from "~~/lib/api/user";
import { type RecentMode, recentQuery } from "~~/lib/overview/recent";

export function itemsTable(api: UserClient, mode: Ref<RecentMode>) {
  // Keeps what was last read for each mode, to show when a reload fails.
  const last = new Map<RecentMode, EntitySummary[]>();

  const {
    data: items,
    pending,
    refresh,
  } = useAsyncData(
    "items",
    async () => {
      const requested = mode.value;
      const { data, error } = await api.items.getAll(recentQuery(requested));
      if (!error) last.set(requested, data.items);
      // Another mode's rows would be shown under the wrong heading.
      return last.get(requested) ?? null;
    },
    {
      deep: true,
      watch: [mode],
    }
  );

  onDataRefresh(
    items,
    pending,
    async () => {
      const requested = mode.value;
      const rows = unwrap(await api.items.getAll(recentQuery(requested))).items;
      last.set(requested, rows);
      return rows;
    },
    () => mode.value
  );

  onServerEvent(ServerEvent.EntityMutation, () => {
    console.log("entity mutation");
    refresh();
  });

  return computed(() => {
    return {
      items: items.value || [],
      /** This mode could not be read, now or before. */
      unavailable: items.value === null,
    };
  });
}
