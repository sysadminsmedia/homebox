<template>
  <div class="flex flex-col gap-1">
    <Label :for="id" class="px-1">
      {{ label || $t("components.entity.parent_selector.label") }}
    </Label>

    <Popover v-model:open="open">
      <PopoverTrigger as-child>
        <Button :id="id" variant="outline" role="combobox" :aria-expanded="open" class="w-full justify-between">
          <span class="min-w-0 flex-auto truncate text-left">
            {{ value && value.name ? value.name : placeholder || $t("components.entity.parent_selector.placeholder") }}
          </span>

          <span class="ml-2 flex items-center">
            <button
              v-if="value"
              type="button"
              class="shrink-0 rounded p-1 hover:bg-primary/20"
              :aria-label="$t('components.entity.parent_selector.clear')"
              @click.stop.prevent="clearSelection"
            >
              <X class="size-4" />
            </button>

            <ChevronsUpDown class="ml-2 size-4 shrink-0 opacity-50" />
          </span>
        </Button>
      </PopoverTrigger>
      <PopoverContent class="w-[--reka-popper-anchor-width] p-0">
        <Command :ignore-filter="true">
          <CommandInput
            v-model="search"
            :placeholder="$t('components.entity.parent_selector.search')"
            :display-value="_ => ''"
          />
          <CommandEmpty>{{ $t("components.entity.parent_selector.no_results") }}</CommandEmpty>
          <CommandList>
            <CommandGroup>
              <CommandItem
                v-for="container in filteredContainers"
                :key="container.id"
                :value="container.id"
                @select="select(container)"
              >
                <Check :class="cn('mr-2 h-4 w-4', value?.id === container.id ? 'opacity-100' : 'opacity-0')" />
                <div>
                  <div class="flex w-full">
                    {{ container.name }}
                  </div>
                  <div v-if="container.name !== container.treeString" class="mt-1 text-xs text-muted-foreground">
                    {{ container.treeString }}
                  </div>
                </div>
              </CommandItem>
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  </div>
</template>

<script setup lang="ts">
  import { Check, ChevronsUpDown, X } from "lucide-vue-next";
  import { Button } from "~/components/ui/button";
  import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "~/components/ui/command";
  import { Label } from "~/components/ui/label";
  import { Popover, PopoverContent, PopoverTrigger } from "~/components/ui/popover";
  import { cn } from "~/lib/utils";
  import { filterContainers, useContainers, type FlatTreeItem } from "~~/composables/use-containers";

  type Parent = { id: string; name: string };

  const props = defineProps<{
    modelValue?: Parent | null;
    label?: string;
    placeholder?: string;
    /** Leaves out this entity and everything in it */
    excludeId?: string;
  }>();
  const emit = defineEmits<{ "update:modelValue": [value: FlatTreeItem | null] }>();

  const open = ref(false);
  const search = ref("");
  const id = useId();
  const containers = useContainers(() => props.excludeId);
  const value = computed(() => props.modelValue);

  function select(container: FlatTreeItem) {
    emit("update:modelValue", value.value?.id === container.id ? null : container);
    open.value = false;
  }

  function clearSelection() {
    emit("update:modelValue", null);
    search.value = "";
    open.value = false;
  }

  const filteredContainers = computed(() => filterContainers(search.value, containers.value));

  // Reset search when value is cleared
  watch(value, () => {
    if (!value.value) {
      search.value = "";
    }
  });
</script>
