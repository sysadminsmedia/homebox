<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import type { EntityTypeSummary } from "~~/lib/api/types/data-contracts";
  import MdiPlus from "~icons/mdi/plus";
  import MdiPencil from "~icons/mdi/pencil";
  import MdiDelete from "~icons/mdi/delete";
  import MdiChevronUp from "~icons/mdi/chevron-up";
  import MdiChevronDown from "~icons/mdi/chevron-down";
  import { Button } from "@/components/ui/button";
  import { Checkbox } from "@/components/ui/checkbox";
  import { Label } from "@/components/ui/label";
  import { Card } from "@/components/ui/card";
  import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from "@/components/ui/tooltip";
  import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from "@/components/ui/dialog";
  import { useDialog } from "@/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import TypeForm from "~/components/Entity/TypeForm.vue";
  import { newTypeForm, typeFormPayload, type EntityTypeForm } from "~/components/Entity/type-form";
  import { useEntityTypeStore } from "~/stores/entityTypes";
  import { entityIcon } from "~/lib/icons";
  import { menuFirst } from "~/lib/entities";
  import { getContrastTextColor } from "~/lib/utils";

  const { t } = useI18n();

  useHead({ title: `HomeBox | ${t("collection.tabs.entity_types")}` });

  const api = useUserApi();
  const confirm = useConfirm();
  const { openDialog, closeDialog } = useDialog();
  const entityTypeStore = useEntityTypeStore();

  const entityTypes = computed(() => entityTypeStore.allTypes);

  // The Create menu, followed by what isn't in it
  const menuRows = computed(() => menuFirst(entityTypes.value));
  const menuIds = computed(() => entityTypeStore.menuTypes.map(type => type.id));
  const savingMenu = ref(false);

  async function saveMenu(ids: string[]) {
    savingMenu.value = true;
    const { error } = await entityTypeStore.setMenu(ids);
    savingMenu.value = false;
    if (error) toast.error(t("components.entityTypes.toasts.menu_failed"));
  }

  function toggleInMenu(id: string, show: boolean) {
    saveMenu(show ? [...menuIds.value, id] : menuIds.value.filter(other => other !== id));
  }

  function moveInMenu(index: number, by: number) {
    const ids = [...menuIds.value];
    const [id] = ids.splice(index, 1);
    ids.splice(index + by, 0, id!);
    saveMenu(ids);
  }

  const createForm = ref(newTypeForm());

  function openCreate() {
    createForm.value = newTypeForm();
    openDialog(DialogID.CreateEntityType);
  }

  // Returns false after telling the user what is wrong
  function validate(form: EntityTypeForm) {
    if (!form.name.trim()) {
      toast.error(t("components.entityTypes.toasts.name_required"));
      return false;
    }
    const names = form.fields.map(f => f.name.trim());
    if (names.includes("") || new Set(names).size !== names.length) {
      toast.error(t("components.entityTypes.toasts.field_names"));
      return false;
    }
    return true;
  }

  async function create() {
    if (!validate(createForm.value)) return;

    const { error } = await api.entityTypes.create(typeFormPayload(createForm.value));
    if (error) {
      toast.error(t("components.entityTypes.toasts.create_failed"));
      return;
    }

    toast.success(t("components.entityTypes.toasts.create_success"));
    closeDialog(DialogID.CreateEntityType);
    entityTypeStore.refresh();
  }

  const updating = ref<EntityTypeSummary | null>(null);
  const updateForm = ref(newTypeForm());

  function openEdit(et: EntityTypeSummary) {
    updating.value = et;
    updateForm.value = newTypeForm(et);
    openDialog(DialogID.UpdateEntityType);
  }

  async function update() {
    if (!updating.value || !validate(updateForm.value)) return;

    const { id } = updating.value;
    const { error } = await api.entityTypes.update(id, { id, ...typeFormPayload(updateForm.value) });
    if (error) {
      toast.error(t("components.entityTypes.toasts.update_failed"));
      return;
    }

    toast.success(t("components.entityTypes.toasts.update_success"));
    closeDialog(DialogID.UpdateEntityType);
    entityTypeStore.refresh();
  }

  async function deleteEntityType(et: EntityTypeSummary) {
    const { isCanceled } = await confirm.open(
      t("components.entityTypes.confirm.delete_entity_type", { name: et.name })
    );
    if (isCanceled) return;

    const { error } = await api.entityTypes.delete(et.id);
    if (error) {
      toast.error(t("components.entityTypes.toasts.delete_confirm_failed"));
      return;
    }

    toast.success(t("components.entityTypes.toasts.delete_success"));
    entityTypeStore.refresh();
  }
</script>

