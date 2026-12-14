/* post-processed by ./scripts/process-types.go */
/* eslint-disable */
/* tslint:disable */
// @ts-nocheck
/*
 * ---------------------------------------------------------------
 * ## THIS FILE WAS GENERATED VIA SWAGGER-TYPESCRIPT-API        ##
 * ##                                                           ##
 * ## AUTHOR: acacode                                           ##
 * ## SOURCE: https://github.com/acacode/swagger-typescript-api ##
 * ---------------------------------------------------------------
 */

export enum UsergroupRole {
  DefaultRole = "user",
  RoleUser = "user",
  RoleOwner = "owner",
}

export enum TemplatefieldType {
  TypeText = "text",
  TypeNumber = "number",
  TypeBoolean = "boolean",
  TypeTime = "time",
}

export enum MaintenanceFilterStatus {
  MaintenanceFilterStatusScheduled = "scheduled",
  MaintenanceFilterStatusCompleted = "completed",
  MaintenanceFilterStatusBoth = "both",
}

export enum EntityPathType {
  EntityPathTypeLocation = "location",
  EntityPathTypeItem = "item",
}

export enum PermissionsScope {
  ScopeGlobal = "global",
  ScopeCollection = "collection",
}

export enum PermissionsPermission {
  UsersView = "users.view",
  UsersManage = "users.manage",
  RolesManage = "roles.manage",
  CollectionsCreate = "collections.create",
  CollectionsManageAll = "collections.manage_all",
  CollectionView = "collection.view",
  CollectionEdit = "collection.edit",
  CollectionDelete = "collection.delete",
  CollectionMembers = "collection.members",
  ItemsView = "items.view",
  ItemsCreate = "items.create",
  ItemsEdit = "items.edit",
  ItemsMove = "items.move",
  ItemsDelete = "items.delete",
  LabelsCreate = "labels.create",
  LabelsPrint = "labels.print",
  DataImport = "data.import",
  DataExport = "data.export",
}

export enum LabelmakerContentType {
  /** Can encode any text (URLs, names, etc.) */
  ContentTypeAny = "any",
  /** Letters, numbers, limited symbols */
  ContentTypeAlphanumeric = "alphanumeric",
  /** Digits only */
  ContentTypeNumeric = "numeric",
}

export enum LabelmakerBarcodeFormat {
  BarcodeQR = "qr",
  BarcodeCode128 = "code128",
  BarcodeCode39 = "code39",
  BarcodeDataMatrix = "datamatrix",
  BarcodeEAN13 = "ean13",
  BarcodeEAN8 = "ean8",
  BarcodeUPCA = "upca",
}

export enum ExportStatus {
  DefaultStatus = "pending",
  StatusPending = "pending",
  StatusRunning = "running",
  StatusCompleted = "completed",
  StatusFailed = "failed",
}

export enum ExportKind {
  DefaultKind = "export",
  KindExport = "export",
  KindImport = "import",
}

export enum EntityfieldType {
  TypeText = "text",
  TypeNumber = "number",
  TypeBoolean = "boolean",
  TypeTime = "time",
}

export enum AuthrolesRole {
  DefaultRole = "user",
  RoleAdmin = "admin",
  RoleUser = "user",
  RoleAttachments = "attachments",
}

export enum AttachmentType {
  DefaultType = "attachment",
  TypePhoto = "photo",
  TypeManual = "manual",
  TypeWarranty = "warranty",
  TypeAttachment = "attachment",
  TypeReceipt = "receipt",
  TypeThumbnail = "thumbnail",
}

export interface CurrenciesCurrency {
  code: string;
  decimals: number;
  local: string;
  name: string;
  symbol: string;
}

