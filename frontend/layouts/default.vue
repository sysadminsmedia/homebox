<template>
  <div id="app">
    <!-- Bypass the sidebar and header (WCAG 2.4.1); visible only when focused. -->
    <!-- Handled in script: with the <base href> used for sub-path serving, a plain
         "#main-content" link would load the start page instead. -->
    <a
      href="#main-content"
      class="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-50 focus:rounded-md focus:bg-background focus:px-4 focus:py-2 focus:text-foreground focus:shadow-lg focus:ring-2 focus:ring-ring"
      @click.prevent="skipToContent"
    >
      {{ $t("components.app.skip_to_content") }}
    </a>
    <!--
    Confirmation Modal is a singleton used by all components so we render
    it here to ensure it's always available. Possibly could move this further
    up the tree
    -->
    <ModalConfirm />
    <OutdatedModal v-if="status" :status="status" />
    <OfflineBanner />
    <EntityCreateModal />
    <WipeInventoryDialog />
    <TagCreateModal />
    <LabelTemplatePrintDialog />
    <ItemBarcodeModal />
    <ItemProductFindModal />
    <AppQuickMenuModal :actions="quickMenuActions" />
    <AppScannerModal />
    <AppPullToRefresh />
    <CollectionCreateModal />
    <CollectionJoinModal />
    <CollectionInviteCreateModal />
    <SidebarProvider :default-open="sidebarState">
      <Sidebar collapsible="icon" class="sidebar-safe-area" :mobile-title="$t('global.main_navigation')">
        <!--
          The whole navigation scrolls as one. Only the menu used to scroll, so on
          short screens (phones in landscape) the header took almost all the
          height and the menu shrank to a sliver.
        -->
        <nav
          :aria-label="$t('global.main_navigation')"
          class="flex size-full min-h-0 flex-col overflow-y-auto overscroll-contain pb-[env(safe-area-inset-bottom,0px)] pt-[env(safe-area-inset-top,0px)] [[data-mobile=true]_&]:pl-[env(safe-area-inset-left,0px)]"
        >
          <SidebarHeader class="items-center">
            <SidebarGroupLabel class="text-base group-data-[collapsible=icon]:hidden">{{
              $t("global.welcome", { username: username })
            }}</SidebarGroupLabel>
            <!-- The logo is decoration; skip it where height is scarce. -->
            <NuxtLink
              class="group-data-[collapsible=icon]:hidden [@media(max-height:560px)]:hidden"
              to="/home"
              :aria-label="$t('menu.home')"
            >
              <div class="flex size-24 items-center justify-center rounded-full bg-background-accent p-4">
                <AppLogo aria-hidden="true" />
              </div>
            </NuxtLink>

            <CollectionSelector />

            <DropdownMenu>
              <div v-write-guard>
                <DropdownMenuTrigger as-child>
                  <SidebarMenuButton
                    class="flex justify-center bg-primary text-primary-foreground drop-shadow-md hover:bg-primary/90 active:bg-primary/90 active:text-primary-foreground group-data-[collapsible=icon]:justify-start"
                    :tooltip="$t('global.create')"
                    hotkey="Shortcut: Ctrl+`"
                  >
                    <MdiPlus />
                    <span>
                      {{ $t("global.create") }}
                    </span>
                  </SidebarMenuButton>
                </DropdownMenuTrigger>
              </div>
              <DropdownMenuContent class="z-40 min-w-[var(--reka-dropdown-menu-trigger-width)]">
                <DropdownMenuItem
                  v-for="btn in dropdown"
                  :key="btn.id"
                  class="group cursor-pointer text-lg"
                  @click="openCreate(btn)"
                >
                  {{ btn.name.value }}
                  <Shortcut
                    v-if="btn.shortcut"
                    class="invisible ml-auto group-hover:visible"
                    :keys="btn.shortcut.replace('Shift', '⇧').split('+')"
                  />
                </DropdownMenuItem>
                <QuickAddMenuItem />
              </DropdownMenuContent>
            </DropdownMenu>
          </SidebarHeader>

          <SidebarContent class="flex-none overflow-visible">
            <SidebarGroup>
              <SidebarMenu>
                <template v-for="n in nav" :key="n.id">
                  <SidebarMenuItem v-if="!n.collapsible" :key="n.id">
                    <SidebarMenuLink
                      :href="n.to"
                      :class="{
                        'bg-accent text-accent-foreground': n.active?.value,
                        'text-nowrap': typeof locale === 'string' && locale.startsWith('zh-'),
                      }"
                      :tooltip="n.name.value"
                    >
                      <component :is="n.icon" />
                      <span>{{ n.name.value }}</span>
                    </SidebarMenuLink>
                  </SidebarMenuItem>

                  <Collapsible v-else as-child default-open class="group/collapsible">
                    <SidebarMenuItem>
                      <div data-sidebar="menu-item" class="group/menu-item relative flex gap-1">
                        <SidebarMenuLink
                          :href="n.to"
                          :class="{
                            'bg-accent text-accent-foreground': n.active?.value,
                            'text-nowrap': typeof locale === 'string' && locale.startsWith('zh-'),
                          }"
                          :tooltip="n.name.value"
                        >
                          <component :is="n.icon" />
                          <span>{{ n.name.value }}</span>
                        </SidebarMenuLink>
                        <!-- Icon-only sidebar: no room for the toggle, and the sub-menu is
                             already hidden there, so it would have no effect. -->
                        <CollapsibleTrigger as-child>
                          <SidebarMenuButton
                            class="flex size-12 items-center justify-center group-data-[collapsible=icon]:hidden"
                            :aria-label="$t('components.app.sidebar.toggle_section', { name: n.name.value })"
                          >
                            <MdiChevronRight
                              class="transition-transform duration-200 group-data-[state=open]/collapsible:rotate-90"
                              aria-hidden="true"
                            />
                          </SidebarMenuButton>
                        </CollapsibleTrigger>
                      </div>
                      <CollapsibleContent>
                        <SidebarMenuSub>
                          <SidebarMenuSubItem v-for="c in n.collapsible" :key="c.id">
                            <SidebarMenuLink
                              :href="c.to"
                              :class="{
                                'bg-accent text-accent-foreground': c.active?.value,
                                'text-nowrap': typeof locale === 'string' && locale.startsWith('zh-'),
                                'h-min py-0': true,
                              }"
                              :tooltip="c.name.value"
                            >
                              <span>{{ c.name.value }}</span>
                            </SidebarMenuLink>
                          </SidebarMenuSubItem>
                        </SidebarMenuSub>
                      </CollapsibleContent>
                    </SidebarMenuItem>
                  </Collapsible>
                </template>

                <!-- makes scanner accessible easily if using legacy header -->
                <SidebarMenuItem v-if="preferences.displayLegacyHeader">
                  <SidebarMenuButton
                    :class="{
                      'text-nowrap': typeof locale === 'string' && locale.startsWith('zh-'),
                    }"
                    :tooltip="$t('menu.scanner')"
                    @click.prevent="openDialog(DialogID.Scanner)"
                  >
                    <MdiQrcodeScan />
                    <span>{{ $t("menu.scanner") }}</span>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              </SidebarMenu>
            </SidebarGroup>
          </SidebarContent>

          <SidebarFooter class="mt-auto">
            <!-- Signing out has to reach the server, or the session would live on. -->
            <div v-write-guard>
              <SidebarMenuButton
                class="flex justify-center group-data-[collapsible=icon]:justify-start group-data-[collapsible=icon]:bg-destructive group-data-[collapsible=icon]:text-destructive-foreground group-data-[collapsible=icon]:shadow-sm group-data-[collapsible=icon]:hover:bg-destructive/90"
                :tooltip="$t('global.sign_out')"
                data-testid="logout-button"
                @click="logout"
              >
                <MdiLogout />
                <span>
                  {{ $t("global.sign_out") }}
                </span>
              </SidebarMenuButton>
            </div>
          </SidebarFooter>
        </nav>

        <SidebarRail />
      </Sidebar>
      <SidebarInset class="min-h-dvh max-w-full overflow-hidden bg-background-accent">
        <div class="relative flex h-full flex-col justify-center pb-[var(--bottom-nav-height)]">
          <div v-if="preferences.displayLegacyHeader">
            <AppHeaderDecor class="-mt-10 hidden lg:block" aria-hidden="true" />
            <SidebarTrigger class="absolute left-2 top-2 hidden lg:flex" variant="default" />
          </div>
          <!-- IMPORTANT: if you change the height of this div, alter the top value in the item edit page-->
          <header
            data-no-pull-refresh
            class="sticky top-0 z-20 flex h-[var(--header-height-mobile)] translate-y-[-0.5px] flex-col bg-secondary p-2 pt-[calc(0.5rem+env(safe-area-inset-top,0px))] shadow-md sm:h-[var(--header-height)] sm:flex-row"
            :class="{
              'lg:hidden': preferences.displayLegacyHeader,
            }"
          >
            <div class="flex h-1/2 items-center gap-2 sm:h-auto">
              <SidebarTrigger variant="default" />
              <NuxtLink to="/home" :aria-label="$t('menu.home')">
                <AppHeaderText class="h-6" aria-hidden="true" />
              </NuxtLink>
            </div>
            <div class="sm:grow" />
            <div class="flex h-1/2 grow items-center justify-end gap-2 sm:h-auto">
              <Input
                v-model:model-value="search"
                class="h-9 grow sm:max-w-sm"
                :placeholder="$t('global.search')"
                :aria-label="$t('global.search')"
                type="search"
                @keyup.enter="triggerSearch"
              />
              <div>
                <Button size="icon" :aria-label="$t('global.search')" @click="triggerSearch">
                  <MdiMagnify aria-hidden="true" />
                </Button>
              </div>
              <div>
                <Button size="icon" :aria-label="$t('menu.scanner')" @click="openDialog(DialogID.Scanner)">
                  <MdiQrcodeScan aria-hidden="true" />
                </Button>
              </div>
            </div>
          </header>

          <!-- SidebarInset already is the <main> landmark. -->
          <div id="main-content" class="flex flex-col outline-none" tabindex="-1">
            <slot />
          </div>
          <div class="grow" />

          <footer v-if="status" class="bottom-0 w-full pb-4 text-center">
            <p class="text-center text-sm">
              <a
                :href="`https://github.com/piperswe/homebox-slop/commit/${encodeURIComponent(status.build.commit)}`"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ $t("global.build", { build: status.build.commit }) }}
              </a>
              ~
              <span v-html="DOMPurify.sanitize($t('global.footer.api_link'))" />
            </p>
          </footer>
        </div>
      </SidebarInset>
      <AppBottomTabBar :create-actions="createActions" />
    </SidebarProvider>
  </div>
