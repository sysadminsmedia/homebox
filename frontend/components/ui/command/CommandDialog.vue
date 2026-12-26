<script setup lang="ts">
import type { DialogRootEmits, DialogRootProps } from 'reka-ui'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { useForwardPropsEmits } from 'reka-ui'
import { computed } from 'vue'
import Command from './Command.vue'
import type { DialogID } from '@/components/ui/dialog-provider/utils';

const props = defineProps<DialogRootProps & {
  dialogId: DialogID
  /** Accessible name of the dialog; rendered visually hidden. */
  title?: string
  description?: string
}>();
const emits = defineEmits<DialogRootEmits>()

const forwarded = useForwardPropsEmits(computed(() => {
  const { title: _t, description: _d, ...rest } = props
  return rest
}), emits)
</script>

<template>
  <Dialog v-bind="forwarded">
    <!-- https://github.com/unovue/reka-ui/issues/1743 -->
    <DialogContent class="overflow-hidden p-0 shadow-lg" disable-portal>
      <DialogTitle v-if="title" class="sr-only">{{ title }}</DialogTitle>
      <DialogDescription v-if="description" class="sr-only">{{ description }}</DialogDescription>
      <Command class="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:font-medium [&_[cmdk-group-heading]]:text-muted-foreground [&_[cmdk-group]:not([hidden])_~[cmdk-group]]:pt-0 [&_[cmdk-group]]:px-2 [&_[cmdk-input-wrapper]_svg]:h-5 [&_[cmdk-input-wrapper]_svg]:w-5 [&_[cmdk-input]]:h-12 [&_[cmdk-item]]:px-2 [&_[cmdk-item]]:py-3 [&_[cmdk-item]_svg]:h-5 [&_[cmdk-item]_svg]:w-5">
        <slot />
      </Command>
    </DialogContent>
  </Dialog>
</template>