<template>
  <div>
    <Dialog :dialog-id="DialogID.CreateEntityType">
      <DialogScrollContent class="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ t("components.entityTypes.create_dialog.title") }}</DialogTitle>
        </DialogHeader>
        <TypeForm
          v-model="createForm"
          :submit-label="t('components.entityTypes.create_dialog.button')"
          @submit="create"
        />
      </DialogScrollContent>
    </Dialog>

    <Dialog :dialog-id="DialogID.UpdateEntityType">
      <DialogScrollContent class="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ t("components.entityTypes.update_dialog.title") }}</DialogTitle>
        </DialogHeader>
        <TypeForm
          v-model="updateForm"
          :submit-label="t('components.entityTypes.update_dialog.button')"
          @submit="update"
        />
      </DialogScrollContent>
    </Dialog>

    <!-- Page Content -->
    <div class="mb-4 flex items-center justify-between">
      <h2 class="text-lg font-medium">{{ t("components.entityTypes.page.title") }}</h2>
      <Button size="sm" @click="openCreate()">
        <MdiPlus class="mr-1 size-4" />
        {{ t("components.entityTypes.page.create") }}
      </Button>
    </div>

    <div v-if="entityTypes && entityTypes.length > 0" class="flex flex-col gap-2">
      <Card v-for="et in entityTypes" :key="et.id" class="p-4">
        <div class="flex items-center gap-3">
          <div
            class="flex size-10 shrink-0 items-center justify-center rounded-full"
            :style="
              et.color
                ? { backgroundColor: et.color, color: getContrastTextColor(et.color) }
                : { backgroundColor: 'hsl(var(--accent))', color: 'hsl(var(--accent-foreground))' }
            "
          >
            <component :is="entityIcon(et.icon, et.isLocation)" class="size-5" />
          </div>

          <div class="mr-auto min-w-0">
            <span class="font-medium">{{ t(et.name) }}</span>
            <p v-if="et.defaultTemplate" class="text-xs text-muted-foreground">
              {{ t("components.entityTypes.card.default_template", { name: et.defaultTemplate.name }) }}
            </p>
            <p v-if="et.fields?.length" class="truncate text-xs text-muted-foreground">
              {{ t("components.entityTypes.card.fields", { names: et.fields.map(f => f.name).join(", ") }) }}
            </p>
          </div>

          <TooltipProvider :delay-duration="0">
            <div class="flex gap-1">
              <Tooltip>
                <TooltipTrigger as-child>
                  <Button
                    variant="ghost"
                    size="icon"
                    class="size-8"
                    :aria-label="$t('global.edit')"
                    @click="openEdit(et)"
                  >
                    <MdiPencil class="size-4" />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{{ t("components.entityTypes.card.tooltip.edit") }}</TooltipContent>
              </Tooltip>
              <Tooltip>
                <TooltipTrigger as-child>
                  <Button
                    variant="ghost"
                    size="icon"
                    class="size-8 text-destructive"
                    :aria-label="$t('global.delete')"
                    @click="deleteEntityType(et)"
                  >
                    <MdiDelete class="size-4" />
                  </Button>
                </TooltipTrigger>
                <TooltipContent>{{ t("components.entityTypes.card.tooltip.delete") }}</TooltipContent>
              </Tooltip>
            </div>
          </TooltipProvider>
        </div>
      </Card>
    </div>

    <div v-else class="flex flex-col items-center justify-center py-12 text-center">
      <p class="mb-4 text-muted-foreground">{{ t("components.entityTypes.page.empty_title") }}</p>
      <Button @click="openCreate()">
        <MdiPlus class="mr-2" />
        {{ t("components.entityTypes.page.empty_button") }}
      </Button>
    </div>

    <template v-if="menuRows.length > 0">
      <h2 class="mt-8 text-lg font-medium">{{ t("components.entityTypes.menu.title") }}</h2>
      <p class="mb-4 text-sm text-muted-foreground">{{ t("components.entityTypes.menu.description") }}</p>
      <Card class="divide-y">
        <div v-for="(et, i) in menuRows" :key="et.id" class="flex min-h-12 items-center gap-2 px-4 py-1">
          <Label class="mr-auto flex min-w-0 cursor-pointer items-center gap-3 py-2 font-normal">
            <Checkbox
              :model-value="i < menuIds.length"
              :disabled="savingMenu"
              @update:model-value="show => toggleInMenu(et.id, show === true)"
            />
            <component :is="entityIcon(et.icon, et.isLocation)" class="size-4 shrink-0" />
            <span class="truncate">{{ t(et.name) }}</span>
          </Label>
          <template v-if="i < menuIds.length">
            <Button
              variant="ghost"
              size="icon"
              class="size-8"
              :disabled="savingMenu || i === 0"
              :aria-label="t('components.entityTypes.menu.move_up', { name: t(et.name) })"
              @click="moveInMenu(i, -1)"
            >
              <MdiChevronUp />
            </Button>
            <Button
              variant="ghost"
              size="icon"
              class="size-8"
              :disabled="savingMenu || i === menuIds.length - 1"
              :aria-label="t('components.entityTypes.menu.move_down', { name: t(et.name) })"
              @click="moveInMenu(i, 1)"
            >
              <MdiChevronDown />
            </Button>
          </template>
        </div>
      </Card>
    </template>
  </div>
</template>
