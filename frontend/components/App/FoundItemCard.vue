<script setup lang="ts">
  import MdiHandHeart from "~icons/mdi/hand-heart";
  import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
  import type { PublicContact } from "~~/lib/api/types/data-contracts";

  defineProps<{ contact: PublicContact }>();
</script>

<template>
  <Card class="mb-4 md:w-[500px]" data-testid="found-item-card">
    <CardHeader>
      <CardTitle as="h2" class="flex items-center gap-2">
        <MdiHandHeart class="mr-1 size-7" aria-hidden="true" />
        {{ $t("index.found_item") }}
      </CardTitle>
    </CardHeader>
    <!-- Interpolated text only: never render this as HTML or markdown, or turn it into links. -->
    <CardContent class="flex flex-col gap-4 break-words">
      <p v-if="contact.message" class="whitespace-pre-line">{{ contact.message }}</p>
      <p v-if="contact.details" class="select-all whitespace-pre-line font-medium">{{ contact.details }}</p>
    </CardContent>
  </Card>
</template>
