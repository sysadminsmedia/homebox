<template>
  <DropdownMenuItem class="group cursor-pointer text-lg" @click="open">
    {{ $t("menu.quick_add") }}
  </DropdownMenuItem>
</template>

<script setup lang="ts">
  import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
  import { useSidebar } from "@/components/ui/sidebar/utils";

  // Inside the sidebar, so that the sheet it is in on phones can be closed.
  const { setOpenMobile } = useSidebar();

  function open() {
    setOpenMobile(false);
    navigateTo("/quick-add");
  }
</script>
