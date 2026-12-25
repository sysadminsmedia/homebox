<script setup lang="ts">
  import { useI18n } from "vue-i18n";
  import { toast } from "@/components/ui/sonner";
  import { Input } from "~/components/ui/input";
  import type { EntitySummary, EntityTypeSummary, TagSummary } from "~~/lib/api/types/data-contracts";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import MdiLoading from "~icons/mdi/loading";
  import MdiMagnify from "~icons/mdi/magnify";
  import MdiBarcodeScan from "~icons/mdi/barcode-scan";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { DialogID } from "~/components/ui/dialog-provider/utils";
  import MdiDelete from "~icons/mdi/delete";
  import { Button } from "@/components/ui/button";
  import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
  import { Label } from "@/components/ui/label";
  import { Switch } from "@/components/ui/switch";
  import { Separator } from "@/components/ui/separator";
  import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
  import BaseContainer from "@/components/Base/Container.vue";
  import SearchFilter from "~/components/Search/Filter.vue";
  import ItemViewSelectable from "~/components/Item/View/Selectable.vue";
  import type { LocationQueryRaw } from "vue-router";
  import AlphabetJumpRail from "@/components/global/AlphabetJumpRail.vue";
  import SearchActiveFilters from "~/components/Search/ActiveFilters.vue";
  import { pagePosition, scrollBelowHeader, serverJumpOffset } from "~/lib/alphabet";
  import { showAlphabetRail } from "~/lib/list-settings";
  import { filterChips, insuredParam, parseFieldParams, type FilterChip } from "~/lib/search-filters";
  import type { ItemsQuery } from "~~/lib/api/classes/items";

  const { t } = useI18n();
  const { openDialog } = useDialog();

  definePageMeta({
    middleware: ["auth"],
  });

  useHead({
    title: "HomeBox | " + t("global.items"),
  });

  const searchLocked = ref(false);
  const queryParamsInitialized = ref(false);
  const initialSearch = ref(true);

  const api = useUserApi();
  const loading = useMinLoader(500);
  const items = ref<EntitySummary[]>([]);
  const imageSearchEnabled = ref(false);
  const queryImage = ref<File | null>(null);
  const imagePreview = ref("");
  type Point = { x: number; y: number };
  type ROI = { x: number; y: number; width: number; height: number };
  const queryROI = ref<ROI | null>(null);
  const dragStart = ref<Point | null>(null);
  const dragEnd = ref<Point | null>(null);
  function roiBetween(a: Point, b: Point): ROI {
    return {
      x: Math.min(a.x, b.x),
      y: Math.min(a.y, b.y),
      width: Math.abs(a.x - b.x),
      height: Math.abs(a.y - b.y),
    };
  }
  const displayedROI = computed(() =>
    dragStart.value && dragEnd.value ? roiBetween(dragStart.value, dragEnd.value) : queryROI.value
  );
  function relativePoint(event: PointerEvent): Point {
    const rect = (event.currentTarget as HTMLImageElement).getBoundingClientRect();
    return {
      x: Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width)),
      y: Math.min(1, Math.max(0, (event.clientY - rect.top) / rect.height)),
    };
  }
  function startCrop(event: PointerEvent) {
    (event.currentTarget as HTMLImageElement).setPointerCapture(event.pointerId);
    dragStart.value = relativePoint(event);
    dragEnd.value = dragStart.value;
  }
  function moveCrop(event: PointerEvent) {
    if (dragStart.value) dragEnd.value = relativePoint(event);
  }
  function finishCrop(event: PointerEvent) {
    if (!dragStart.value) return;
    const roi = roiBetween(dragStart.value, relativePoint(event));
    dragStart.value = dragEnd.value = null;
    if (roi.width < 0.05 || roi.height < 0.05) return;
    queryROI.value = roi;
    page.value = 1;
    void search();
  }
  function clearCrop() {
    queryROI.value = null;
    page.value = 1;
    void search();
  }
  function revokePreview() {
    if (imagePreview.value) URL.revokeObjectURL(imagePreview.value);
    imagePreview.value = "";
  }
  onUnmounted(revokePreview);
  onMounted(async () => {
    const { data } = await api.items.imageSearchCapability();
    imageSearchEnabled.value = data?.enabled === true;
  });
  function chooseImage(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    if (!file) return;
    if (file.size > 8 * 1024 * 1024) {
      toast.error("Choose an image smaller than 8 MiB");
      input.value = "";
      return;
    }
    revokePreview();
    imagePreview.value = URL.createObjectURL(file);
    queryROI.value = null;
    queryImage.value = file;
    page.value = 1;
    void search();
    input.value = "";
  }
  function clearImage() {
    queryImage.value = null;
    queryROI.value = null;
    revokePreview();
    page.value = 1;
    void search();
  }
  const total = ref(0);

  // Using useRouteQuery directly has two downsides
  // 1. It persists the default value in the query string
  // 2. The ref returned by useRouteQuery updates asynchronously after calling the setter.
  //    This can cause unintuitive behaviors.
  // -> We copy query parameters into separate refs on page load and update the query explicitly via `router.push`.
  type QueryParamValue = string | string[] | number | boolean;
  type QueryRef = Ref<boolean | string | string[] | number, boolean | string | string[] | number>;
  const queryParamDefaultValues: Record<string, QueryParamValue> = {};
  function useOptionalRouteQuery(key: string, defaultValue: string): Ref<string>;
  function useOptionalRouteQuery(key: string, defaultValue: string[]): Ref<string[]>;
  function useOptionalRouteQuery(key: string, defaultValue: number): Ref<number>;
  function useOptionalRouteQuery(key: string, defaultValue: boolean): Ref<boolean>;
  function useOptionalRouteQuery(key: string, defaultValue: QueryParamValue): QueryRef {
    queryParamDefaultValues[key] = defaultValue;
    if (typeof defaultValue === "string") {
      const val = useRouteQuery(key, defaultValue);
      return ref(val.value);
    }
    if (Array.isArray(defaultValue)) {
      const val = useRouteQuery(key, defaultValue);
      return ref(val.value);
    }
    if (typeof defaultValue === "number") {
      const val = useRouteQuery(key, defaultValue);
      return ref(val.value);
    }
    if (typeof defaultValue === "boolean") {
      const val = useRouteQuery(key, defaultValue);
      return ref(val.value);
    }

    throw Error(`Invalid query value type ${typeof defaultValue}`);
  }

  const page1 = useOptionalRouteQuery("page", 1);

  const page = computed({
    get: () => page1.value,
    set: value => {
      page1.value = value;
    },
  });

  const query = useOptionalRouteQuery("q", "");
  const includeArchived = useOptionalRouteQuery("archived", false);
  const fieldSelector = useOptionalRouteQuery("fieldSelector", false);
  const negateTags = useOptionalRouteQuery("negateTags", false);
  const matchAllTags = useOptionalRouteQuery("matchAllTags", false);
  const insured = useOptionalRouteQuery("insured", "all");
  const onlyWithoutPhoto = useOptionalRouteQuery("onlyWithoutPhoto", false);
  const onlyWithPhoto = useOptionalRouteQuery("onlyWithPhoto", false);
  const orderBy = useOptionalRouteQuery("orderBy", "relevance");
  const orderDirection = useOptionalRouteQuery("orderDirection", "asc");
  const qLoc = useOptionalRouteQuery("loc", []);
  const qTag = useOptionalRouteQuery("tag", []);
  const qEntityType = useOptionalRouteQuery("entityTypeIds", []);

  const preferences = useViewPreferences();
  const pageSize = computed(() => preferences.value.itemsPerTablePage);

  const route = useRoute();
  const router = useRouter();

  // Settles once the filters named in the URL are in place. Changes made through
  // chips or a reset wait for it, so restoring them cannot undo the change.
  let finishRestoring = () => {};
  const restored = new Promise<void>(resolve => (finishRestoring = resolve));
  // Set when they could not be. A search would then drop them from the URL, so
  // none runs until the user clears or resets the filters.
  let restoreFailed = false;

  async function restoreFilters() {
    await Promise.allSettled([
      locationsStore.ensureLocationsFetched(),
      tagStore.ensureAllTagsFetched(),
      entityTypeStore.ensureFetched(),
    ]);
    // A store that failed to load only matters if the URL filters by it. An
    // absent parameter reads as [undefined].
    const lost = (ids: string[], loaded: unknown) => loaded === null && ids.some(Boolean);
    if (
      lost(qLoc.value, locationsStore.Locations) ||
      lost(qTag.value, tagStore.allTags) ||
      lost(qEntityType.value, entityTypeStore.types)
    ) {
      throw new Error("filters could not be restored");
    }
    if (qLoc) {
      selectedLocations.value = locations.value.filter(l => qLoc.value.includes(l.id));
    }

    if (qTag) {
      selectedTags.value = tags.value.filter(l => qTag.value.includes(l.id));
    }

    if (qEntityType) {
      selectedEntityTypes.value = entityTypes.value.filter(t => qEntityType.value.includes(t.id));
    }

    queryParamsInitialized.value = true;

    if (route.query.fields) {
      fieldTuples.value = parseFieldParams(route.query.fields);

      for (const t of fieldTuples.value) {
        if (t[0] && t[1]) {
          await fetchValues(t[0]);
        }
      }
      // Let the field watcher run while searching is still locked.
      await nextTick();
    }
  }

  onMounted(async () => {
    loading.value = true;
    searchLocked.value = true;
    try {
      await restoreFilters();
    } catch {
      restoreFailed = true;
      loading.value = false;
      toast.error(t("items.toast.failed_search_items"));
      return;
    } finally {
      searchLocked.value = false;
      finishRestoring();
    }

    await search();
    window.scroll({
      top: 0,
      left: 0,
      behavior: "smooth",
    });
  });

  const locationsStore = useLocationStore();

  const locationFlatTree = useFlatLocations();

  const locations = computed(() => locationsStore.allLocations);

  const tagStore = useTagStore();
  const tags = computed(() => tagStore.tags);

  const entityTypeStore = useEntityTypeStore();
  const entityTypes = computed(() => entityTypeStore.allTypes);

  const selectedLocations = ref<EntitySummary[]>([]);
  const selectedTags = ref<TagSummary[]>([]);
  const selectedEntityTypes = ref<EntityTypeSummary[]>([]);

  const locIDs = computed(() => selectedLocations.value.map(l => l.id));
  const tagIDs = computed(() => selectedTags.value.map(l => l.id));
  const entityTypeIDs = computed(() => selectedEntityTypes.value.map(t => t.id));
  const effectiveEntityTypeIDs = computed(() => {
    if (entityTypeIDs.value.length > 0) {
      return entityTypeIDs.value;
    }

    return entityTypes.value.map(t => t.id);
  });

  function parseAssetIDString(d: string) {
    d = d.replace(/"/g, "").replace(/-/g, "");

    const aidInt = parseInt(d);
    if (isNaN(aidInt)) {
      return [-1, false];
    }

    return [aidInt, true];
  }

  const byAssetId = computed(() => query.value?.startsWith("#") || false);
  const parsedAssetId = computed(() => {
    if (!byAssetId.value) {
      return "";
    } else {
      const [aid, valid] = parseAssetIDString(query.value.replace("#", ""));
      if (!valid) {
        return t("items.invalid_asset_id");
      } else {
        return aid;
      }
    }
  });

  const fieldTuples = ref<[string, string][]>([]);
  const fieldValuesCache = ref<Record<string, string[]>>({});

  const { data: allFields } = useAsyncData(async () => {
    const { data, error } = await api.items.fields.getAll();

    if (error) {
      return [];
    }

    return data;
  });

  watch(includeArchived, (newV, oldV) => {
    if (newV !== oldV) {
      search();
    }
  });

  watch(fieldSelector, (newV, oldV) => {
    if (newV === false && oldV === true) {
      fieldTuples.value = [];
    }
  });

  watch(negateTags, (newV, oldV) => {
    if (newV !== oldV) {
      search();
    }
  });

  watch(matchAllTags, (newV, oldV) => {
    if (newV !== oldV) {
      search();
    }
  });

  watch(onlyWithoutPhoto, (newV, oldV) => {
    if (newV && onlyWithPhoto.value) {
      // this triggers the watch on onlyWithPhoto
      onlyWithPhoto.value = false;
    } else if (newV !== oldV) {
      search();
    }
  });

  watch(onlyWithPhoto, (newV, oldV) => {
    if (newV && onlyWithoutPhoto.value) {
      // this triggers the watch on onlyWithoutPhoto
      onlyWithoutPhoto.value = false;
    } else if (newV !== oldV) {
      search();
    }
  });

  watch(orderBy, (newV, oldV) => {
    if (newV !== oldV) {
      search();
    }
  });

  watch(orderDirection, (newV, oldV) => {
    if (newV !== oldV) {
      search();
    }
  });

  // The chips list the complete field filters, so the results have to follow them.
  watch(
    () => JSON.stringify(completeFields()),
    () => {
      if (searchLocked.value) return;
      page.value = 1;
      search();
    }
  );

  watch(insured, (newV, oldV) => {
    if (newV !== oldV) {
      page.value = 1;
      search();
    }
  });

  watch(
    () => useRoute().query.q,
    (newV, oldV) => {
      if (newV !== oldV) {
        query.value = (newV as string) || "";
      }
    }
  );

  async function fetchValues(field: string): Promise<string[]> {
    if (fieldValuesCache.value[field]) {
      return fieldValuesCache.value[field];
    }

    // A dropped connection rejects rather than returning an error.
    const { data, error } = await api.items.fields.getAllValues(field).catch(() => ({ data: null, error: true }));

    if (error || !data) {
      return [];
    }

    fieldValuesCache.value[field] = data;

    return data;
  }

  /** The value chosen for the row's previous field does not apply to the new one. */
  function chooseField(index: number) {
    const tuple = fieldTuples.value[index]!;
    tuple[1] = "";
    void fetchValues(tuple[0]);
  }

  function completeFields() {
    return fieldTuples.value.filter(t => t[0] && t[1]).map(t => `${t[0]}=${t[1]}`);
  }

  function searchOptions(forPage = page.value): ItemsQuery {
    return {
      q: query.value || "",
      parentIds: locIDs.value,
      entityTypeIds: effectiveEntityTypeIDs.value,
      tags: tagIDs.value,
      negateTags: negateTags.value,
      matchAllTags: matchAllTags.value,
      onlyWithoutPhoto: onlyWithoutPhoto.value,
      onlyWithPhoto: onlyWithPhoto.value,
      includeArchived: includeArchived.value,
      page: forPage,
      pageSize: pageSize.value,
      orderBy: orderBy.value,
      orderDirection: orderDirection.value,
      fields: completeFields(),
      // Added only when set: the URL builder would send "undefined" otherwise.
      ...(insuredParam(insured.value) !== undefined && { insured: insuredParam(insured.value) }),
    };
  }

  let fetchListedQuery: (() => ReturnType<typeof api.items.getAll>) | null = null;

  async function fetchAllMatching() {
    if (!fetchListedQuery) return null;

    // A dropped connection rejects rather than returning an error.
    const result = await fetchListedQuery().catch(() => null);
    if (!result || result.error) {
      toast.error(t("items.toast.failed_search_items"));
      return null;
    }
    return result.data.items;
  }

  // Only the latest search may write its results; an older, slower one is dropped.
  let searchSequence = 0;
  // The options of the latest search started.
  let requestedKey = "";

  /** `keepOnError` leaves the shown results alone, for pull-to-refresh; returns false on failure. */
  async function search({ keepOnError = false } = {}) {
    if (searchLocked.value) {
      return true;
    }
    if (restoreFailed) {
      // a pull reports its own failure
      if (!keepOnError) {
        toast.error(t("items.toast.failed_search_items"));
      }
      return false;
    }

    const sequence = ++searchSequence;
    loading.value = true;

    const options = searchOptions();
    const key = JSON.stringify(options);
    // a pull can run ahead of the typing delay, with a query not yet in the address
    const changed = key !== requestedKey;
    requestedKey = key;

    const push_query: Record<string, string | string[] | number | boolean | undefined> = {
      archived: includeArchived.value,
      fieldSelector: fieldSelector.value,
      negateTags: negateTags.value,
      matchAllTags: matchAllTags.value,
      onlyWithoutPhoto: onlyWithoutPhoto.value,
      onlyWithPhoto: onlyWithPhoto.value,
      insured: insured.value,
      orderBy: orderBy.value,
      orderDirection: orderDirection.value,
      page: page.value,
      q: query.value,
      loc: locIDs.value,
      tag: tagIDs.value,
      entityTypeIds: entityTypeIDs.value,
      fields: completeFields(),
    };

    for (const key in push_query) {
      const val = push_query[key];
      const defaultVal = queryParamDefaultValues[key];
      if (
        (Array.isArray(val) &&
          Array.isArray(defaultVal) &&
          val.length == defaultVal.length &&
          val.every(v => (defaultVal as string[]).includes(v))) ||
        val === queryParamDefaultValues[key]
      ) {
        push_query[key] = undefined;
      }

      // Empirically seen to be unnecessary but according to router.push types,
      // booleans are not supported. This might be more stable.
      if (typeof push_query[key] === "boolean") {
        push_query[key] = String(val);
      }
    }

    // a pull-to-refresh that only repeats the current search does not navigate
    if (!keepOnError || changed) {
      await router.push({ query: push_query as LocationQueryRaw });
    }
    if (sequence !== searchSequence) {
      return true;
    }

    const image = queryImage.value;
    const roi = queryROI.value
      ? [queryROI.value.x, queryROI.value.y, queryROI.value.width, queryROI.value.height].join(",")
      : undefined;
    // Without page and pageSize the server returns every match.
    const fetchResults = (options: ItemsQuery) =>
      image ? api.items.searchImage(image, { ...options, q: undefined }, roi) : api.items.getAll(options);
    // A dropped connection rejects rather than returning an error.
    const { data, error } = await fetchResults(options).catch(() => ({ data: null, error: true }));

    const { page: _page, pageSize: _pageSize, ...allOptions } = options;

    // a newer search owns the results and the spinner now
    if (sequence !== searchSequence) {
      return true;
    }
    if (keepOnError && (error || !data)) {
      // Let the same search be tried again.
      requestedKey = "";
      loading.value = false;
      return false;
    }

    function resetItems() {
      page.value = Math.max(1, page.value - 1);
      loading.value = false;
      total.value = 0;
      items.value = [];
      if (pendingJump?.key === key) pendingJump = null;
    }

    if (error || !data) {
      // Let the same search be tried again.
      requestedKey = "";
      resetItems();
      toast.error(t("items.toast.failed_search_items"));
      return false;
    }

    if (!data.items || data.items.length === 0) {
      resetItems();
      return true;
    }

    total.value = data.total;
    items.value = data.items;
    // Bound to the query that produced the listed results, not to what is in the form now.
    fetchListedQuery = () => fetchResults(allOptions);

    loading.value = false;
    initialSearch.value = false;
    if (pendingJump?.key === key) {
      const { index } = pendingJump;
      pendingJump = null;
      await scrollToResult(index);
    }
    return true;
  }

  // a pull can outlast the visit; its search must not write over the next page's address
  let left = false;
  onBeforeRouteLeave(() => {
    left = true;
  });

  onPageRefresh(async () => {
    // an unfiltered search lists the type ids, so types added elsewhere have to be in first
    await entityTypeStore.refresh();
    if (left) {
      return;
    }
    if (!(await search({ keepOnError: true }))) {
      throw new Error("search failed");
    }
  });

  // A-Z jump rail. The results are paged by the server, so a letter is found by
  // asking how many names sort before it.
  const results = ref<HTMLElement | null>(null);
  let jumpSequence = 0;
  let pendingJump: { key: string; index: number } | null = null;

  const showRail = computed(
    () =>
      !queryImage.value &&
      !byAssetId.value &&
      // Relevance without a search term is name order.
      (orderBy.value === "name" || (orderBy.value === "relevance" && !query.value)) &&
      showAlphabetRail(total.value, preferences.value.alphabetRailThreshold)
  );

  function cancelJump() {
    jumpSequence++;
    pendingJump = null;
  }
  // A count that returns after leaving must not push a search onto the next page.
  onUnmounted(cancelJump);

  // Everything that changes which results there are, or their order.
  const filterKey = computed(() => JSON.stringify(searchOptions(0)));
  watch([filterKey, queryImage, queryROI], cancelJump);

  async function scrollToResult(index: number) {
    // The results are hidden until the loading indicator's minimum time is up.
    const sequence = searchSequence;
    await until(loading).toBe(false);
    await nextTick();
    if (sequence !== searchSequence) return;
    const row = results.value?.querySelectorAll<HTMLElement>("[data-list-row]")[index];
    if (row) scrollBelowHeader(row);
  }

  async function jumpToLetter(letter: string) {
    cancelJump();
    const sequence = jumpSequence;
    const filters = filterKey.value;

    /** How many results match now, or sort before `nameBefore`. */
    async function count(nameBefore?: string) {
      const { data, error } = await api.items.getAll({
        ...searchOptions(1),
        pageSize: 1,
        ...(nameBefore !== undefined && { nameBefore }),
      });
      if (error) throw new Error("count failed");
      return data.total;
    }

    let offset: number;
    try {
      // Not the total on screen: that may belong to filters since changed.
      offset = await serverJumpOffset(letter, orderDirection.value === "desc" ? "desc" : "asc", await count(), count);
    } catch {
      if (sequence === jumpSequence) toast.error(t("items.toast.failed_search_items"));
      return;
    }

    if (sequence !== jumpSequence || filters !== filterKey.value) {
      return;
    }

    // Always reload, even for the page on screen: its rows may be out of date.
    const target = pagePosition(offset, pageSize.value);
    pendingJump = { key: JSON.stringify(searchOptions(target.page)), index: target.index };
    page.value = target.page;
    await search();
  }

  watchDebounced(
    [page, pageSize, query, selectedTags, selectedLocations, selectedEntityTypes],
    () => {
      // A change that was already searched for directly would only reload, and
      // so hide, the same results again.
      if (JSON.stringify(searchOptions()) !== requestedKey) {
        search();
      }
    },
    { debounce: 250, maxWait: 1000 }
  );
  async function submit() {
    cancelJump();

    // Reset Pagination
    page.value = 1;

    // Perform Search
    await search();
  }

  /** Changes several filters at once and searches from the first page. */
  async function applyFilterChange(change: () => void) {
    await restored;
    cancelJump();
    searchLocked.value = true;
    change();
    page.value = 1;
    // Let the filters' watchers run while searching is locked.
    await nextTick();
    searchLocked.value = false;
    await search();
  }

  function dropImage() {
    queryImage.value = null;
    queryROI.value = null;
    revokePreview();
  }

  function clearFilters() {
    dropImage();
    query.value = "";
    selectedLocations.value = [];
    selectedTags.value = [];
    selectedEntityTypes.value = [];
    fieldTuples.value = [];
    fieldSelector.value = false;
    includeArchived.value = false;
    insured.value = "all";
    onlyWithPhoto.value = false;
    onlyWithoutPhoto.value = false;
    negateTags.value = false;
    matchAllTags.value = false;
  }

  /** Drops every filter, which also gives up on any that could not be restored. */
  async function clearAll(then?: () => void) {
    await applyFilterChange(() => {
      restoreFailed = false;
      clearFilters();
      then?.();
    });
  }

  async function reset() {
    await clearAll(() => {
      orderBy.value = "relevance";
      orderDirection.value = "asc";
    });
  }

  const chips = computed(() =>
    filterChips({
      query: query.value,
      image: !!queryImage.value,
      locations: selectedLocations.value,
      tags: selectedTags.value,
      entityTypes: selectedEntityTypes.value,
      includeArchived: includeArchived.value,
      insured: insured.value,
      onlyWithPhoto: onlyWithPhoto.value,
      onlyWithoutPhoto: onlyWithoutPhoto.value,
      negateTags: negateTags.value,
      matchAllTags: matchAllTags.value,
      fields: fieldTuples.value,
    })
  );

  const toggleRefs = { includeArchived, onlyWithPhoto, onlyWithoutPhoto, negateTags, matchAllTags };

  async function removeFilter(chip: FilterChip) {
    await applyFilterChange(() => {
      switch (chip.type) {
        case "query":
          query.value = "";
          break;
        case "image":
          dropImage();
          break;
        // Replaced, not spliced: the search watches the arrays themselves.
        case "location":
          selectedLocations.value = selectedLocations.value.filter(l => l.id !== chip.id);
          break;
        case "tag":
          selectedTags.value = selectedTags.value.filter(t => t.id !== chip.id);
          break;
        case "entityType":
          selectedEntityTypes.value = selectedEntityTypes.value.filter(t => t.id !== chip.id);
          break;
        case "insured":
          insured.value = "all";
          break;
        case "toggle":
          toggleRefs[chip.toggle].value = false;
          break;
        case "field":
          fieldTuples.value.splice(chip.index, 1);
          break;
      }
    });
  }

  const pagination = proxyRefs({
    page,
    pageSize,
    totalSize: total,
    setPage: (newPage: number) => {
      cancelJump();
      page.value = newPage;
    },
    fetchAllMatching,
  });

  // saved search

  const savedSearchName = ref("");

  function saveCurrentSearch() {
    const name = savedSearchName.value.trim();
    if (!name) {
      toast.error(t("items.toast.saved_search_name_required")); // TODO: add this translation
      return;
    }

    preferences.value.savedSearches.push({
      name,
      query: JSON.stringify(route.query),
      id: crypto.randomUUID(),
    });

    savedSearchName.value = "";
    toast.success(t("items.toast.saved_search_saved")); // TODO: add this translation
  }

  function deleteSavedSearch(id: string) {
    const index = preferences.value.savedSearches.findIndex(s => s.id === id);
    if (index !== -1) {
      preferences.value.savedSearches.splice(index, 1);
      toast.success(t("items.toast.saved_search_deleted")); // TODO: add this translation
    }
  }

  async function applySavedSearch(id: string) {
    const savedSearch = preferences.value.savedSearches.find(s => s.id === id);

    const queryObj = JSON.parse(savedSearch!.query);

    await router.push({ query: queryObj });
    window.location.reload();
  }
</script>

<template>
  <BaseContainer :class="showRail ? 'pr-7 md:pr-4' : ''">
    <h1 class="sr-only">{{ $t("menu.search") }}</h1>
    <div v-if="locations && tags">
      <div class="flex flex-wrap items-end gap-4 md:flex-nowrap">
        <div class="w-full">
          <Input v-model:model-value="query" :placeholder="$t('global.search')" class="h-12" :disabled="!!queryImage" />
          <div v-if="imageSearchEnabled" class="flex items-center gap-2">
            <label class="cursor-pointer rounded border p-2">
              Similar image (experimental)
              <input class="sr-only" type="file" accept="image/png,image/jpeg,image/gif" @change="chooseImage" />
            </label>
            <Button v-if="queryImage" variant="outline" @click="clearImage">Clear image</Button>
          </div>
          <div v-if="queryImage" class="space-y-1">
            <div class="relative inline-block">
              <img
                :src="imagePreview"
                alt="Search image; drag to focus on an object"
                draggable="false"
                class="block max-h-48 max-w-full cursor-crosshair touch-none"
                @pointerdown="startCrop"
                @pointermove="moveCrop"
                @pointerup="finishCrop"
                @pointercancel="dragStart = dragEnd = null"
              />
              <div
                v-if="displayedROI"
                class="pointer-events-none absolute border-2 border-white bg-black/20"
                :style="{
                  left: displayedROI.x * 100 + '%',
                  top: displayedROI.y * 100 + '%',
                  width: displayedROI.width * 100 + '%',
                  height: displayedROI.height * 100 + '%',
                }"
              />
            </div>
            <div class="flex items-center gap-2 text-xs">
              <span>Drag over the object to focus search.</span>
              <Button v-if="queryROI" size="sm" variant="outline" @click="clearCrop">Whole photo</Button>
            </div>
          </div>
          <div v-if="byAssetId" class="pl-2 pt-2 text-sm">
            <p>{{ $t("items.query_id", { id: parsedAssetId }) }}</p>
          </div>
          <div v-if="byAssetId" class="pl-2 pt-2 text-sm">
            <p>{{ $t("items.query_id", { id: parsedAssetId }) }}</p>
          </div>
        </div>
        <Button class="mb-auto h-12 w-full md:w-auto" @click.prevent="submit">
          <MdiLoading v-if="loading" class="animate-spin" />
          <MdiMagnify v-else />
          {{ $t("global.search") }}
        </Button>
        <Button variant="outline" class="mb-auto h-12 w-full md:w-auto" @click="openDialog(DialogID.ProductFind)">
          <MdiBarcodeScan class="mr-2" />
          {{ $t("components.item.product_find.open") }}
        </Button>
      </div>

      <div class="flex w-full flex-wrap gap-2 py-2 md:flex-nowrap">
        <SearchFilter v-model="selectedLocations" :label="$t('global.locations')" :options="locationFlatTree" />
        <SearchFilter v-model="selectedTags" :label="$t('global.tags')" :options="tags" />
        <SearchFilter v-model="selectedEntityTypes" :label="$t('global.entity_types')" :options="entityTypes" />
        <Popover>
          <PopoverTrigger as-child>
            <Button size="sm" variant="outline"> {{ $t("items.options") }}</Button>
          </PopoverTrigger>
          <PopoverContent class="z-40 flex flex-col gap-2">
            <Label class="flex cursor-pointer items-center">
              <Switch v-model="includeArchived" class="ml-auto" />
              <div class="grow" />
              <span class="text-right">
                {{ $t("items.include_archive") }}
              </span>
            </Label>
            <Label class="flex cursor-pointer items-center">
              <Switch v-model="fieldSelector" class="ml-auto" />
              <div class="grow" />
              <span class="text-right"> {{ $t("items.field_selector") }} </span>
            </Label>
            <Label class="flex cursor-pointer items-center">
              <Switch v-model="negateTags" class="ml-auto" />
              <div class="grow" />
              <span class="text-right"> {{ $t("items.negate_tags") }} </span>
            </Label>
            <Label class="flex cursor-pointer items-center">
              <Switch v-model="matchAllTags" class="ml-auto" />
              <div class="grow" />
              <span class="text-right"> {{ $t("items.match_all_tags") }} </span>
            </Label>
            <Label class="flex cursor-pointer items-center">
              <Switch v-model="onlyWithoutPhoto" class="ml-auto" />
              <div class="grow" />
              <span class="text-right">
                {{ $t("items.only_without_photo") }}
              </span>
            </Label>
            <Label class="flex cursor-pointer items-center">
              <Switch v-model="onlyWithPhoto" class="ml-auto" />
              <div class="grow" />
              <span class="text-right">
                {{ $t("items.only_with_photo") }}
              </span>
            </Label>
            <Label class="flex flex-col gap-2">
              <span class="text-right"> {{ $t("items.insured_filter") }} </span>
              <Select v-model="insured">
                <SelectTrigger :aria-label="$t('items.insured_filter')">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all"> {{ $t("items.insured_all") }} </SelectItem>
                  <SelectItem value="yes"> {{ $t("items.filters.insured_only") }} </SelectItem>
                  <SelectItem value="no"> {{ $t("items.filters.uninsured_only") }} </SelectItem>
                </SelectContent>
              </Select>
            </Label>
            <Label class="flex cursor-pointer flex-col gap-2">
              <span class="text-right">
                <span class="text-right"> {{ $t("items.order_by") }} </span>
              </span>

              <Select v-model="orderBy">
                <SelectTrigger :aria-label="$t('items.order_by')">
                  <SelectValue :placeholder="$t('items.order_by')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="relevance">
                    {{ $t("items.relevance") }}
                  </SelectItem>
                  <SelectItem value="name"> {{ $t("items.name") }} </SelectItem>
                  <SelectItem value="createdAt">
                    {{ $t("items.created_at") }}
                  </SelectItem>
                  <SelectItem value="updatedAt">
                    {{ $t("items.updated_at") }}
                  </SelectItem>
                  <SelectItem value="assetId">
                    {{ $t("items.asset_id") }}
                  </SelectItem>
                  <SelectItem value="purchasePrice">
                    {{ $t("items.purchase_price") }}
                  </SelectItem>
                  <SelectItem value="estimatedMarketValue">
                    {{ $t("items.estimated_market_value") }}
                  </SelectItem>
                  <SelectItem value="location">
                    {{ $t("items.location") }}
                  </SelectItem>
                  <SelectItem value="quantity">
                    {{ $t("items.quantity") }}
                  </SelectItem>
                  <SelectItem value="insured">
                    {{ $t("items.insured") }}
                  </SelectItem>
                  <SelectItem value="archived">
                    {{ $t("items.archived") }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </Label>
            <Select v-model="orderDirection">
              <SelectTrigger :aria-label="$t('items.order_direction')">
                <SelectValue :placeholder="$t('items.order_direction')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="asc"> {{ $t("items.asc") }} </SelectItem>
                <SelectItem value="desc"> {{ $t("items.desc") }} </SelectItem>
              </SelectContent>
            </Select>

            <Separator />
            <Button @click="reset"> {{ $t("items.reset_search") }} </Button>
          </PopoverContent>
        </Popover>
        <div class="grow" />
        <Popover>
          <PopoverTrigger as-child>
            <Button size="sm" variant="outline"> {{ $t("items.saved_searches") }}</Button>
          </PopoverTrigger>
          <PopoverContent class="z-40 w-[325px]" align="end">
            <p class="text-base">{{ $t("items.saved_searches") }}</p>
            <div class="mt-2 flex flex-col gap-1">
              <div v-for="saved in preferences.savedSearches" :key="saved.id" class="flex items-center gap-1">
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-9 grow justify-start truncate"
                  @click="applySavedSearch(saved.id)"
                >
                  {{ saved.name }}
                </Button>
                <Button
                  variant="destructive"
                  size="icon"
                  :aria-label="$t('global.delete_named', { name: saved.name })"
                  @click="deleteSavedSearch(saved.id)"
                >
                  <MdiDelete />
                </Button>
              </div>
              <p v-if="preferences.savedSearches.length === 0" class="text-sm text-muted-foreground">
                {{ $t("items.no_saved_searches") }}
              </p>
            </div>
            <Separator class="my-2" />
            <div class="flex items-center gap-2">
              <Input
                v-model="savedSearchName"
                :placeholder="$t('items.saved_search_name')"
                @keydown.enter="saveCurrentSearch"
              />
              <Button class="h-10" @click="saveCurrentSearch">
                {{ $t("global.save") }}
              </Button>
            </div>
          </PopoverContent>
        </Popover>
        <Popover>
          <PopoverTrigger as-child>
            <Button size="sm" variant="outline"> {{ $t("items.tips") }}</Button>
          </PopoverTrigger>
          <PopoverContent class="z-40 w-[325px]" align="end">
            <p class="text-base">{{ $t("items.tips_sub") }}</p>
            <ul class="mt-1 list-disc pl-6 text-sm">
              <li>
                {{ $t("items.tip_1") }}
              </li>
              <li>
                {{ $t("items.tip_2") }}
              </li>
              <li>
                {{ $t("items.tip_3") }}
              </li>
              <li>
                {{ $t("items.tip_4") }}
              </li>
            </ul>
          </PopoverContent>
        </Popover>
      </div>
      <div v-if="fieldSelector" class="flex flex-col gap-2 pb-2">
        <p>{{ $t("items.custom_fields") }}</p>
        <div v-for="(f, idx) in fieldTuples" :key="idx" class="flex flex-wrap gap-2">
          <div class="flex w-full flex-col gap-1 md:w-auto md:grow">
            <Label> {{ $t("items.field") }} </Label>
            <Select v-model="fieldTuples[idx]![0]" @update:model-value="chooseField(idx)">
              <SelectTrigger :aria-label="$t('items.field')">
                <SelectValue :placeholder="$t('items.select_field')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="field in allFields" :key="field" :value="field">
                  {{ field }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex w-full flex-col gap-1 md:w-auto md:grow">
            <Label> {{ $t("items.field_value") }} </Label>
            <Select v-model="fieldTuples[idx]![1]">
              <SelectTrigger :aria-label="$t('items.field_value')">
                <SelectValue :placeholder="$t('items.select_value')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="value in fieldValuesCache[f[0]]" :key="value" :value="value">
                  {{ value }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <Button
            variant="destructive"
            type="button"
            size="icon"
            class="my-auto"
            :aria-label="$t('items.remove_field_filter', { name: f[0] || idx + 1 })"
            @click="fieldTuples.splice(idx, 1)"
          >
            <MdiDelete />
          </Button>
        </div>
        <Button type="button" size="sm" class="mt-2" @click="() => fieldTuples.push(['', ''])">
          {{ $t("items.add") }}
        </Button>
      </div>
    </div>

    <SearchActiveFilters :chips="chips" @remove="removeFilter" @clear="clearAll()" />

    <section ref="results">
      <ItemViewSelectable
        :title="$t('global.results')"
        :items="items"
        :location-flat-tree="locationFlatTree"
        :pagination="pagination"
        :loading="loading"
        disable-sort
        @refresh="async () => search()"
      />
    </section>

    <AlphabetJumpRail v-if="showRail" @jump="jumpToLetter" />
  </BaseContainer>
</template>
