<template>
  <div role="status" aria-live="polite">
    <NuxtLink
      v-if="match"
      :to="entityPath(match)"
      class="mb-4 flex items-center gap-3 rounded-md border border-primary/40 bg-primary/5 p-3 text-sm hover:bg-primary/10"
    >
      <MdiQrcode class="size-5 shrink-0 text-primary" aria-hidden="true" />
      <span class="min-w-0 flex-1">
        <span class="block font-medium">{{ match.name }}</span>
        <span class="block text-muted-foreground">
          {{
            match.entityType?.isLocation
              ? $t("external_code.search.exact_match_location")
              : $t("external_code.search.exact_match_item")
          }}
          <code class="break-all font-mono">{{ match.externalCode }}</code>
        </span>
      </span>
      <MdiChevronRight class="size-5 shrink-0" aria-hidden="true" />
    </NuxtLink>
  </div>
</template>

<script setup lang="ts">
  import type { EntityOut } from "~~/lib/api/types/data-contracts";
  import MdiQrcode from "~icons/mdi/qrcode";
  import MdiChevronRight from "~icons/mdi/chevron-right";
  import { entityPath, normalizeExternalCode, useExternalCodes } from "~/composables/use-external-codes";

  const props = defineProps<{ query: string }>();

  const { enabled, lookup } = useExternalCodes();
  const match = ref<EntityOut | null>(null);

  // Search results are substring matches across many fields; an entity whose
  // external code equals the query exactly is pinned above them, since that is
  // almost always what a scanned or pasted code is looking for.
  let seq = 0;
  async function update(q: string) {
    const current = ++seq;
    const code = normalizeExternalCode(q);
    if (!enabled.value || !code) {
      match.value = null;
      return;
    }
    const res = await lookup(code);
    // Publish only for the latest lookup, and only if the query and the
    // setting still match what was looked up.
    if (current !== seq || !enabled.value || normalizeExternalCode(props.query) !== code) return;
    match.value = res.status === "found" ? res.entity : null;
  }

  // Clear right away when the query or setting changes (not debounced), so a
  // match for an earlier query is never shown next to newer results.
  watch(
    () => [normalizeExternalCode(props.query), enabled.value] as const,
    () => {
      seq++;
      match.value = null;
    }
  );

  watchDebounced(
    () => [props.query, enabled.value] as const,
    ([q]) => update(q),
    {
      debounce: 250,
      maxWait: 1000,
      immediate: true,
    }
  );
</script>