</template>

<script lang="ts" setup>
  import { useI18n } from "vue-i18n";
  import DOMPurify from "dompurify";
  import { useTagStore } from "~/stores/tags";
  import { useLocationStore } from "~~/stores/locations";
  import { useEntityTypeStore } from "~~/stores/entityTypes";

  import MdiHome from "~icons/mdi/home";
  import MdiCameraBurst from "~icons/mdi/camera-burst";
  import QuickAddMenuItem from "~/components/QuickAdd/MenuItem.vue";
  import MdiFileTree from "~icons/mdi/file-tree";
  import MdiCashMultiple from "~icons/mdi/cash-multiple";
  import MdiCrosshairsGps from "~icons/mdi/crosshairs-gps";
  import MdiTagMultiple from "~icons/mdi/tag-multiple";
  import MdiMagnify from "~icons/mdi/magnify";
  import MdiQrcodeScan from "~icons/mdi/qrcode-scan";
  import MdiAccount from "~icons/mdi/account";
  import MdiCog from "~icons/mdi/cog";
  import MdiWrench from "~icons/mdi/wrench";
  import MdiShieldCheck from "~icons/mdi/shield-check";
  import MdiCalendarClock from "~icons/mdi/calendar-clock";
  import MdiPlus from "~icons/mdi/plus";
  import MdiLogout from "~icons/mdi/logout";
  import MdiFileDocumentMultiple from "~icons/mdi/file-document-multiple";
  import MdiChevronRight from "~icons/mdi/chevron-right";

  import {
    Sidebar,
    SidebarContent,
    SidebarFooter,
    SidebarGroup,
    SidebarGroupLabel,
    SidebarHeader,
    SidebarInset,
    SidebarMenu,
    SidebarMenuSub,
    SidebarMenuSubItem,
    SidebarMenuButton,
    SidebarMenuItem,
    SidebarMenuLink,
    SidebarProvider,
    SidebarRail,
    SidebarTrigger,
  } from "@/components/ui/sidebar";
  import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
  } from "@/components/ui/dropdown-menu";
  import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
  import { Shortcut } from "~/components/ui/shortcut";
  import { useDialog } from "~/components/ui/dialog-provider";
  import { Input } from "~/components/ui/input";
  import { Button } from "~/components/ui/button";
  import { DialogID, type NoParamDialogIDs } from "~/components/ui/dialog-provider/utils";
  import ModalConfirm from "~/components/ModalConfirm.vue";
  import OutdatedModal from "~/components/App/OutdatedModal.vue";
  import OfflineBanner from "~/components/App/OfflineBanner.vue";
  import { onReconnect, useConnectivity } from "~~/composables/use-connectivity";
  import EntityCreateModal from "~/components/Entity/CreateModal.vue";
  import WipeInventoryDialog from "~/components/WipeInventoryDialog.vue";
  import TagCreateModal from "~/components/Tag/CreateModal.vue";
  import LabelTemplatePrintDialog from "~/components/LabelTemplate/PrintDialog.vue";
  import ItemBarcodeModal from "~/components/Item/BarcodeModal.vue";
  import ItemProductFindModal from "~/components/Item/ProductFindModal.vue";
  import AppQuickMenuModal from "~/components/App/QuickMenuModal.vue";
  import AppScannerModal from "~/components/App/ScannerModal.vue";
  import AppBottomTabBar from "~/components/App/BottomTabBar.vue";
  import AppPullToRefresh from "~/components/App/PullToRefresh.vue";
  import AppLogo from "~/components/App/Logo.vue";
  import AppHeaderDecor from "~/components/App/HeaderDecor.vue";
  import AppHeaderText from "~/components/App/HeaderText.vue";
  import CollectionSelector from "~/components/Collection/Selector.vue";
  import CollectionCreateModal from "~/components/Collection/CreateModal.vue";
  import CollectionJoinModal from "~/components/Collection/JoinModal.vue";
  import CollectionInviteCreateModal from "~/components/Collection/InviteCreateModal.vue";

  function skipToContent() {
    const main = document.getElementById("main-content");
    main?.focus();
    main?.scrollIntoView();
  }
  const { t, locale } = useI18n();
  const username = computed(() => authCtx.user?.name || "User");

  const { openDialog } = useDialog();
  const { readOnly } = useConnectivity();

  const preferences = useViewPreferences();

  // get sidebar state from cookies
  const sidebarState = useCookie("sidebar:state", {
    readonly: true,
    decode: value => value !== "false",
  });

  const pubApi = usePublicApi();
  const { data: status } = useAsyncData(async () => {
    const { data, error } = await pubApi.status();

    return error ? null : data;
  });

  const search = ref("");

  const triggerSearch = () => {
    if (search.value) {
      navigateTo({
        path: "/search",
        query: { q: search.value },
      });
      search.value = "";
      // remove focus from input
      if (document.activeElement && "blur" in document.activeElement) {
        (document.activeElement as HTMLElement).blur();
      }
    }
  };

  // Preload currency format
  useFormatCurrency();

  type DropdownItem = {
    id: number;
    name: ComputedRef<string>;
    shortcut: string;
    dialogId: DialogID;
  };

  const dropdown: DropdownItem[] = [
    {
      id: 0,
      name: computed(() => t("menu.create_item")),
      shortcut: "Shift+1",
      dialogId: DialogID.CreateEntity,
    },
    {
      id: 1,
      name: computed(() => t("menu.create_location")),
      shortcut: "Shift+2",
      dialogId: DialogID.CreateEntity,
    },
    {
      id: 2,
      name: computed(() => t("menu.create_tag")),
      shortcut: "Shift+3",
      dialogId: DialogID.CreateTag,
    },
  ];

  function openCreate(btn: DropdownItem) {
    if (btn.dialogId === DialogID.CreateEntity) {
      openDialog(btn.dialogId, { params: { baseType: btn.id === 0 ? "item" : "location" } });
    } else {
      openDialog(btn.dialogId as NoParamDialogIDs);
    }
  }

  const createActions = computed(() =>
    dropdown.map(btn => ({ id: btn.id, label: btn.name.value, run: () => openCreate(btn) }))
  );

  const route = useRoute();
  const router = useRouter();

  const nav: {
    icon: Component;
    active: ComputedRef<boolean>;
    id: number;
    name: ComputedRef<string>;
    to: string;
    collapsible?: {
      active: ComputedRef<boolean>;
      id: number;
      name: ComputedRef<string>;
      to: string;
    }[];
  }[] = [
    {
      icon: MdiHome,
      active: computed(() => route.path === "/home"),
      id: 0,
      name: computed(() => t("menu.home")),
      to: "/home",
    },
    {
      icon: MdiCameraBurst,
      id: 9,
      active: computed(() => route.path === "/quick-add"),
      name: computed(() => t("menu.quick_add")),
      to: "/quick-add",
    },
    {
      icon: MdiCrosshairsGps,
      id: 10,
      active: computed(() => route.path === "/box-finder"),
      name: computed(() => t("menu.box_finder")),
      to: "/box-finder",
    },
    {
      icon: MdiCashMultiple,
      id: 8,
      active: computed(() => route.path === "/value"),
      name: computed(() => t("menu.value")),
      to: "/value",
    },
    {
      icon: MdiFileTree,
      id: 1,
      active: computed(() => route.path === "/locations"),
      name: computed(() => t("menu.locations")),
      to: "/locations",
    },
    {
      icon: MdiTagMultiple,
      id: 2,
      active: computed(() => route.path === "/tags"),
      name: computed(() => t("global.tags")),
      to: "/tags",
    },
    {
      icon: MdiMagnify,
      id: 3,
      active: computed(() => route.path === "/search"),
      name: computed(() => t("menu.search")),
      to: "/search",
    },
    {
      icon: MdiFileDocumentMultiple,
      id: 4,
      active: computed(() => route.path === "/templates"),
      name: computed(() => t("menu.templates")),
      to: "/templates",
    },
    {
      icon: MdiWrench,
      id: 5,
      active: computed(() => route.path === "/maintenance"),
      name: computed(() => t("menu.maintenance")),
      to: "/maintenance",
    },
    {
      icon: MdiCalendarClock,
      id: 11,
      active: computed(() => route.path === "/warranties"),
      name: computed(() => t("menu.warranties")),
      to: "/warranties",
    },
    {
      icon: MdiShieldCheck,
      id: 12,
      active: computed(() => route.path === "/insurance"),
      name: computed(() => t("menu.insurance")),
      to: "/insurance",
    },
    {
      icon: MdiAccount,
      id: 6,
      active: computed(() => route.path === "/profile" || route.path.startsWith("/label-templates")),
      name: computed(() => t("menu.profile")),
      to: "/profile",
      // Label templates are personal unless shared, so they live under the profile
      collapsible: [
        {
          id: 51,
          active: computed(() => route.path === "/profile"),
          name: computed(() => t("profile.user_profile")),
          to: "/profile",
        },
        {
          id: 52,
          active: computed(() => route.path.startsWith("/label-templates")),
          name: computed(() => t("menu.label_templates")),
          to: "/label-templates",
        },
      ],
    },
    {
      icon: MdiCog,
      id: 7,
      active: computed(() => route.path.includes("/collection")),
      name: computed(() => t("menu.collection")),
      to: "/collection/members",
      collapsible: [
        {
          id: 61,
          active: computed(() => route.path === "/collection/members"),
          name: computed(() => t("collection.tabs.members")),
          to: "/collection/members",
        },
        {
          id: 62,
          active: computed(() => route.path === "/collection/invites"),
          name: computed(() => t("collection.tabs.invites")),
          to: "/collection/invites",
        },
        {
          id: 63,
          active: computed(() => route.path === "/collection/notifiers"),
          name: computed(() => t("collection.tabs.notifiers")),
          to: "/collection/notifiers",
        },
        {
          id: 64,
          active: computed(() => route.path === "/collection/settings"),
          name: computed(() => t("collection.tabs.settings")),
          to: "/collection/settings",
        },
        {
          id: 65,
          active: computed(() => route.path === "/collection/entity-types"),
          name: computed(() => t("collection.tabs.entity_types")),
          to: "/collection/entity-types",
        },
        {
          id: 66,
          active: computed(() => route.path === "/collection/tools"),
          name: computed(() => t("collection.tabs.tools")),
          to: "/collection/tools",
        },
      ],
    },
  ];

  const quickMenuActions = reactive([
    ...dropdown.map(v => ({
      text: computed(() => v.name.value),
      dialogId: v.dialogId,
      shortcut: v.shortcut.split("+")[1] as string,
      id: v.id,
      type: "create" as const,
    })),
    ...nav.map(v => ({
      text: computed(() => v.name.value),
      href: v.to,
      type: "navigate" as const,
    })),
  ]);

  const tagStore = useTagStore();
  tagStore.ensureAllTagsFetched();

  const locationStore = useLocationStore();
  locationStore.ensureLocationsFetched();

  const entityTypeStore = useEntityTypeStore();
  entityTypeStore.ensureFetched();

  onMounted(() => {
    locationStore.refreshParents();
    locationStore.refreshTree();

    // Auto-open JoinModal when invitation token is in URL
    const token = route.query.token;
    const joinFromToken = () => {
      if (typeof token !== "string" || token.length === 0) return;
      // Remove token from browser URL
      const url = new URL(window.location.href);
      url.searchParams.delete("token");
      window.history.replaceState(history.state, "", url.toString());

      // Sync router's state to clear route.query.token
      const { token: _, ...cleanQuery } = route.query;
      router.replace({ query: cleanQuery });

      openDialog(DialogID.JoinCollection, {
        params: { inviteCode: token },
      });
    };
    // Offline the invitation stays in the URL until the server is back.
    if (readOnly.value) {
      const stop = onReconnect(() => {
        stop();
        joinFromToken();
      });
      onScopeDispose(stop);
    } else {
      joinFromToken();
    }
  });

  onServerEvent(ServerEvent.TagMutation, () => {
    tagStore.refresh();
  });

  onServerEvent(ServerEvent.EntityMutation, () => {
    locationStore.refreshChildren();
    locationStore.refreshParents();
    locationStore.refreshTree();
  });

  const authCtx = useAuthContext();
  const api = useUserApi();

  async function logout() {
    await authCtx.logout(api);
    navigateTo("/");
  }
</script>
