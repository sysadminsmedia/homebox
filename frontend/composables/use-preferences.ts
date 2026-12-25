import type { Ref } from "vue";
import { onReconnect, useConnectivity } from "./use-connectivity";
import {
  addUnsynced,
  clearUnsynced,
  getPreferenceChange,
  hasUnsynced,
  loadUnsynced,
  mergeChanges,
  mergeSyncedValue,
  type PreferenceChanges,
} from "~~/lib/offline/preference-sync";
import type { EntitySummary } from "~/lib/api/types/data-contracts";
import type { DaisyTheme } from "~~/lib/data/themes";
import { DEFAULT_SYSTEM_DARK_THEME, DEFAULT_SYSTEM_LIGHT_THEME, type ThemePreference } from "~~/lib/theme";
import type { DateFormatPreference } from "~~/lib/datelib/dateFormat";
import { DEFAULT_CENTER_ACTION, DEFAULT_PRIMARY_TAB, type CenterAction, type PrimaryTab } from "~~/lib/mobile/tabs";
import type { CardSubtitleMode } from "~~/lib/card-subtitle";
import { DEFAULT_RAIL_THRESHOLD } from "~~/lib/list-settings";

export type ViewType = "table" | "card";

export type DuplicateSettings = {
  copyMaintenance: boolean;
  copyAttachments: boolean;
  copyCustomFields: boolean;
  copyPrefixOverride: string | null;
};

export type LocationViewPreferences = {
  showDetails: boolean;
  showEmpty: boolean;
  editorAdvancedView: boolean;
  itemDisplayView: ViewType;
  theme: ThemePreference;
  // Themes used when `theme` is "system", following the OS appearance
  systemLightTheme: DaisyTheme;
  systemDarkTheme: DaisyTheme;
  dateFormat: DateFormatPreference;
  // Configurable slots of the phone's bottom tab bar
  mobileCenterAction: CenterAction;
  mobilePrimaryTab: PrimaryTab;
  itemsPerTablePage: number;
  tableHeaders?: {
    value: keyof EntitySummary;
    enabled: boolean;
  }[];
  displayLegacyHeader: boolean;
  legacyImageFit: boolean;
  language?: string | null;
  overrideFormatLocale?: string | null;
  collectionId?: string | null;
  duplicateSettings: DuplicateSettings;
  shownMultiTabWarning: boolean;
  quickActions: {
    enabled: boolean;
  };
  savedSearches: {
    name: string;
    query: string;
    id: string;
  }[];
  // Label template preferences
  defaultTemplateId: string | null;
  // Unit for label dimensions; null follows the locale
  measurementSystem: "metric" | "imperial" | null;
  // The line shown under an item card's title
  itemCardSubtitle: CardSubtitleMode;
  hideBlankCardSubtitle: boolean;
  // Lists this long get the A-Z jump rail; 0 never
  alphabetRailThreshold: number;
};
export type PreferenceSyncConfig = Partial<Record<keyof LocationViewPreferences, boolean>>;
const DEFAULT_PREFERENCES: LocationViewPreferences = {
  showDetails: true,
  showEmpty: true,
  editorAdvancedView: false,
  itemDisplayView: "card",
  theme: "homebox",
  systemLightTheme: DEFAULT_SYSTEM_LIGHT_THEME,
  systemDarkTheme: DEFAULT_SYSTEM_DARK_THEME,
  dateFormat: "locale-default",
  mobileCenterAction: DEFAULT_CENTER_ACTION,
  mobilePrimaryTab: DEFAULT_PRIMARY_TAB,
  itemsPerTablePage: 12,
  displayLegacyHeader: false,
  legacyImageFit: false,
  language: null,
  overrideFormatLocale: null,
  duplicateSettings: {
    copyMaintenance: false,
    copyAttachments: true,
    copyCustomFields: true,
    copyPrefixOverride: null,
  },
  shownMultiTabWarning: false,
  quickActions: {
    enabled: true,
  },
  savedSearches: [],
  defaultTemplateId: null,
  measurementSystem: null,
  itemCardSubtitle: "none",
  hideBlankCardSubtitle: false,
  alphabetRailThreshold: DEFAULT_RAIL_THRESHOLD,
};
let syncConfig: PreferenceSyncConfig = {
  itemDisplayView: false,
  shownMultiTabWarning: false,
};

let syncInitialized = false;

const preferenceKeys = Object.keys(DEFAULT_PREFERENCES) as (keyof LocationViewPreferences)[];

const results = useLocalStorage("homebox/preferences/location", DEFAULT_PREFERENCES, { mergeDefaults: true });

function forEachSyncedPreference(callback: (key: keyof LocationViewPreferences) => void) {
  for (const key of preferenceKeys) {
    if (syncConfig[key] !== false) {
      callback(key);
    }
  }
}

function buildSyncedSettings(preferences: LocationViewPreferences): Record<string, unknown> {
  const payload: Record<string, unknown> = {};
  forEachSyncedPreference(key => {
    payload[key] = preferences[key];
  });
  return payload;
}

function mergeSyncedSettings(
  settings: Record<string, unknown>,
  preferences: LocationViewPreferences,
  localChanges: PreferenceChanges = {}
): LocationViewPreferences {
  const nextPreferences = { ...preferences };

  forEachSyncedPreference(key => {
    if (key in settings) {
      nextPreferences[key] = mergeSyncedValue(settings[key], preferences[key], localChanges[key]) as never;
    }
  });

  return nextPreferences;
}

function cloneSyncedSettings(settings: Record<string, unknown>): Record<string, unknown> {
  return JSON.parse(JSON.stringify(settings)) as Record<string, unknown>;
}

