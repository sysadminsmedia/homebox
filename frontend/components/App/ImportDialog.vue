<template>
  <Dialog :dialog-id="DialogID.Import">
    <DialogContent>
      <DialogHeader>
        <DialogTitle>{{ $t("components.app.import_dialog.title") }}</DialogTitle>
        <DialogDescription> {{ $t("components.app.import_dialog.description") }} </DialogDescription>
      </DialogHeader>

      <div class="flex gap-2 rounded bg-destructive p-2 text-destructive-foreground shadow-lg">
        <svg
          xmlns="http://www.w3.org/2000/svg"
          class="mb-auto size-6 shrink-0 stroke-current"
          fill="none"
          viewBox="0 0 24 24"
        >
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z"
          />
        </svg>
        <span class="text-sm">
          {{ $t("components.app.import_dialog.change_warning") }}
        </span>
      </div>

      <!-- Why the server refused the sheet (e.g. a duplicate external code). The
           dialog stays open with the file selected, so it can be fixed and sent
           again. -->
      <div
        v-if="importError"
        role="alert"
        class="rounded-md border border-destructive bg-destructive/10 p-3 text-sm [.theme-coffee_&]:text-destructive"
      >
        <p class="font-medium">
          {{
            importUnconfirmed
              ? $t("components.app.import_dialog.unconfirmed")
              : $t("components.app.import_dialog.refused")
          }}
        </p>
        <p v-if="importErrorDetail" class="mt-1 break-words">{{ importErrorDetail }}</p>
      </div>

      <!-- An earlier attempt (another file, or before the dialog was reopened)
           that failed: its outcome stays readable without touching the
           current file's state. -->
      <div
        v-if="earlierFailure"
        role="alert"
        class="rounded-md border border-destructive bg-destructive/10 p-3 text-sm [.theme-coffee_&]:text-destructive"
      >
        <p class="font-medium">
          {{ $t("components.app.import_dialog.earlier_failed", { file: earlierFailure.file }) }}
          {{
            earlierFailure.unconfirmed
              ? $t("components.app.import_dialog.unconfirmed")
              : $t("components.app.import_dialog.refused")
          }}
        </p>
        <p v-if="earlierFailure.detail" class="mt-1 break-words">{{ earlierFailure.detail }}</p>
      </div>

      <form class="flex flex-col gap-4" @submit.prevent="submitCsvFile">
        <Input
          ref="importRef"
          type="file"
          accept=".csv,.tsv"
          :aria-label="$t('components.app.import_dialog.file_label')"
          @change="setFile"
        />

        <DialogFooter>
          <Button type="submit" :disabled="!importCsv || importLoading"> {{ $t("global.submit") }} </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>

<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { DialogID } from "@/components/ui/dialog-provider/utils";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { toast } from "@/components/ui/sonner";
  import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
  } from "@/components/ui/dialog";
  import { Button } from "@/components/ui/button";
  import { Input } from "@/components/ui/input";
  const { t } = useI18n();
  // The dialog is opened through the dialog provider (tools page), not a
  // v-model, so its state is reset when the provider opens it.
  const { registerOpenDialogCallback, closeDialog } = useDialog();

  const api = useUserApi();

  const importCsv = ref<File | undefined>(undefined);
  const importLoading = ref(false);
  const importRef = ref<HTMLInputElement>();
  const importError = ref(false);
  const importErrorDetail = ref("");
  // No answer the client can rely on (network error or server error): the
  // import may have written rows, so don't say it didn't.
  const importUnconfirmed = ref(false);
  const earlierFailure = ref<{ file: string; unconfirmed: boolean; detail: string } | null>(null);
  // Changes when the dialog opens or another file is chosen. A response for an
  // earlier attempt then only reports its outcome as a toast and leaves the
  // dialog (its file, its message, open or closed) alone.
  let attempt = 0;

  /** Fresh state for each opening: no file, no refusal from an earlier try. */
  function resetForm() {
    attempt++;
    importCsv.value = undefined;
    importError.value = false;
    importErrorDetail.value = "";
    importUnconfirmed.value = false;
    importLoading.value = false;
  }

  onMounted(() => {
    const cleanup = registerOpenDialogCallback(DialogID.Import, resetForm);
    onUnmounted(cleanup);
  });

  function setFile(e: Event) {
    const result = e.target as HTMLInputElement;
    if (!result.files || result.files.length === 0) {
      return;
    }

    attempt++;
    importCsv.value = result.files[0];
    importError.value = false;
    importErrorDetail.value = "";
    importUnconfirmed.value = false;
    importLoading.value = false;
  }

  /** The server's reason, e.g. {"error":"Validation Error","fields":{"HB.external_code":"…"}}. */
  function errorDetail(body: unknown): string {
    const b = body as { error?: unknown; fields?: unknown } | null;
    if (b && b.fields && typeof b.fields === "object") {
      const msgs = Object.values(b.fields as Record<string, unknown>).filter(m => typeof m === "string");
      if (msgs.length > 0) return msgs.join(" ");
    }
    return b && typeof b.error === "string" ? b.error : "";
  }

  async function submitCsvFile() {
    if (!importCsv.value) {
      toast.error(t("components.app.import_dialog.toast.please_select_file"));
      return;
    }

    const myAttempt = ++attempt;
    const fileName = importCsv.value.name;
    // A new import replaces the report of an earlier one.
    earlierFailure.value = null;
    importLoading.value = true;
    importError.value = false;
    importErrorDetail.value = "";

    let failed = false;
    let unconfirmed = false;
    let detail = "";
    try {
      const res = await api.items.import(importCsv.value);
      failed = res.error;
      if (failed) {
        detail = errorDetail(res.data);
        // A server error doesn't say whether rows were written (its reason,
        // shown below, may say more); only a refusal (4xx) means nothing was.
        unconfirmed = res.status >= 500;
      }
    } catch (err) {
      console.error("CSV import failed", err);
      failed = true;
      unconfirmed = true;
    }

    if (myAttempt !== attempt) {
      // The dialog was reopened or another file chosen meanwhile: report the
      // outcome, with what the server said about a failure (rows may have been
      // imported), without changing the current file's state.
      if (failed) {
        earlierFailure.value = { file: fileName, unconfirmed, detail };
        toast.error(t("components.app.import_dialog.earlier_failed", { file: fileName }), {
          description: [
            unconfirmed ? t("components.app.import_dialog.unconfirmed") : t("components.app.import_dialog.refused"),
            detail,
          ]
            .filter(Boolean)
            .join(" "),
          duration: 15000,
        });
      } else {
        toast.success(t("components.app.import_dialog.toast.import_success"));
      }
      return;
    }

    if (failed) {
      // Keep the dialog and the chosen file: the sheet was refused (nothing is
      // announced as imported) and can be fixed and sent again.
      importLoading.value = false;
      importError.value = true;
      importErrorDetail.value = detail;
      importUnconfirmed.value = unconfirmed;
      toast.error(t("components.app.import_dialog.toast.import_failed"));
      return;
    }

    // Reset
    closeDialog(DialogID.Import);
    importLoading.value = false;
    importCsv.value = undefined;

    if (importRef.value) {
      importRef.value.value = "";
    }

    toast.success(t("components.app.import_dialog.toast.import_success"));
  }
</script>
