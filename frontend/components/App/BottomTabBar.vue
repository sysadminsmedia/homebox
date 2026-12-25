<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import MdiHome from "~icons/mdi/home";
  import MdiMagnify from "~icons/mdi/magnify";
  import MdiPlus from "~icons/mdi/plus";
  import MdiQrcodeScan from "~icons/mdi/qrcode-scan";
  import MdiFileTree from "~icons/mdi/file-tree";
  import MdiTagMultiple from "~icons/mdi/tag-multiple";
  import MdiMenu from "~icons/mdi/menu";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
  } from "@/components/ui/dropdown-menu";
  import { useSidebar } from "@/components/ui/sidebar";
  import QuickAddMenuItem from "~/components/QuickAdd/MenuItem.vue";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import { resolveCenterAction, resolvePrimaryTab } from "~~/lib/mobile/tabs";

  defineProps<{
    createActions: { id: number; label: string; run: () => void }[];
  }>();

  const { t } = useI18n();
  const route = useRoute();
  const { openDialog } = useDialog();
  const { openMobile, setOpenMobile } = useSidebar();
  const preferences = useViewPreferences();

  const centerAction = computed(() => resolveCenterAction(preferences.value.mobileCenterAction));

  const leading = computed(() => [
    { to: "/home", label: t("menu.home"), icon: MdiHome },
    { to: "/search", label: t("global.items"), icon: MdiMagnify },
  ]);

  const primary = computed(() =>
    resolvePrimaryTab(preferences.value.mobilePrimaryTab) === "tags"
      ? { to: "/tags", label: t("global.tags"), icon: MdiTagMultiple }
      : { to: "/locations", label: t("menu.locations"), icon: MdiFileTree }
  );

  const tabClass =
    "flex h-14 w-full min-w-0 flex-col items-center justify-center gap-0.5 text-xs outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-ring";
  const stateClass = (to: string) => (route.path === to ? "font-semibold text-primary" : "text-foreground");
</script>

<template>
  <!-- Phones only; the sidebar and header cover wider screens. -->
  <nav
    data-bottom-tab-bar
    :aria-label="$t('components.app.bottom_tab_bar.label')"
    class="fixed inset-x-0 bottom-0 z-20 border-t bg-background pb-[env(safe-area-inset-bottom,0px)] pl-[env(safe-area-inset-left,0px)] pr-[env(safe-area-inset-right,0px)] md:hidden print:hidden"
  >
    <ul class="grid grid-cols-5">
      <li v-for="tab in leading" :key="tab.to" class="min-w-0">
        <NuxtLink
          :to="tab.to"
          :class="[tabClass, stateClass(tab.to)]"
          :aria-current="route.path === tab.to ? 'page' : undefined"
        >
          <component :is="tab.icon" class="size-6" aria-hidden="true" />
          <span class="max-w-full truncate px-1">{{ tab.label }}</span>
        </NuxtLink>
      </li>

      <li class="min-w-0">
        <button v-if="centerAction === 'scan'" type="button" :class="tabClass" @click="openDialog(DialogID.Scanner)">
          <span class="flex size-8 items-center justify-center rounded-full bg-primary text-primary-foreground">
            <MdiQrcodeScan class="size-5" aria-hidden="true" />
          </span>
          <span class="max-w-full truncate px-1">{{ $t("components.app.bottom_tab_bar.scan") }}</span>
        </button>
        <DropdownMenu v-else>
          <div v-write-guard>
            <DropdownMenuTrigger :class="tabClass">
              <span class="flex size-8 items-center justify-center rounded-full bg-primary text-primary-foreground">
                <MdiPlus class="size-5" aria-hidden="true" />
              </span>
              <span class="max-w-full truncate px-1">{{ $t("components.app.bottom_tab_bar.add") }}</span>
            </DropdownMenuTrigger>
          </div>
          <DropdownMenuContent side="top" class="z-40">
            <DropdownMenuItem
              v-for="action in createActions"
              :key="action.id"
              class="cursor-pointer text-lg"
              @click="action.run"
            >
              {{ action.label }}
            </DropdownMenuItem>
            <QuickAddMenuItem />
          </DropdownMenuContent>
        </DropdownMenu>
      </li>

      <li class="min-w-0">
        <NuxtLink
          :to="primary.to"
          :class="[tabClass, stateClass(primary.to)]"
          :aria-current="route.path === primary.to ? 'page' : undefined"
        >
          <component :is="primary.icon" class="size-6" aria-hidden="true" />
          <span class="max-w-full truncate px-1">{{ primary.label }}</span>
        </NuxtLink>
      </li>

      <li class="min-w-0">
        <button
          type="button"
          :class="tabClass"
          aria-haspopup="dialog"
          :aria-expanded="openMobile"
          @click="setOpenMobile(true)"
        >
          <MdiMenu class="size-6" aria-hidden="true" />
          <span class="max-w-full truncate px-1">{{ $t("components.app.bottom_tab_bar.more") }}</span>
        </button>
      </li>
    </ul>
  </nav>
</template>