function getChangedPreferences(
  previousSettings: Record<string, unknown>,
  preferences: LocationViewPreferences
): PreferenceChanges {
  const changedPreferences: PreferenceChanges = {};

  forEachSyncedPreference(key => {
    const change = getPreferenceChange(previousSettings[key], preferences[key]);
    if (change !== null) {
      changedPreferences[key] = change;
    }
  });

  return changedPreferences;
}

export function configureViewPreferenceSync(config: PreferenceSyncConfig) {
  syncConfig = {
    ...syncConfig,
    ...config,
  };
}

async function fetchViewPreferencesFromServer(): Promise<Record<string, unknown> | null> {
  const auth = useAuthContext();
  if (!auth.isAuthorized()) {
    return null;
  }

  const api = useUserApi();
  const { data, error } = await api.user.getSettings();
  if (error || !data?.item) {
    return null;
  }

  return data.item;
}
export function useViewPreferencesSync() {
  if (syncInitialized || !import.meta.client) {
    return;
  }

  syncInitialized = true;

  const auth = useAuthContext();
  const preferences = results as unknown as Ref<LocationViewPreferences>;
  const { readOnly } = useConnectivity();
  // What the preferences held when last looked at, to tell which ones change.
  let lastSeen = cloneSyncedSettings(buildSyncedSettings(preferences.value));
  // Whether the server's copy was read since it was last out of reach.
  let haveServerCopy = false;
  let pauseServerSaves = true;
  let applyingServerSnapshot = false;
  let saveInFlight = false;
  let refreshInFlight = false;
  let refreshRequested = false;
  // Changes left over from before a reload still need saving.
  let localRevision = hasUnsynced() ? 1 : 0;
  let syncedRevision = 0;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;

  const scheduleRetry = () => {
    // Offline, the reconnect listener takes over from retrying.
    if (retryTimer !== null || readOnly.value) {
      return;
    }

    retryTimer = setTimeout(() => {
      retryTimer = null;
      void saveToServer();
    }, 1000);
  };

  const markDirty = () => {
    localRevision += 1;
    const next = cloneSyncedSettings(buildSyncedSettings(preferences.value));
    // Signed out, the server's copy wins at the next sign-in.
    if (auth.isAuthorized()) {
      addUnsynced(getChangedPreferences(lastSeen, preferences.value));
    }
    lastSeen = next;
    queueSaveToServer();
  };

  const saveToServer = async () => {
    if (saveInFlight || retryTimer !== null || pauseServerSaves || readOnly.value || !auth.isAuthorized()) {
      return;
    }

    // Sending everything without having read the server's copy would undo
    // changes made elsewhere in the meantime.
    if (!haveServerCopy && hasUnsynced()) {
      retryTimer = setTimeout(() => {
        retryTimer = null;
        void refreshFromServer();
      }, 10_000);
      return;
    }

    saveInFlight = true;

    const api = useUserApi();
    try {
      while (syncedRevision < localRevision && !pauseServerSaves && auth.isAuthorized()) {
        const targetRevision = localRevision;
        let error = false;
        try {
          ({ error } = await api.user.setSettings(buildSyncedSettings(preferences.value)));
        } catch {
          scheduleRetry();
          return;
        }

        if (error) {
          scheduleRetry();
          return;
        }

        syncedRevision = targetRevision;
        if (localRevision === targetRevision) {
          clearUnsynced();
        }
      }
    } finally {
      saveInFlight = false;

      if (syncedRevision < localRevision && retryTimer === null && !pauseServerSaves) {
        void saveToServer();
      }
    }
  };

  const queueSaveToServer = useDebounceFn(() => {
    void saveToServer();
  }, 400);

  const refreshFromServer = async () => {
    refreshRequested = true;
    if (refreshInFlight) {
      return;
    }

    refreshInFlight = true;
    try {
      while (refreshRequested) {
        refreshRequested = false;
        const refreshRevision = localRevision;
        const refreshSettings = cloneSyncedSettings(buildSyncedSettings(preferences.value));

        pauseServerSaves = true;
        try {
          const settings = await fetchViewPreferencesFromServer();
          if (settings) {
            haveServerCopy = true;
            const localChanges = mergeChanges(
              loadUnsynced(),
              localRevision === refreshRevision ? {} : getChangedPreferences(refreshSettings, preferences.value)
            );
            applyingServerSnapshot = true;
            preferences.value = mergeSyncedSettings(settings, preferences.value, localChanges);
            lastSeen = cloneSyncedSettings(buildSyncedSettings(preferences.value));
          }
        } finally {
          applyingServerSnapshot = false;
          pauseServerSaves = false;
        }

        if (syncedRevision < localRevision) {
          await saveToServer();
        }
      }
    } finally {
      refreshInFlight = false;
    }
  };

  watch(
    preferences,
    () => {
      if (applyingServerSnapshot) {
        return;
      }

      markDirty();
    },
    { deep: true, flush: "sync" }
  );

  watch(
    () => auth.token,
    token => {
      if (!token) {
        pauseServerSaves = true;
        syncedRevision = localRevision;
        clearUnsynced();
        return;
      }

      void refreshFromServer();
    },
    { immediate: true }
  );

  watch(readOnly, value => {
    if (value) haveServerCopy = false;
  });
  onReconnect(() => {
    if (auth.isAuthorized()) void refreshFromServer();
  });

  onServerEvent(ServerEvent.UserMutation, () => {
    void refreshFromServer();
  });
}

export function useViewPreferences(): Ref<LocationViewPreferences> {
  // casting is required because the type returned is removable, however since we
  // use `mergeDefaults` the result _should_ always be present.
  return results as unknown as Ref<LocationViewPreferences>;
}
