<template>
  <div
    class="relative h-[var(--safe-screen-height)] w-full overflow-hidden bg-black"
    @pointerup="feedback.unlockAudio()"
    @touchend="feedback.unlockAudio()"
    @click="feedback.unlockAudio()"
  >
    <video ref="videoEl" class="size-full object-cover" autoplay muted playsinline poster="data:image/gif,AAAA" />

    <BoxFinderFlashOverlay :kind="feedback.flash.value" />

    <div class="pointer-events-none absolute inset-0 z-20 flex flex-col">
      <header class="pointer-events-auto flex flex-col gap-2 bg-background/80 p-3 backdrop-blur-sm">
        <div class="flex items-center gap-2">
          <Button variant="ghost" size="icon" :aria-label="t('box_finder.back')" @click="goBack">
            <MdiArrowLeft class="size-5" />
          </Button>
          <h1 class="grow text-sm font-semibold text-foreground">{{ t("box_finder.title") }}</h1>
          <Button variant="ghost" size="icon" :aria-label="t('box_finder.settings.title')" @click="toggle('settings')">
            <MdiCog class="size-5" />
          </Button>
        </div>
        <div class="flex items-center gap-2">
          <p v-if="targetRef" class="min-w-0 grow truncate text-sm text-foreground" data-testid="box-finder-target">
            {{ t("box_finder.target.seeking", { target: targetLabel }) }}
          </p>
          <div v-else class="grow" />
          <Button variant="outline" size="sm" @click="toggle('picker')">
            {{ targetRef ? t("box_finder.target.change") : t("box_finder.target.choose") }}
          </Button>
        </div>
        <div v-if="options.length > 1" class="flex gap-2 overflow-x-auto">
          <Button
            v-for="(option, i) in options"
            :key="i"
            :variant="i === picked ? 'default' : 'outline'"
            :aria-pressed="i === picked"
            size="sm"
            class="shrink-0"
            @click="pick(i)"
          >
            {{ label(option) }}
          </Button>
        </div>
      </header>

      <div class="grow" />

      <footer class="pointer-events-auto flex flex-col items-center gap-2 bg-background/80 p-3 backdrop-blur-sm">
        <div v-if="camera.error.value" class="flex flex-col items-center gap-2 text-center" role="alert">
          <p class="text-sm text-foreground">{{ t(camera.error.value) }}</p>
          <Button variant="outline" size="sm" @click="camera.start()">{{ t("box_finder.retry") }}</Button>
        </div>
        <div v-if="failed" class="flex flex-col items-center gap-2 text-center" role="alert">
          <p class="text-sm text-foreground">
            {{ t(resolved ? "box_finder.status.lookup_failed" : "box_finder.status.lookup_failed_no_target") }}
          </p>
          <Button variant="outline" size="sm" @click="apply">{{ t("box_finder.retry") }}</Button>
        </div>
        <p class="text-center text-sm text-foreground" aria-live="polite" data-testid="box-finder-status">
          {{ status }}
        </p>
        <div class="flex flex-wrap items-center justify-center gap-2">
          <Button v-if="resolved && matched" size="sm" @click="toggle('match')">
            {{ t("box_finder.match.show") }}
          </Button>
          <Button v-if="camera.canSwitch.value" variant="outline" size="sm" @click="camera.switchCamera()">
            <MdiCameraFlip class="mr-1.5 size-4" />
            {{ t("box_finder.switch_camera") }}
          </Button>
          <Button
            v-if="feedback.prefs.value.sound && !feedback.audioReady.value"
            variant="secondary"
            size="sm"
            @click="feedback.unlockAudio()"
          >
            <MdiVolumeHigh class="mr-1.5 size-4" />
            {{ t("box_finder.enable_sound") }}
          </Button>
        </div>
      </footer>
    </div>

    <section
      v-if="panel"
      class="absolute inset-x-0 bottom-0 z-40 flex max-h-[70dvh] flex-col gap-3 rounded-t-xl border-t bg-background p-4 text-foreground shadow-lg"
      :aria-label="panelTitle"
      @keydown.esc="panel = null"
    >
      <div class="flex items-center gap-2">
        <h2 class="min-w-0 grow truncate text-base font-semibold">{{ panelTitle }}</h2>
        <Button variant="ghost" size="icon" :aria-label="t('box_finder.close')" @click="panel = null">
          <MdiClose class="size-5" />
        </Button>
      </div>
      <BoxFinderTargetPicker v-if="panel === 'picker'" @select="select" />
      <BoxFinderSettingsPanel
        v-else-if="panel === 'settings'"
        v-model:prefs="feedback.prefs.value"
        class="overflow-y-auto"
        :can-vibrate="feedback.canVibrate"
        :has-torch="camera.hasTorch.value"
        @test="feedback.test"
      />
      <BoxFinderMatchPanel v-else-if="resolved" :containers="resolved.containers" :contents="resolved.contents" />
    </section>
  </div>
