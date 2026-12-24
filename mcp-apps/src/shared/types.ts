export interface AppConfig {
  readonly: boolean;
  webUrl: string;
  appBase: string;
  tenantId: string;
  currency: string;
}

export interface SpendBucket {
  key: string;
  label: string;
  total: number;
  count: number;
}

export interface SpendSummary {
  scanned: number;
  matched: number;
  totalSpend: number;
  byVendor: SpendBucket[];
  byLocation: SpendBucket[];
  byTag: SpendBucket[];
  byMonth: SpendBucket[];
}

export interface EntitySummaryRef {
  id: string;
  name: string;
  isLocation?: boolean;
}

export interface TagRef {
  id: string;
  name: string;
  color?: string;
}

export interface InventoryItem {
  id: string;
  name: string;
  description?: string;
  quantity?: number;
  archived?: boolean;
  insured?: boolean;
  purchasePrice?: number;
  estimatedMarketValue?: number | null;
  assetId?: string | number;
  parent?: EntitySummaryRef | null;
  location?: EntitySummaryRef | null;
  entityType?: { id: string; name: string; isLocation?: boolean } | null;
  tags?: TagRef[];
  imageId?: string | null;
  thumbnailId?: string | null;
  updatedAt?: string;
}

export interface EntityQueryResult {
  items: InventoryItem[];
  total: number;
  page?: number;
  pageSize?: number;
}
