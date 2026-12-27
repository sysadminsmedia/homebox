<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import {
    CommandDialog,
    CommandEmpty,
    CommandGroup,
    CommandInput,
    CommandItem,
    CommandList,
    CommandSeparator,
  } from "~/components/ui/command";
  import { Shortcut } from "~/components/ui/shortcut";
  import { useDialog, useDialogHotkey } from "~/components/ui/dialog-provider";

  export type QuickMenuAction =
    | { text: string; href: string; type: "navigate" }
    | { id: string; text: string; shortcut?: string; type: "create"; open: () => void };

  const props = defineProps({
    actions: {
      type: Array as PropType<QuickMenuAction[]>,
      required: false,
      default: () => [],
    },
  });

  const createActions = computed(() => props.actions.filter(action => action.type === "create"));

  const { t } = useI18n();
  const { closeDialog, openDialog } = useDialog();

  useDialogHotkey(DialogID.QuickMenu, { code: "Backquote", ctrl: true });

  // The combobox input must reference its listbox; the generated aria-controls
  // is empty here, so point it at the rendered list explicitly.
  const listRef = ref<{ $el?: HTMLElement } | null>(null);
  const listId = computed(() => listRef.value?.$el?.id || undefined);
</script>

<template>
  <CommandDialog :dialog-id="DialogID.QuickMenu" :title="t('components.quick_menu.title')">
    <CommandInput
      :placeholder="t('components.quick_menu.shortcut_hint')"
      :aria-label="t('components.quick_menu.title')"
      :aria-controls="listId"
      @keydown="
        (e: KeyboardEvent) => {
          const action = createActions.find(action => action.shortcut === e.key);
          if (action) {
            e.preventDefault();
            action.open();
          }
          // if esc is pressed, close the dialog
          if (e.key === 'Escape') {
            e.preventDefault();
            closeDialog(DialogID.QuickMenu);
          }
        }
      "
    />
    <CommandList ref="listRef" :aria-label="t('components.quick_menu.title')">
      <CommandSeparator />
      <CommandEmpty>{{ t("components.quick_menu.no_results") }}</CommandEmpty>
      <CommandGroup :heading="t('global.create')">
        <CommandItem
          v-for="create in createActions"
          :key="create.id"
          :value="`create_${create.id}`"
          @select="
            e => {
              e.preventDefault();
              create.open();
            }
          "
        >
          {{ create.text }}
          <Shortcut v-if="create.shortcut" class="ml-auto" size="sm" :keys="[create.shortcut]" />
        </CommandItem>
      </CommandGroup>
      <CommandSeparator />
      <CommandGroup :heading="t('global.navigate')">
        <CommandItem
          v-for="(navigate, i) in props.actions.filter(item => item.type === 'navigate')"
          :key="navigate.text"
          :value="`global.navigate_${i + 1}`"
          @select="
            () => {
              closeDialog(DialogID.QuickMenu);
              navigateTo(navigate.href);
            }
          "
        >
          {{ navigate.text }}
        </CommandItem>
        <CommandItem
          value="scanner"
          @select="
            () => {
              closeDialog(DialogID.QuickMenu);
              openDialog(DialogID.Scanner);
            }
          "
        >
          {{ t("menu.scanner") }}
        </CommandItem>
      </CommandGroup>
    </CommandList>
  </CommandDialog>
</template>