</template>

<script setup lang="ts">
  import { computed, onMounted, ref, shallowRef, watch } from "vue";
  import { useI18n } from "vue-i18n";
  import { useEventListener } from "@vueuse/core";
  import { Button } from "@/components/ui/button";
  import BoxFinderFlashOverlay from "@/components/BoxFinder/FlashOverlay.vue";
  import BoxFinderMatchPanel from "@/components/BoxFinder/MatchPanel.vue";
  import BoxFinderSettingsPanel from "@/components/BoxFinder/SettingsPanel.vue";
  import BoxFinderTargetPicker from "@/components/BoxFinder/TargetPicker.vue";
  import { useBoxCamera } from "@/composables/use-box-camera";
  import { useBoxFeedback } from "@/composables/use-box-feedback";
  import { useBoxSettings } from "@/composables/use-box-settings";
  import { originOptions, resolveTarget, targetFromRef } from "~~/lib/box-finder/resolve";
  import type { ResolvedTarget, TargetRef } from "~~/lib/box-finder/resolve";
  import { SightingTracker } from "~~/lib/box-finder/sightings";
  import { matchesTarget } from "~~/lib/box-finder/target";
  import MdiArrowLeft from "~icons/mdi/arrow-left";
  import MdiCameraFlip from "~icons/mdi/camera-flip";
  import MdiClose from "~icons/mdi/close";
  import MdiCog from "~icons/mdi/cog";
  import MdiVolumeHigh from "~icons/mdi/volume-high";

  definePageMeta({
    middleware: ["auth"],
    layout: "empty",
  });

  const { t } = useI18n();
  const route = useRoute();
  const router = useRouter();
  const api = useUserApi();
  const { rules, mode } = useBoxSettings();

  useHead({ title: computed(() => `HomeBox | ${t("box_finder.title")}`) });

  const videoEl = ref<HTMLVideoElement>();
  const panel = ref<"picker" | "settings" | "match" | null>(null);
  const targetRef = shallowRef<TargetRef | null>(null);
  const options = shallowRef<TargetRef[]>([]);
  const picked = ref(0);
  /** Null while the target is being looked up, so no label is judged early. */
  const resolved = shallowRef<ResolvedTarget | null>(null);
  const failed = ref(false);
  const matched = ref(false);
  const checked = ref(0);
  const tracker = new SightingTracker();
  let generation = 0;

  function onCodes(values: string[]) {
    const target = resolved.value?.target;
    if (!target) return;

    const context = { rules: rules.value, mode: mode.value };
    const event = tracker.observe(
      values.map(value => ({ value, isMatch: matchesTarget(value, target, context) })),
      Date.now()
    );
    checked.value = tracker.checkedCount;

    if (event === "match") {
      matched.value = true;
      // Do not pull the settings or the picker out from under the user.
      if (!panel.value) panel.value = "match";
      feedback.match();
    } else if (event === "other") {
      feedback.other();
    }
  }

  const camera = useBoxCamera(videoEl, onCodes, () => feedback.cancel());
  const feedback = useBoxFeedback(camera.setTorch, camera.hasTorch);

  function param(name: string): string {
    const value = route.query[name];
    return (Array.isArray(value) ? value[0] : value)?.trim() ?? "";
  }

  /** The refs a URL asks for, most likely first. */
  async function refsFromQuery(): Promise<TargetRef[]> {
    const item = param("item");
    if (item) {
      const [entity, children] = await Promise.all([api.items.get(item), api.items.getAll({ parentItemIds: [item] })]);
      if (entity.error || children.error) throw new Error("item lookup failed");
      return originOptions(entity.data, children.data.items.length > 0);
    }
    if (param("location")) return [{ type: "entity", id: param("location") }];
    if (param("asset")) return [{ type: "asset", assetId: param("asset") }];
    if (param("code")) return [{ type: "code", code: param("code") }];
    return [];
  }

  /** Reads the target from the URL, which keeps it across a visit to an item. */
  async function apply() {
    const mine = ++generation;
    tracker.reset();
    feedback.cancel();
    resolved.value = null;
    targetRef.value = null;
    options.value = [];
    failed.value = false;
    matched.value = false;
    checked.value = 0;
    panel.value = null;

    let ref: TargetRef | undefined;
    try {
      const refs = await refsFromQuery();
      if (mine !== generation) return;
      picked.value = Math.min(Math.max(Number(param("pick")) || 0, 0), Math.max(refs.length - 1, 0));
      options.value = refs;
      ref = refs[picked.value];
      if (!ref) {
        panel.value = "picker";
        return;
      }
      targetRef.value = ref;
      const result = await resolveTarget(api, ref, { rules: rules.value, mode: mode.value });
      if (mine === generation) resolved.value = result;
    } catch (e) {
      if (mine !== generation) return;
      console.error("[box-finder] lookup failed", e);
      failed.value = true;
      // The labels can still be matched by what is known without the server.
      if (ref) {
        resolved.value = { target: targetFromRef(ref), containers: [], contents: [], notFound: false };
      }
    }
  }

  // Recorded labels are ruled out using these settings, so a change in another
  // tab needs the target read again.
  watch(() => JSON.stringify([route.query, rules.value, mode.value]), apply);

  function label(ref: TargetRef): string {
    if (ref.type === "code") return t("box_finder.target.box_code", { code: ref.code });
    if (ref.type === "asset") return t("box_finder.target.asset", { id: ref.assetId });
    const container = resolved.value?.containers.find(c => c.id === ref.id);
    return ref.name ?? container?.name ?? "…";
  }

  const targetLabel = computed(() => (targetRef.value ? label(targetRef.value) : ""));

  const status = computed(() => {
    if (camera.isStarting.value) return t("box_finder.status.starting");
    if (!camera.isScanning.value) return "";
    // Nothing is being matched, and the error above says why.
    if (failed.value && !resolved.value) return "";
    if (!targetRef.value) return param("item") ? t("box_finder.status.looking_up") : t("box_finder.status.no_target");
    if (!resolved.value) return t("box_finder.status.looking_up");
    if (matched.value) return t("box_finder.status.found", { target: targetLabel.value });
    if (resolved.value.notFound) return t("box_finder.status.not_in_inventory");
    return t("box_finder.status.scanning", { count: checked.value });
  });

  const panelTitle = computed(() => {
    if (panel.value === "picker") return t("box_finder.picker.title");
    if (panel.value === "settings") return t("box_finder.settings.title");
    return t("box_finder.match.title", { target: targetLabel.value });
  });

  function toggle(name: "picker" | "settings" | "match") {
    panel.value = panel.value === name ? null : name;
  }

  function select(query: Record<string, string>) {
    panel.value = null;
    void router.replace({ query });
  }

  function pick(index: number) {
    void router.replace({ query: { item: param("item"), pick: String(index) } });
  }

  function goBack() {
    if (window.history.state?.back) router.back();
    else void navigateTo("/home");
  }

  useEventListener(window, "keydown", () => feedback.unlockAudio());

  onMounted(() => {
    feedback.unlockAudio();
    void camera.start();
    void apply();
  });
</script>