export interface EntAPIKey {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the APIKeyQuery when eager-loading is set.
   */
  edges: EntAPIKeyEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** LastUsedAt holds the value of the "last_used_at" field. */
  last_used_at: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntAPIKeyEdges {
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntAttachment {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AttachmentQuery when eager-loading is set.
   */
  edges: EntAttachmentEdges;
  /** ID of the ent. */
  id: string;
  /** MimeType holds the value of the "mime_type" field. */
  mime_type: string;
  /** Path holds the value of the "path" field. */
  path: string;
  /** Primary holds the value of the "primary" field. */
  primary: boolean;
  /** Title holds the value of the "title" field. */
  title: string;
  /** Type holds the value of the "type" field. */
  type: AttachmentType;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntAttachmentEdges {
  /** Entity holds the value of the entity edge. */
  entity: EntEntity;
  /** Thumbnail holds the value of the thumbnail edge. */
  thumbnail: EntAttachment;
}

export interface EntAuthRoles {
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AuthRolesQuery when eager-loading is set.
   */
  edges: EntAuthRolesEdges;
  /** ID of the ent. */
  id: number;
  /** Role holds the value of the "role" field. */
  role: AuthrolesRole;
}

export interface EntAuthRolesEdges {
  /** Token holds the value of the token edge. */
  token: EntAuthTokens;
}

export interface EntAuthTokens {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the AuthTokensQuery when eager-loading is set.
   */
  edges: EntAuthTokensEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** Token holds the value of the "token" field. */
  token: number[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntAuthTokensEdges {
  /** Roles holds the value of the roles edge. */
  roles: EntAuthRoles;
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntEntity {
  /** Archived holds the value of the "archived" field. */
  archived: boolean;
  /** AssetID holds the value of the "asset_id" field. */
  asset_id: number;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityQuery when eager-loading is set.
   */
  edges: EntEntityEdges;
  /** ID of the ent. */
  id: string;
  /** ImportRef holds the value of the "import_ref" field. */
  import_ref: string;
  /** Insured holds the value of the "insured" field. */
  insured: boolean;
  /** LifetimeWarranty holds the value of the "lifetime_warranty" field. */
  lifetime_warranty: boolean;
  /** Manufacturer holds the value of the "manufacturer" field. */
  manufacturer: string;
  /** ModelNumber holds the value of the "model_number" field. */
  model_number: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Notes holds the value of the "notes" field. */
  notes: string;
  /** NotifyWarrantyExpiration holds the value of the "notify_warranty_expiration" field. */
  notify_warranty_expiration: boolean;
  /** PurchaseDate holds the value of the "purchase_date" field. */
  purchase_date: Date | string;
  /** PurchaseFrom holds the value of the "purchase_from" field. */
  purchase_from: string;
  /** PurchasePrice holds the value of the "purchase_price" field. */
  purchase_price: number;
  /** Quantity holds the value of the "quantity" field. */
  quantity: number;
  /** SerialNumber holds the value of the "serial_number" field. */
  serial_number: string;
  /** SoldDate holds the value of the "sold_date" field. */
  sold_date: Date | string;
  /** SoldNotes holds the value of the "sold_notes" field. */
  sold_notes: string;
  /** SoldPrice holds the value of the "sold_price" field. */
  sold_price: number;
  /** SoldTo holds the value of the "sold_to" field. */
  sold_to: string;
  /** SyncChildEntityLocations holds the value of the "sync_child_entity_locations" field. */
  sync_child_entity_locations: boolean;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** WarrantyDetails holds the value of the "warranty_details" field. */
  warranty_details: string;
  /** WarrantyExpires holds the value of the "warranty_expires" field. */
  warranty_expires: string;
}

export interface EntEntityEdges {
  /** Attachments holds the value of the attachments edge. */
  attachments: EntAttachment[];
  /** Children holds the value of the children edge. */
  children: EntEntity[];
  /** EntityType holds the value of the entity_type edge. */
  entity_type: EntEntityType;
  /** Fields holds the value of the fields edge. */
  fields: EntEntityField[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Location holds the value of the location edge. */
  location: EntEntity;
  /** LocationEntities holds the value of the location_entities edge. */
  location_entities: EntEntity[];
  /** MaintenanceEntries holds the value of the maintenance_entries edge. */
  maintenance_entries: EntMaintenanceEntry[];
  /** Parent holds the value of the parent edge. */
  parent: EntEntity;
  /** Tag holds the value of the tag edge. */
  tag: EntTag[];
}

export interface EntEntityField {
  /** BooleanValue holds the value of the "boolean_value" field. */
  boolean_value: boolean;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityFieldQuery when eager-loading is set.
   */
  edges: EntEntityFieldEdges;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** NumberValue holds the value of the "number_value" field. */
  number_value: number;
  /** TextValue holds the value of the "text_value" field. */
  text_value: string;
  /** TimeValue holds the value of the "time_value" field. */
  time_value: string;
  /** Type holds the value of the "type" field. */
  type: EntityfieldType;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntEntityFieldEdges {
  /** Entity holds the value of the entity edge. */
  entity: EntEntity;
}

export interface EntEntityTemplate {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Default description for items created from this template */
  default_description: string;
  /** DefaultInsured holds the value of the "default_insured" field. */
  default_insured: boolean;
  /** DefaultLifetimeWarranty holds the value of the "default_lifetime_warranty" field. */
  default_lifetime_warranty: boolean;
  /** DefaultManufacturer holds the value of the "default_manufacturer" field. */
  default_manufacturer: string;
  /** Default model number for items created from this template */
  default_model_number: string;
  /** Default name template for items (can use placeholders) */
  default_name: string;
  /** DefaultQuantity holds the value of the "default_quantity" field. */
  default_quantity: number;
  /** Default tag IDs for items created from this template */
  default_tag_ids: string[];
  /** DefaultWarrantyDetails holds the value of the "default_warranty_details" field. */
  default_warranty_details: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityTemplateQuery when eager-loading is set.
   */
  edges: EntEntityTemplateEdges;
  /** ID of the ent. */
  id: string;
  /** Whether to include purchase fields in items created from this template */
  include_purchase_fields: boolean;
  /** Whether to include sold fields in items created from this template */
  include_sold_fields: boolean;
  /** Whether to include warranty fields in items created from this template */
  include_warranty_fields: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Notes holds the value of the "notes" field. */
  notes: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntEntityTemplateEdges {
  /** Fields holds the value of the fields edge. */
  fields: EntTemplateField[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Location holds the value of the location edge. */
  location: EntEntity;
}

export interface EntEntityType {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the EntityTypeQuery when eager-loading is set.
   */
  edges: EntEntityTypeEdges;
  /** Icon holds the value of the "icon" field. */
  icon: string;
  /** ID of the ent. */
  id: string;
  /** IsLocation holds the value of the "is_location" field. */
  is_location: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntEntityTypeEdges {
  /** DefaultTemplate holds the value of the default_template edge. */
  default_template: EntEntityTemplate;
  /** Entities holds the value of the entities edge. */
  entities: EntEntity[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface EntExport {
  /** ArtifactPath holds the value of the "artifact_path" field. */
  artifact_path: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the ExportQuery when eager-loading is set.
   */
  edges: EntExportEdges;
  /** Error holds the value of the "error" field. */
  error: string;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** ID of the ent. */
  id: string;
  /** Kind holds the value of the "kind" field. */
  kind: ExportKind;
  /** Progress holds the value of the "progress" field. */
  progress: number;
  /** SizeBytes holds the value of the "size_bytes" field. */
  size_bytes: number;
  /** Status holds the value of the "status" field. */
  status: ExportStatus;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntExportEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
}

export interface EntFederatedCredential {
  /** Audience holds the value of the "audience" field. */
  audience: string;
  /** ClaimConditions holds the value of the "claim_conditions" field. */
  claim_conditions: Record<string, string>;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the FederatedCredentialQuery when eager-loading is set.
   */
  edges: EntFederatedCredentialEdges;
  /** ID of the ent. */
  id: string;
  /** Issuer holds the value of the "issuer" field. */
  issuer: string;
  /** LastUsedAt holds the value of the "last_used_at" field. */
  last_used_at: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Subject holds the value of the "subject" field. */
  subject: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntFederatedCredentialEdges {
  /** Tokens holds the value of the tokens edge. */
  tokens: EntFederatedToken[];
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntFederatedToken {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** CredentialID holds the value of the "credential_id" field. */
  credential_id: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the FederatedTokenQuery when eager-loading is set.
   */
  edges: EntFederatedTokenEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntFederatedTokenEdges {
  /** Credential holds the value of the credential edge. */
  credential: EntFederatedCredential;
}

export interface EntGroup {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Currency holds the value of the "currency" field. */
  currency: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the GroupQuery when eager-loading is set.
   */
  edges: EntGroupEdges;
  /** ID of the ent. */
  id: string;
  /** LabelBaseURL holds the value of the "label_base_url" field. */
  label_base_url: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntGroupEdges {
  /** Entities holds the value of the entities edge. */
  entities: EntEntity[];
  /** EntityTemplates holds the value of the entity_templates edge. */
  entity_templates: EntEntityTemplate[];
  /** EntityTypes holds the value of the entity_types edge. */
  entity_types: EntEntityType[];
  /** Exports holds the value of the exports edge. */
  exports: EntExport[];
  /** InvitationTokens holds the value of the invitation_tokens edge. */
  invitation_tokens: EntGroupInvitationToken[];
  /** LabelTemplates holds the value of the label_templates edge. */
  label_templates: EntLabelTemplate[];
  /** Notifiers holds the value of the notifiers edge. */
  notifiers: EntNotifier[];
  /** RoleGrants holds the value of the role_grants edge. */
  role_grants: EntGroupRoleGrant[];
  /** Tags holds the value of the tags edge. */
  tags: EntTag[];
  /** UserGroups holds the value of the user_groups edge. */
  user_groups: EntUserGroup[];
  /** Users holds the value of the users edge. */
  users: EntUser[];
}

export interface EntGroupInvitationToken {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the GroupInvitationTokenQuery when eager-loading is set.
   */
  edges: EntGroupInvitationTokenEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** RoleID holds the value of the "role_id" field. */
  role_id: string;
  /** Token holds the value of the "token" field. */
  token: number[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** Uses holds the value of the "uses" field. */
  uses: number;
}

export interface EntGroupInvitationTokenEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Role holds the value of the role edge. */
  role: EntRole;
}

export interface EntGroupRoleGrant {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the GroupRoleGrantQuery when eager-loading is set.
   */
  edges: EntGroupRoleGrantEdges;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** ID of the ent. */
  id: string;
  /** RoleID holds the value of the "role_id" field. */
  role_id: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntGroupRoleGrantEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Role holds the value of the role edge. */
  role: EntRole;
}

export interface EntLabelTemplate {
  /** Fabric.js compatible canvas JSON */
  canvas_data: Record<string, any>;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /** Output DPI for rendering */
  dpi: number;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the LabelTemplateQuery when eager-loading is set.
   */
  edges: EntLabelTemplateEdges;
  /** Label height in mm */
  height: number;
  /** ID of the ent. */
  id: string;
  /** Whether template is shared with group */
  is_shared: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Horizontal print offset in mm; positive moves labels right */
  offset_x: number;
  /** Vertical print offset in mm; positive moves labels down */
  offset_y: number;
  /** Output format: png, pdf */
  output_format: string;
  /** User who created this template */
  owner_id: string;
  /** Preset size key like 'brother_dk2205' */
  preset: string;
  /** Custom sheet layout (page size, grid, margins, gaps in mm); overrides the preset's */
  sheet_layout: LabelmakerSheetLayout;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** Label width in mm */
  width: number;
}

export interface EntLabelTemplateEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Owner holds the value of the owner edge. */
  owner: EntUser;
}

export interface EntMaintenanceEntry {
  /** Cost holds the value of the "cost" field. */
  cost: number;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Date holds the value of the "date" field. */
  date: Date | string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the MaintenanceEntryQuery when eager-loading is set.
   */
  edges: EntMaintenanceEntryEdges;
  /** EntityID holds the value of the "entity_id" field. */
  entity_id: string;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** ScheduledDate holds the value of the "scheduled_date" field. */
  scheduled_date: Date | string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntMaintenanceEntryEdges {
  /** Entity holds the value of the entity edge. */
  entity: EntEntity;
}

export interface EntNotifier {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the NotifierQuery when eager-loading is set.
   */
  edges: EntNotifierEdges;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** ID of the ent. */
  id: string;
  /** IsActive holds the value of the "is_active" field. */
  is_active: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntNotifierEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntPasswordResetTokens {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the PasswordResetTokensQuery when eager-loading is set.
   */
  edges: EntPasswordResetTokensEdges;
  /** ExpiresAt holds the value of the "expires_at" field. */
  expires_at: string;
  /** ID of the ent. */
  id: string;
  /** Token holds the value of the "token" field. */
  token: number[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
  /** UsedAt holds the value of the "used_at" field. */
  used_at: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntPasswordResetTokensEdges {
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface EntRole {
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the RoleQuery when eager-loading is set.
   */
  edges: EntRoleEdges;
  /** ID of the ent. */
  id: string;
  /** IsSystem holds the value of the "is_system" field. */
  is_system: boolean;
  /** Key holds the value of the "key" field. */
  key: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** Permissions holds the value of the "permissions" field. */
  permissions: string[];
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntRoleEdges {
  /** GroupGrants holds the value of the group_grants edge. */
  group_grants: EntGroupRoleGrant[];
  /** Invitations holds the value of the invitations edge. */
  invitations: EntGroupInvitationToken[];
  /** Users holds the value of the users edge. */
  users: EntUser[];
}

export interface EntTag {
  /** Color holds the value of the "color" field. */
  color: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the TagQuery when eager-loading is set.
   */
  edges: EntTagEdges;
  /** Icon holds the value of the "icon" field. */
  icon: string;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntTagEdges {
  /** Children holds the value of the children edge. */
  children: EntTag[];
  /** Entities holds the value of the entities edge. */
  entities: EntEntity[];
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** Parent holds the value of the parent edge. */
  parent: EntTag;
}

export interface EntTemplateField {
  /** BooleanValue holds the value of the "boolean_value" field. */
  boolean_value: boolean;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** Description holds the value of the "description" field. */
  description: string;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the TemplateFieldQuery when eager-loading is set.
   */
  edges: EntTemplateFieldEdges;
  /** ID of the ent. */
  id: string;
  /** Name holds the value of the "name" field. */
  name: string;
  /** NumberValue holds the value of the "number_value" field. */
  number_value: number;
  /** TextValue holds the value of the "text_value" field. */
  text_value: string;
  /** TimeValue holds the value of the "time_value" field. */
  time_value: string;
  /** Type holds the value of the "type" field. */
  type: TemplatefieldType;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntTemplateFieldEdges {
  /** EntityTemplate holds the value of the entity_template edge. */
  entity_template: EntEntityTemplate;
}

export interface EntUser {
  /** ActivatedOn holds the value of the "activated_on" field. */
  activated_on: string;
  /** CreatedAt holds the value of the "created_at" field. */
  created_at: string;
  /** DefaultGroupID holds the value of the "default_group_id" field. */
  default_group_id: string;
  /** Disabled holds the value of the "disabled" field. */
  disabled: boolean;
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the UserQuery when eager-loading is set.
   */
  edges: EntUserEdges;
  /** Email holds the value of the "email" field. */
  email: string;
  /** ID of the ent. */
  id: string;
  /** IsSuperuser holds the value of the "is_superuser" field. */
  is_superuser: boolean;
  /** Name holds the value of the "name" field. */
  name: string;
  /** OidcIssuer holds the value of the "oidc_issuer" field. */
  oidc_issuer: string;
  /** OidcSubject holds the value of the "oidc_subject" field. */
  oidc_subject: string;
  /** Settings holds the value of the "settings" field. */
  settings: Record<string, any>;
  /** Superuser holds the value of the "superuser" field. */
  superuser: boolean;
  /** UpdatedAt holds the value of the "updated_at" field. */
  updated_at: string;
}

export interface EntUserEdges {
  /** APIKeys holds the value of the api_keys edge. */
  api_keys: EntAPIKey[];
  /** AuthTokens holds the value of the auth_tokens edge. */
  auth_tokens: EntAuthTokens[];
  /** FederatedCredentials holds the value of the federated_credentials edge. */
  federated_credentials: EntFederatedCredential[];
  /** Groups holds the value of the groups edge. */
  groups: EntGroup[];
  /** LabelTemplates holds the value of the label_templates edge. */
  label_templates: EntLabelTemplate[];
  /** Notifiers holds the value of the notifiers edge. */
  notifiers: EntNotifier[];
  /** PasswordResetTokens holds the value of the password_reset_tokens edge. */
  password_reset_tokens: EntPasswordResetTokens[];
  /** Roles holds the value of the roles edge. */
  roles: EntRole[];
  /** UserGroups holds the value of the user_groups edge. */
  user_groups: EntUserGroup[];
}

export interface EntUserGroup {
  /**
   * Edges holds the relations/edges for other nodes in the graph.
   * The values are being populated by the UserGroupQuery when eager-loading is set.
   */
  edges: EntUserGroupEdges;
  /** GroupID holds the value of the "group_id" field. */
  group_id: string;
  /** Role holds the value of the "role" field. */
  role: UsergroupRole;
  /** RoleID holds the value of the "role_id" field. */
  role_id: string;
  /** UserID holds the value of the "user_id" field. */
  user_id: string;
}

export interface EntUserGroupEdges {
  /** Group holds the value of the group edge. */
  group: EntGroup;
  /** User holds the value of the user edge. */
  user: EntUser;
}

export interface LabelmakerBarcodeFormatInfo {
  /** What kind of content this format supports */
  contentType: LabelmakerContentType;
  description: string;
  format: LabelmakerBarcodeFormat;
  is2D: boolean;
  /** 0 means variable/unlimited */
  maxLength: number;
  name: string;
}

export interface LabelmakerLabelPreset {
  brand: string;
  /** Whether this is continuous tape */
  continuous: boolean;
  description: string;
  /** Height in mm */
  height: number;
  key: string;
  name: string;
  /**
   * Sheet layout information (for Avery-style sheet labels)
   * If SheetLayout is set, labels are arranged on a printable sheet
   */
  sheetLayout: LabelmakerSheetLayout;
  /** Whether this supports two-color printing (black/red) */
  twoColor: boolean;
  /** Width in mm */
  width: number;
}

export interface LabelmakerQuickLabelPreset {
  brand: string;
  /** tape is cut to length */
  continuous: boolean;
  /** human-readable description */
  description: string;
  key: string;
  /** default label length in mm, 0 = automatic */
  length: number;
  /** recommended margin in mm (non-printable edge of the printer) */
  margin: number;
  name: string;
  /** label height in mm (tape width) */
  tapeWidth: number;
}

export interface LabelmakerSheetLayout {
  /**
   * Number of labels across
   * @min 1
   * @max 50
   */
  columns: number;
  /**
   * Horizontal gap between labels in mm
   * @min 0
   * @max 500
   */
  gutterH: number;
  /**
   * Vertical gap between labels in mm
   * @min 0
   * @max 500
   */
  gutterV: number;
  /**
   * Left margin in mm
   * @min 0
   * @max 500
   */
  marginLeft: number;
  /**
   * Top margin in mm
   * @min 0
   * @max 500
   */
  marginTop: number;
  /**
   * Sheet height in mm (e.g., 279.4 for Letter, 297 for A4)
   * @max 1000
   */
  pageHeight: number;
  /**
   * Sheet width in mm (e.g., 215.9 for Letter, 210 for A4)
   * @max 1000
   */
  pageWidth: number;
  /**
   * Number of labels down
   * @min 1
   * @max 100
   */
  rows: number;
}

export interface PermissionsDefinition {
  group: string;
  key: PermissionsPermission;
  scope: PermissionsScope;
}

export interface APIKeyCreate {
  expiresAt?: string | null;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
}

export interface APIKeyCreatedOut {
  createdAt: Date | string;
  expiresAt?: string | null;
  id: string;
  lastUsedAt?: string | null;
  name: string;
  token: string;
  userId: string;
}

export interface APIKeyOut {
  createdAt: Date | string;
  expiresAt?: string | null;
  id: string;
  lastUsedAt?: string | null;
  name: string;
  userId: string;
}

export interface AdminUserCollection {
  id: string;
  name: string;
  role: RoleSummary;
}

export interface AdminUserOut {
  collections: AdminUserCollection[];
  createdAt: Date | string;
  disabled: boolean;
  email: string;
  hasPassword: boolean;
  id: string;
  isOidc: boolean;
  name: string;
  roles: RoleSummary[];
}

export interface BarcodeProduct {
  barcode: string;
  imageBase64: string;
  imageURL: string;
  item: EntityCreate;
  manufacturer: string;
  /** Identifications */
  modelNumber: string;
  /** Extras */
  notes: string;
  search_engine_name: string;
}

export interface CollectionMember {
  disabled: boolean;
  email: string;
  id: string;
  isOwner: boolean;
  name: string;
  role: RoleSummary;
}

export interface CollectionRoleGrant {
  createdAt: Date | string;
  id: string;
  role: RoleSummary;
}

export interface DuplicateOptions {
  copyAttachments: boolean;
  copyCustomFields: boolean;
  copyMaintenance: boolean;
  copyPrefix: string;
}

export interface EntityCreate {
  /** @maxLength 1000 */
  description: string;
  entityTypeId?: string | null;
  /** Only needed when ParentID is another item and this lives elsewhere (#1688). */
  locationId?: string | null;
  /** @maxLength 255 */
  manufacturer?: string | null;
  /**
   * Identifications — optional at create time; populated e.g. by the
   * barcode product-search import flow (#1578).
   * @maxLength 255
   */
  modelNumber?: string | null;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  parentId?: string | null;
  quantity: number;
  /** Edges */
  tagIds: string[];
}

export interface EntityFieldData {
  booleanValue: boolean;
  id: string;
  name: string;
  numberValue: number;
  textValue: string;
  type: string;
}

export interface EntityListResult {
  items: EntitySummary[];
  page: number;
  pageSize: number;
  total: number;
  totalPrice: number;
}

export interface EntityOut {
  archived: boolean;
  /** @example "0" */
  assetId: string;
  attachments: ItemAttachment[];
  /** Container-specific fields (for entities whose entity_type.is_location = true) */
  children: EntitySummary[];
  createdAt: Date | string;
  description: string;
  entityType?: EntityTypeSummary | null;
  fields: EntityFieldData[];
  id: string;
  imageId?: string | null;
  insured: boolean;
  /** Container-specific (populated when querying locations) */
  itemCount: number;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Location is resolved: this entity's own location, else the nearest
   * location ancestor. Read-only — write via LocationID.
   */
  location?: EntitySummary | null;
  /**
   * LocationID is set only when this entity has its own location, nil when
   * inherited. Same name as the EntityUpdate field so a GET/PUT round trip
   * doesn't pin an inherited location or drop an explicit one.
   */
  locationId?: string | null;
  manufacturer: string;
  modelNumber: string;
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  parent?: EntitySummary | null;
  /** Purchase */
  purchaseDate: Date | string;
  purchaseFrom: string;
  purchasePrice: number;
  quantity: number;
  serialNumber: string;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice: number;
  soldTo: string;
  syncChildEntityLocations: boolean;
  tags: TagSummary[];
  thumbnailId?: string | null;
  totalPrice: number;
  updatedAt: Date | string;
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface EntityPatch {
  entityTypeId?: string | null;
  id: string;
  locationId?: string | null;
  parentId?: string | null;
  quantity?: number | null;
  tagIds?: string[] | null;
}

export interface EntityPath {
  id: string;
  name: string;
  type: EntityPathType;
}

export interface EntitySummary {
  archived: boolean;
  /** @example "0" */
  assetId: string;
  createdAt: Date | string;
  description: string;
  entityType?: EntityTypeSummary | null;
  id: string;
  imageId?: string | null;
  insured: boolean;
  /** Container-specific (populated when querying locations) */
  itemCount: number;
  /**
   * Location is set only when this entity has its own location, i.e. it is
   * stored somewhere other than its parent item. Unlike EntityOut.Location
   * it is not resolved, which would cost an ancestor walk per row.
   */
  location?: EntitySummary | null;
  name: string;
  /** Edges */
  parent?: EntitySummary | null;
  purchasePrice: number;
  quantity: number;
  /** Sale details */
  soldDate: Date | string;
  tags: TagSummary[];
  thumbnailId?: string | null;
  updatedAt: Date | string;
}

export interface EntityTemplateCreate {
  /** @maxLength 1000 */
  defaultDescription?: string | null;
  defaultInsured: boolean;
  defaultLifetimeWarranty: boolean;
  /** Default location and tags */
  defaultLocationId?: string | null;
  /** @maxLength 255 */
  defaultManufacturer?: string | null;
  /** @maxLength 255 */
  defaultModelNumber?: string | null;
  /** @maxLength 255 */
  defaultName?: string | null;
  /** Default values for entities */
  defaultQuantity?: number | null;
  defaultTagIds?: string[] | null;
  /** @maxLength 1000 */
  defaultWarrantyDetails?: string | null;
  /** @maxLength 1000 */
  description: string;
  /** Custom fields */
  fields: TemplateField[];
  includePurchaseFields: boolean;
  includeSoldFields: boolean;
  /** Metadata flags */
  includeWarrantyFields: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /** @maxLength 1000 */
  notes: string;
}

export interface EntityTemplateOut {
  createdAt: Date | string;
  defaultDescription: string;
  defaultInsured: boolean;
  defaultLifetimeWarranty: boolean;
  /** Default location and tags */
  defaultLocation: TemplateLocationSummary;
  defaultManufacturer: string;
  defaultModelNumber: string;
  defaultName: string;
  /** Default values for entities */
  defaultQuantity: number;
  defaultTags: TemplateTagSummary[];
  defaultWarrantyDetails: string;
  description: string;
  /** Custom fields */
  fields: TemplateField[];
  id: string;
  includePurchaseFields: boolean;
  includeSoldFields: boolean;
  /** Metadata flags */
  includeWarrantyFields: boolean;
  name: string;
  notes: string;
  updatedAt: Date | string;
}

export interface EntityTemplateSummary {
  createdAt: Date | string;
  description: string;
  id: string;
  name: string;
  updatedAt: Date | string;
}

export interface EntityTemplateUpdate {
  /** @maxLength 1000 */
  defaultDescription?: string | null;
  defaultInsured: boolean;
  defaultLifetimeWarranty: boolean;
  /** Default location and tags */
  defaultLocationId?: string | null;
  /** @maxLength 255 */
  defaultManufacturer?: string | null;
  /** @maxLength 255 */
  defaultModelNumber?: string | null;
  /** @maxLength 255 */
  defaultName?: string | null;
  /** Default values for entities */
  defaultQuantity?: number | null;
  defaultTagIds?: string[] | null;
  /** @maxLength 1000 */
  defaultWarrantyDetails?: string | null;
  /** @maxLength 1000 */
  description: string;
  /** Custom fields */
  fields: TemplateField[];
  id: string;
  includePurchaseFields: boolean;
  includeSoldFields: boolean;
  /** Metadata flags */
  includeWarrantyFields: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /** @maxLength 1000 */
  notes: string;
}

export interface EntityTypeCreate {
  defaultTemplateId: string;
  icon: string;
  isLocation: boolean;
  name: string;
}

export interface EntityTypeSummary {
  createdAt: Date | string;
  defaultTemplate: EntityTemplateSummary;
  defaultTemplateId: string;
  description: string;
  icon: string;
  id: string;
  isLocation: boolean;
  name: string;
  updatedAt: Date | string;
}

export interface EntityTypeUpdate {
  defaultTemplateId: string;
  icon: string;
  id: string;
  isLocation: boolean;
  name: string;
}

export interface EntityUpdate {
  archived: boolean;
  assetId: string;
  /** @maxLength 1000 */
  description: string;
  entityTypeId?: string | null;
  fields: EntityFieldData[];
  id: string;
  insured: boolean;
  /** Warranty */
  lifetimeWarranty: boolean;
  /**
   * Only needed when ParentID is another item and this lives elsewhere (#1688).
   * Otherwise ParentID carries the location. See resolveLocationOverride.
   */
  locationId?: string | null;
  manufacturer: string;
  modelNumber: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /** Extras */
  notes: string;
  notifyWarrantyExpiration: boolean;
  parentId?: string | null;
  /** Purchase */
  purchaseDate: Date | string;
  /** @maxLength 255 */
  purchaseFrom: string;
  purchasePrice?: number | null;
  quantity: number;
  /** Identifications */
  serialNumber: string;
  /** Sold */
  soldDate: Date | string;
  soldNotes: string;
  soldPrice?: number | null;
  /** @maxLength 255 */
  soldTo: string;
  syncChildEntityLocations: boolean;
  /** Edges */
  tagIds: string[];
  warrantyDetails: string;
  warrantyExpires: Date | string;
}

export interface ExportOut {
  artifactPath: string;
  createdAt: Date | string;
  error: string;
  groupId: string;
  id: string;
  /**
   * Kind is "export" for server-produced backup artifacts, "import" for
   * user-uploaded restore zips. The lifecycle fields below behave the
   * same for both.
   */
  kind: string;
  progress: number;
  sizeBytes: number;
  status: string;
  updatedAt: Date | string;
}

export interface FederatedCredentialCreate {
  /**
   * @minLength 1
   * @maxLength 1024
   */
  audience: string;
  /**
   * ClaimConditions are extra claims the token must carry, each compared
   * exactly against its string value, e.g. {"environment": "production"}.
   */
  claimConditions: Record<string, string>;
  /**
   * @minLength 1
   * @maxLength 2048
   */
  issuer: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @minLength 1
   * @maxLength 1024
   */
  subject: string;
}

export interface FederatedCredentialOut {
  audience: string;
  claimConditions: Record<string, string>;
  createdAt: Date | string;
  id: string;
  issuer: string;
  lastUsedAt?: string | null;
  name: string;
  subject: string;
  userId: string;
}

export interface Group {
  createdAt: Date | string;
  currency: string;
  id: string;
  /** LabelBaseURL is the base of links encoded in QR labels ("" = server default). */
  labelBaseUrl: string;
  name: string;
  /**
   * Permissions are the acting user's collection permissions; only set
   * by endpoints that resolve them.
   */
  permissions: string[];
  updatedAt: Date | string;
}

export interface GroupInvitation {
  expiresAt: Date | string;
  group: Group;
  id: string;
  role: RoleSummary;
  uses: number;
}

export interface GroupStatistics {
  totalItemPrice: number;
  totalItems: number;
  totalLocations: number;
  totalTags: number;
  totalUsers: number;
  totalWithWarranty: number;
}

export interface GroupUpdate {
  currency: string;
  /** LabelBaseURL, when present, replaces the collection's QR label base URL. */
  labelBaseUrl?: string | null;
  name: string;
}

export interface ItemAttachment {
  createdAt: Date | string;
  id: string;
  mimeType: string;
  path: string;
  primary: boolean;
  thumbnail: EntAttachment;
  title: string;
  type: string;
  updatedAt: Date | string;
}

export interface ItemAttachmentUpdate {
  primary: boolean;
  title: string;
  type: string;
}

export interface LabelTemplateCreate {
  canvasData: Record<string, any>;
  /** @maxLength 1000 */
  description: string;
  /**
   * @min 72
   * @max 1200
   */
  dpi: number;
  /** @max 1000 */
  height: number;
  isShared: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @min -50
   * @max 50
   */
  offsetX: number;
  /**
   * @min -50
   * @max 50
   */
  offsetY: number;
  outputFormat: "png" | "pdf";
  preset?: string | null;
  /** SheetLayout overrides the preset's page layout; null follows the preset */
  sheetLayout?: LabelmakerSheetLayout | null;
  /** @max 1000 */
  width: number;
}

export interface LabelTemplateOut {
  canvasData: Record<string, any>;
  createdAt: Date | string;
  description: string;
  dpi: number;
  height: number;
  id: string;
  isOwner: boolean;
  isShared: boolean;
  name: string;
  offsetX: number;
  offsetY: number;
  outputFormat: string;
  ownerId: string;
  preset: string;
  sheetLayout?: LabelmakerSheetLayout | null;
  updatedAt: Date | string;
  width: number;
}

export interface LabelTemplateSummary {
  createdAt: Date | string;
  description: string;
  height: number;
  id: string;
  isOwner: boolean;
  isShared: boolean;
  name: string;
  preset: string;
  /** SheetLayout is the template's own page layout, null when it follows the preset */
  sheetLayout?: LabelmakerSheetLayout | null;
  updatedAt: Date | string;
  width: number;
}

export interface LabelTemplateUpdate {
  canvasData: Record<string, any>;
  /** @maxLength 1000 */
  description: string;
  /**
   * @min 72
   * @max 1200
   */
  dpi: number;
  /** @max 1000 */
  height: number;
  id: string;
  isShared: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @min -50
   * @max 50
   */
  offsetX: number;
  /**
   * @min -50
   * @max 50
   */
  offsetY: number;
  outputFormat: "png" | "pdf";
  preset?: string | null;
  /** SheetLayout overrides the preset's page layout; null follows the preset */
  sheetLayout?: LabelmakerSheetLayout | null;
  /** @max 1000 */
  width: number;
}

export interface MaintenanceEntry {
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  id: string;
  name: string;
  scheduledDate: Date | string;
}

export interface MaintenanceEntryCreate {
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  name: string;
  scheduledDate: Date | string;
}

export interface MaintenanceEntryUpdate {
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  name: string;
  scheduledDate: Date | string;
}

export interface MaintenanceEntryWithDetails {
  completedDate: Date | string;
  /** @example "0" */
  cost: string;
  description: string;
  id: string;
  itemID: string;
  itemName: string;
  name: string;
  scheduledDate: Date | string;
}

export interface NotifierCreate {
  isActive: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  url: string;
}

export interface NotifierOut {
  createdAt: Date | string;
  groupId: string;
  id: string;
  isActive: boolean;
  name: string;
  updatedAt: Date | string;
  url: string;
  userId: string;
}

export interface NotifierUpdate {
  isActive: boolean;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  url?: string | null;
}

export interface PaginationResultEntitySummary {
  items: EntitySummary[];
  page: number;
  pageSize: number;
  total: number;
}

export interface RoleCreate {
  /** @maxLength 1000 */
  description: string;
  /**
   * @minLength 1
   * @maxLength 100
   */
  name: string;
  permissions: string[];
}

export interface RoleOut {
  createdAt: Date | string;
  description: string;
  id: string;
  isSystem: boolean;
  key: string;
  name: string;
  permissions: string[];
  updatedAt: Date | string;
  userCount: number;
}

export interface RoleSummary {
  id: string;
  key: string;
  name: string;
}

export interface RoleUpdate {
  /** @maxLength 1000 */
  description: string;
  /**
   * @minLength 1
   * @maxLength 100
   */
  name: string;
  permissions: string[];
}

export interface TagCreate {
  color: string;
  /** @maxLength 1000 */
  description: string;
  /** @maxLength 255 */
  icon: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  parentId?: string | null;
}

export interface TagOut {
  children: TagSummary[];
  color: string;
  createdAt: Date | string;
  description: string;
  icon: string;
  id: string;
  name: string;
  parent?: TagSummary | null;
  parentId?: string | null;
  updatedAt: Date | string;
}

export interface TagSummary {
  color: string;
  createdAt: Date | string;
  description: string;
  icon: string;
  id: string;
  name: string;
  parentId?: string | null;
  updatedAt: Date | string;
}

export interface TagUpdate {
  color: string;
  /** @maxLength 1000 */
  description: string;
  /** @maxLength 255 */
  icon: string;
  id: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  parentId?: string | null;
}

export interface TemplateField {
  booleanValue?: boolean | null;
  id: string;
  name: string;
  numberValue?: number | null;
  textValue: string;
  timeValue?: string | null;
  type: string;
}

export interface TemplateLocationSummary {
  id: string;
  name: string;
}

export interface TemplateTagSummary {
  id: string;
  name: string;
}

export interface TotalsByOrganizer {
  id: string;
  name: string;
  total: number;
}

export interface TreeItem {
  children: TreeItem[];
  id: string;
  name: string;
  type: string;
}

export interface UserOut {
  defaultGroupId: string;
  disabled: boolean;
  email: string;
  groupIds: string[];
  hasPassword: boolean;
  id: string;
  isSuperuser: boolean;
  name: string;
  oidcIssuer: string;
  oidcSubject: string;
  /** Permissions are the user's global permissions; set by /users/self. */
  permissions: string[];
}

export interface UserUpdate {
  email: string;
  name: string;
}

export interface ValueOverTime {
  end: string;
  entries: ValueOverTimeEntry[];
  start: string;
  valueAtEnd: number;
  valueAtStart: number;
}

export interface ValueOverTimeEntry {
  date: Date | string;
  name: string;
  value: number;
}

export interface AdminMembership {
  collectionId: string;
  roleId: string;
}

export interface AdminUserInvite {
  collections: AdminMembership[];
  /** @maxLength 255 */
  email: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  /**
   * @minLength 6
   * @maxLength 255
   */
  password: string;
  roleIds: string[];
  sendEmail: boolean;
}

export interface AdminUserInviteOut {
  emailSent: boolean;
  expiresAt: Date | string;
  inviteUrl: string;
  user: AdminUserOut;
}

export interface AdminUserUpdate {
  collections: AdminMembership[];
  disabled: boolean;
  /** @maxLength 255 */
  email: string;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  roleIds: string[];
}

export interface Latest {
  date: Date | string;
  version: string;
}

export interface UserRegistration {
  email: string;
  name: string;
  password: string;
  token: string;
}

export interface WorkloadIdentityConfigOut {
  allowedIssuers: string[];
  enabled: boolean;
  /** MaxTokenLifetimeSeconds is the longest an exchanged token can live. */
  maxTokenLifetimeSeconds: number;
}

export interface APISummary {
  allowRegistration: boolean;
  build: Build;
  demo: boolean;
  health: boolean;
  labelPrinting: boolean;
  latest: Latest;
  message: string;
  oidc: OIDCStatus;
  telemetry: TelemetryStatus;
  title: string;
  versions: string[];
}

export interface ActionAmountResult {
  completed: number;
}

export interface Build {
  buildTime: string;
  commit: string;
  version: string;
}

export interface ChangePassword {
  current: string;
  new: string;
}

export interface CreateRequest {
  name: string;
}

export interface EntityTemplateCreateItemRequest {
  /** @maxLength 1000 */
  description: string;
  /**
   * EntityTypeID is the entity type selected by the user. When set it takes
   * precedence; when empty the repository falls back to the group's default.
   */
  entityTypeId: string;
  locationId?: string | null;
  /**
   * @minLength 1
   * @maxLength 255
   */
  name: string;
  parentId: string;
  quantity: number;
  tagIds: string[];
}

export interface ForgotPasswordRequest {
  /** @example "user@example.com" */
  email: string;
}

export interface GroupAcceptInvitationResponse {
  id: string;
  name: string;
}

export interface GroupInvitation {
  expiresAt: Date | string;
  id: string;
  token: string;
  uses: number;
}

export interface GroupInvitationCreate {
  expiresAt: Date | string;
  /** RoleID is the membership role new members get (default: User). */
  roleId: string;
  /**
   * @min 1
   * @max 100
   */
  uses: number;
}

export interface GroupMemberAdd {
  roleId: string;
  userId: string;
}

export interface GroupMemberUpdate {
  roleId: string;
}

export interface GroupRoleGrantCreate {
  roleId: string;
}

export interface LabelPrintItem {
  id: string;
  /** Number of copies for this item */
  quantity: number;
}

export interface LabelPrintLocation {
  id: string;
  /** Number of copies for this location */
  quantity: number;
}

export interface LabelTemplatePrintLocationsRequest {
  /** Default copies per label */
  copies: number;
  /** Simple list (1 copy each) */
  locationIds: string[];
  /** Locations with individual quantities */
  locations: LabelPrintLocation[];
}

export interface LabelTemplatePrintRequest {
  /** Default copies per label (used if item.quantity is 0) */
  copies: number;
  /** Simple list (1 copy each) - for backward compatibility */
  itemIds: string[];
  /** Items with individual quantities */
  items: LabelPrintItem[];
}

export interface LabelTemplatePrintResponse {
  labelCount: number;
  message: string;
  success: boolean;
}

export interface LabelTemplateRenderAssetsRequest {
  /** @min 1 */
  endAssetId: number;
  /** "png" or "pdf", defaults to "pdf" */
  format: string;
  /** "Letter" or "A4" for PDF */
  pageSize: string;
  /** Draw light borders around labels for cutting */
  showCutGuides: boolean;
  /**
   * Empty slots before the first label, for partly used sheets
   * @min 0
   * @max 1000
   */
  skipLabels: number;
  /** @min 1 */
  startAssetId: number;
}

export interface LabelTemplateRenderLocationsRequest {
  /** "png" or "pdf", defaults to "png" */
  format: string;
  /** @minItems 1 */
  locationIds: string[];
  /** "Letter", "A4", or "Custom" for PDF */
  pageSize: string;
  /** Draw light borders around labels for cutting */
  showCutGuides: boolean;
  /** Leave this many positions empty on the first sheet */
  skipLabels: number;
}

export interface LabelTemplateRenderRequest {
  /** Optional: canvas data for live preview (overrides saved template) */
  canvasData: string;
  /** "png" or "pdf", defaults to "png" */
  format: string;
  /** @minItems 1 */
  itemIds: string[];
  /** "Letter", "A4", or "Custom" for PDF */
  pageSize: string;
  /** Draw light borders around labels for cutting */
  showCutGuides: boolean;
  /** Leave this many positions empty on the first sheet */
  skipLabels: number;
}

export interface LoginForm {
  /** @example "admin" */
  password: string;
  stayLoggedIn: boolean;
  /** @example "admin@admin.com" */
  username: string;
}

export interface OIDCLinkStartOut {
  authUrl: string;
}

export interface OIDCPasswordConfirm {
  password: string;
}

export interface OIDCStatus {
  allowLocal: boolean;
  autoRedirect: boolean;
  buttonText: string;
  enabled: boolean;
  initialized: boolean;
}

export interface QuickLabelOut {
  assetId: string;
  entityId: string;
  height: number;
  name: string;
  svg: string;
  url: string;
  width: number;
}

export interface QuickLabelPreviewOut {
  baseUrl: string;
  labels: QuickLabelOut[];
}

export interface QuickLabelRequest {
  /**
   * BaseURL overrides the collection's QR base URL for this request.
   * @maxLength 255
   */
  baseUrl: string;
  /** Compact upper-cases the link so the QR code can use alphanumeric mode. */
  compact: boolean;
  /**
   * @min 1
   * @max 50
   */
  copies: number;
  /**
   * @min 72
   * @max 1200
   */
  dpi: number;
  /**
   * @maxItems 500
   * @minItems 1
   */
  entityIds: string[];
  /** ErrorCorrection is L, M, Q or H. */
  errorCorrection: "L" | "M" | "Q" | "H";
  /**
   * @min 0
   * @max 72
   */
  fontSize: number;
  /** Format is json (SVG markup for preview and printing), svg, png or pdf. */
  format: "json" | "svg" | "png" | "pdf";
  /**
   * Height is the tape width / label height in mm.
   * @min 0
   * @max 200
   */
  height: number;
  /** Margin in mm; negative uses the preset's margin. */
  margin?: number | null;
  /**
   * @min 0
   * @max 500
   */
  maxLength: number;
  /**
   * Preset is a tape key from /labels/quick/presets; it supplies height
   * and margin unless they are given explicitly.
   */
  preset: string;
  /**
   * QRSize is the QR edge length in mm; 0 fills the printable height.
   * @min 0
   * @max 200
   */
  qrSize: number;
  /**
   * @min 0
   * @max 4
   */
  quietZone: number;
  showAssetId: boolean;
  showName: boolean;
  /**
   * Width is the label length in mm; 0 sizes each label to its content.
   * @min 0
   * @max 500
   */
  width: number;
}

export interface ResetPasswordRequest {
  /** @minLength 6 */
  password: string;
  /** @minLength 20 */
  token: string;
}

export interface ResultsRepoExportOut {
  items: ExportOut[];
}

export interface TelemetryStatus {
  enabled: boolean;
}

export interface TokenExchangeResponse {
  access_token: string;
  expires_in: number;
  issued_token_type: string;
  token_type: string;
}

export interface TokenResponse {
  attachmentToken: string;
  expiresAt: Date | string;
  token: string;
}

export interface WipeInventoryOptions {
  wipeLocations: boolean;
  wipeMaintenance: boolean;
  wipeTags: boolean;
}

export interface Wrapped {
  item: any;
}

export interface ExternalAttachmentRequest {
  attachment_type: string;
  external_id: string;
  source_type: string;
  title: string;
}

export interface ValidateErrorResponse {
  error: string;
  fields: string;
}
