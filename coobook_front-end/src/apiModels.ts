import { z } from "zod";

// What the server sends, one schema per reply. The types come from the schemas,
// so the check and the type can't disagree. Read replies with `readReply` from
// shared/reply.ts. Fields the schema doesn't name are dropped.

const id = z.string().min(1);
const count = z.int().nonnegative();
const pageOf = <Item extends z.ZodType>(item: Item) =>
  z.object({ items: z.array(item), total: count, limit: z.int().min(1).max(100), offset: count });

// People and sign-in

export const authenticatedUserSchema = z.object({
  id: z.string(),
  email: z.string(),
  display_name: z.string(),
  is_admin: z.boolean(),
});
export type AuthenticatedUser = z.infer<typeof authenticatedUserSchema>;

export const adminUserSchema = authenticatedUserSchema.extend({ created_at: z.string() });
export type AdminUser = z.infer<typeof adminUserSchema>;

export const instanceAuthoritySchema = z.object({
  is_instance_owner: z.boolean(),
  is_admin: z.boolean(),
  owner_claimed: z.boolean(),
  can_manage_instance_roles: z.boolean(),
  can_manage_instance_settings: z.boolean().optional(),
});
export type InstanceAuthority = z.infer<typeof instanceAuthoritySchema>;

export const ownerTransferListSchema = z.object({
  transfers: z.array(z.object({
    id: z.string(),
    direction: z.enum(["incoming", "outgoing"]),
    state: z.literal("pending"),
    created_at: z.string(),
    expires_at: z.string(),
    counterparty_display_name: z.string(),
  })),
});
export type OwnerTransfer = z.infer<typeof ownerTransferListSchema>["transfers"][number];

export const passkeySchema = z.object({
  id: z.string(),
  name: z.string(),
  created_at: z.string(),
  last_used_at: z.string().nullish(),
});
export type Passkey = z.infer<typeof passkeySchema>;

export const browserSessionSchema = z.object({
  id: z.string(),
  current: z.boolean(),
  user_agent: z.string().nullish(),
  created_at: z.string(),
  expires_at: z.string(),
});
export type BrowserSession = z.infer<typeof browserSessionSchema>;

const registrationPolicySchema = z.enum(["invite_only", "open", "disabled"]);
export type RegistrationPolicy = z.infer<typeof registrationPolicySchema>;
export type AnonymousHomePreset = "library_first" | "discovery_first";

export const adminSettingsSchema = z.object({
  // The settings page switches these three off when it doesn't recognise them.
  anonymous_home_preset: z.string().optional().catch(undefined),
  site_name: z.string().optional().catch(undefined),
  palette: z.string().optional().catch(undefined),
  public_instance: z.boolean(),
  courses_enabled: z.boolean(),
  registration_policy: registrationPolicySchema,
  revision_retention_days: count,
  audit_retention_days: count,
  federation_enabled: z.boolean(),
  federation_origin: z.string(),
  public_cookbooks: count,
  public_recipes: count,
  public_courses: count,
});
export type AdminSettingsModel = z.infer<typeof adminSettingsSchema>;

export const auditLogEntrySchema = z.object({
  id: z.string(),
  actor_name: z.string(),
  action: z.string(),
  resource_type: z.string(),
  resource_id: z.string().optional(),
  created_at: z.string(),
  response_status: z.int(),
});
export type AuditLogEntry = z.infer<typeof auditLogEntrySchema>;

export const adminInvitationSchema = z.object({
  id: z.string(),
  email: z.string(),
  expires_at: z.string(),
});
export type AdminInvitation = z.infer<typeof adminInvitationSchema>;

export const adminInvitationCreatedSchema = z.object({
  id: z.string(),
  email: z.string(),
  token: z.string(),
});

// Creator credits

const creatorAttributionRoleSchema = z.enum(["creator", "contributor", "adapter"]);
export const creatorAttributionSchema = z.discriminatedUnion("subject_kind", [
  z.object({
    subject_kind: z.literal("local"),
    profile: z.object({
      id: z.string().refine((value) => value.trim() !== ""),
      public_name: z.string(),
      visibility: z.enum(["private", "instance"]),
    }),
    role: creatorAttributionRoleSchema,
    provenance: z.string(),
  }),
  z.object({
    subject_kind: z.literal("external_claim"),
    name_claim: z.string().optional(),
    role: creatorAttributionRoleSchema,
    provenance: z.string(),
  }),
]);
export type CreatorAttribution = z.infer<typeof creatorAttributionSchema>;
const creatorAttributions = z.array(creatorAttributionSchema).optional();

// Recipes

const recipeStepSchema = z.object({
  text: z.string(),
  /** Missing when the writer gave no time for this step. */
  minutes: z.number().optional(),
  /** The cook can walk away during this step. */
  hands_off: z.boolean().optional(),
});
export type RecipeStep = z.infer<typeof recipeStepSchema>;

const recipeIngredientSchema = z.object({
  name: z.string(),
  quantity: z.string().optional(),
  notes: z.string().optional(),
});
export type RecipeIngredient = z.infer<typeof recipeIngredientSchema>;

// The server sends null for a list that was never filled in.
const listOf = <Item extends z.ZodType>(item: Item) =>
  z.array(item).nullable().transform((items) => items ?? []);

const publicRecipeContentSchema = z.object({
  title: z.string(),
  description: z.string(),
  ingredients: listOf(recipeIngredientSchema),
  steps: listOf(recipeStepSchema),
  servings: count,
  prep_time_minutes: count,
  cook_time_minutes: count,
  tags: listOf(z.string()),
});
export type PublicRecipeContent = z.infer<typeof publicRecipeContentSchema>;

export const publicRecipeDetailSchema = publicRecipeContentSchema.extend({
  id,
  creator_name: z.string(),
  version: count,
  created_at: z.string(),
  updated_at: z.string(),
  image: z.string().optional(),
});
export type PublicRecipeDetail = z.infer<typeof publicRecipeDetailSchema>;

export const publicCookbookRecipeSchema = publicRecipeDetailSchema.extend({
  visibility: z.literal("public"),
});
export type PublicCookbookRecipe = z.infer<typeof publicCookbookRecipeSchema>;

export const recipeSchema = publicRecipeDetailSchema.extend({
  owner_id: id.optional(),
  creator_attributions: creatorAttributions,
  source_recipe_id: z.string().optional(),
  visibility: z.enum(["private", "unlisted", "public"]),
  edit_policy: z.string().optional(),
  can_edit: z.boolean(),
  can_delete: z.boolean(),
  can_manage_sharing: z.boolean().optional(),
  cookbook_ids: z.array(z.string()).optional(),
  deleted_at: z.string().optional(),
});
export type Recipe = z.infer<typeof recipeSchema>;

export const trashedRecipeSchema = recipeSchema.extend({ deleted_at: z.string() });
export type TrashedRecipe = z.infer<typeof trashedRecipeSchema>;

export const recipeImageSchema = z.object({ image: z.string(), version: count });

export const recipeRevisionSchema = z.object({
  id: z.string(),
  version: count,
  title: z.string(),
  editor_name: z.string(),
  created_at: z.string(),
});
export type RecipeRevision = z.infer<typeof recipeRevisionSchema>;

export const recipeRevisionDiffSchema = z.object({
  from_version: count,
  to_version: count,
  changes: z.record(z.string(), z.object({ before: z.unknown(), after: z.unknown() })),
});
export type RecipeRevisionDiff = z.infer<typeof recipeRevisionDiffSchema>;

const publicationStateSchema = z.enum(["unpublished", "published", "withdrawn"]);
export type PublicationState = z.infer<typeof publicationStateSchema>;
const federationModeSchema = z.enum(["off", "followers"]);
export type FederationMode = z.infer<typeof federationModeSchema>;

export const recipePublicationSchema = z.object({
  recipe_id: z.string(),
  publication_state: publicationStateSchema,
  federation_mode: federationModeSchema,
  index_eligible: z.literal(false),
  updated_by: z.string().nullable(),
  updated_at: z.string(),
  published_at: z.string().nullable(),
  visibility: recipeSchema.shape.visibility,
  public_instance: z.boolean(),
  federation_enabled: z.boolean(),
  federation_origin: z.string(),
});
export type RecipePublicationView = z.infer<typeof recipePublicationSchema>;

// Cookbooks

export const cookbookSchema = z.object({
  id,
  title: z.string(),
  description: z.string(),
  visibility: z.enum(["private", "unlisted", "public"]),
  owner_id: id,
  owner_name: z.string().optional(),
  can_add_recipes: z.boolean().optional(),
  creator_attributions: creatorAttributions,
  recipe_count: count.optional(),
  created_at: z.string().optional(),
  updated_at: z.string().optional(),
});
export type Cookbook = z.infer<typeof cookbookSchema>;

export const publicCookbookSchema = z.object({
  id: z.string(),
  title: z.string(),
  description: z.string(),
  recipe_count: count,
  created_at: z.string(),
  updated_at: z.string(),
});
export type PublicCookbook = z.infer<typeof publicCookbookSchema>;

export const cookbookMemberSchema = z.object({
  user_id: z.string(),
  display_name: z.string(),
  email: z.string(),
  role: z.enum(["owner", "editor", "viewer"]),
});
export type CookbookMember = z.infer<typeof cookbookMemberSchema>;

export const cookbookInvitationSchema = z.object({
  id: z.string(),
  email: z.string(),
  role: z.enum(["editor", "viewer"]),
  expires_at: z.string(),
});
export type CookbookInvitation = z.infer<typeof cookbookInvitationSchema>;

export const cookbookInvitationCreatedSchema = cookbookInvitationSchema.extend({ token: z.string() });

// Cookbooks followed on other sites

const followedRecipeSummarySchema = z.object({
  id: z.string(),
  title: z.string(),
  creator_name: z.string(),
  prep_time_minutes: count,
  cook_time_minutes: count,
  step_count: count,
  image: z.string().optional(),
  news: z.enum(["new", "changed"]).optional(),
});
export type FollowedRecipeSummary = z.infer<typeof followedRecipeSummarySchema>;

export const followedCookbookSchema = z.object({
  id: z.string(),
  title: z.string(),
  description: z.string(),
  site_name: z.string(),
  site_host: z.string(),
  source_url: z.string(),
  state: z.enum(["ok", "unreachable", "withdrawn"]),
  recipe_count: count,
  offered_recipe_count: count,
  news_count: count,
  last_read_at: z.string(),
  recipes: z.array(followedRecipeSummarySchema).optional(),
});
export type FollowedCookbook = z.infer<typeof followedCookbookSchema>;

export const followedCookbookListSchema = z.object({
  can_manage: z.boolean(),
  cookbooks: z.array(followedCookbookSchema),
});
export type FollowedCookbookList = z.infer<typeof followedCookbookListSchema>;

// Courses

export const courseSchema = z.object({
  id,
  title: z.string(),
  owner_id: id.optional(),
  owner_name: z.string(),
  description: z.string(),
  visibility: z.enum(["private", "public"]),
  lesson_count: count,
  created_at: z.string(),
  updated_at: z.string(),
  creator_name: z.string().optional(),
  creator_attributions: creatorAttributions,
});
export type Course = z.infer<typeof courseSchema>;

export const courseLessonSchema = z.object({
  id: z.string(),
  course_id: z.string(),
  title: z.string(),
  content: z.string(),
  recipe_id: z.string().optional(),
  position: count,
  created_at: z.string(),
  updated_at: z.string(),
});
export type CourseLesson = z.infer<typeof courseLessonSchema>;

// Menus. Only the owner sees these, so anything unexpected is refused.

const menuID = z.string().regex(/^[a-f0-9]{32}$/);
const timestamp = z.string().refine((value) => Number.isFinite(Date.parse(value)));
const menuEntryFields = {
  id: menuID,
  position: count,
  label: z.string().max(320),
  note: z.string().max(8000),
  serving_note: z.string().max(640),
};
const menuEntrySchema = z.discriminatedUnion("available", [
  z.strictObject({
    ...menuEntryFields,
    available: z.literal(true),
    recipe: z.strictObject({ id: menuID, title: z.string().max(640).refine((title) => title.trim() !== "") }),
  }),
  z.strictObject({ ...menuEntryFields, available: z.literal(false) }),
]);
export type MenuEntryView = z.infer<typeof menuEntrySchema>;
export type MenuEntry = Extract<MenuEntryView, { available: true }>;

export const privateMenuSchema = z.object({
  id: menuID,
  title: z.string().max(640).refine((title) => title.trim() !== ""),
  note: z.string().max(16_000),
  creator_name: z.string().max(320).optional(),
  version: z.int().positive(),
  created_at: timestamp,
  updated_at: timestamp,
  creator_attributions: creatorAttributions,
  entries: z.array(menuEntrySchema).max(64)
    .refine((entries) => entries.every((entry, index) => entry.position === index), "entries are out of order")
    .refine((entries) => new Set(entries.map((entry) => entry.id)).size === entries.length, "an entry is repeated"),
});
export type PrivateMenu = z.infer<typeof privateMenuSchema>;

export const privateMenuPageSchema = z.object({
  menus: z.array(privateMenuSchema),
  total: count,
  limit: z.int().min(1).max(100),
  offset: count.max(1_000_000),
}).refine((page) => page.menus.length <= page.limit, "more menus than the page holds");
export type PrivateMenuPage = z.infer<typeof privateMenuPageSchema>;

// Recipes received from other sites, and private copies of them

const remoteRecipeFields = {
  object_uri: id,
  source_origin: id,
  source_recipe_id: id,
  creator_name: id,
  recipe: publicRecipeContentSchema.extend({ title: id }),
};
export const remoteRecipeSchema = z.object({
  ...remoteRecipeFields,
  sequence: z.int().positive(),
  updated_at: id,
});
export type RemoteRecipeReadView = z.infer<typeof remoteRecipeSchema>;

const provenanceStateSchema = z.enum(["publisher_verified", "user_imported_unverified"]);
export const privateSnapshotRecipeSchema = z.object({
  ...remoteRecipeFields,
  sequence: z.int().positive().nullish(),
  updated_at: id.optional(),
  received_at: z.string().optional(),
  version_id: z.string().optional(),
  provenance_state: provenanceStateSchema.optional(),
  publisher_retention_claim: z.string().optional(),
  source_state: z.string().optional(),
}).transform(({ sequence, ...snapshot }, context) => {
  const updatedAt = snapshot.updated_at ?? snapshot.received_at;
  if (updatedAt) return { ...snapshot, updated_at: updatedAt, ...(sequence ? { sequence } : {}) };
  context.addIssue({ code: "custom", path: ["updated_at"], message: "neither updated_at nor received_at" });
  return z.NEVER;
});
export type PrivateSnapshotRecipeReadView = z.infer<typeof privateSnapshotRecipeSchema>;

export const remoteRecipeListItemSchema = z.object({
  object_id: z.string(),
  source_origin: z.string(),
  creator_name: z.string(),
  sequence: count,
  recipe: publicRecipeContentSchema,
  updated_at: z.string(),
});
export type RemoteRecipeListItem = z.infer<typeof remoteRecipeListItemSchema>;

// The Library: what someone owns, shares or saved

const saveStateFields = {
  save_state: z.enum(["reference", "snapshot", "restricted", "removed"]).optional(),
  version_id: z.string().optional(),
  source_state: z.string().optional(),
  provenance_state: provenanceStateSchema.optional(),
  publisher_retention_claim: z.string().optional(),
  moderation_reason: z.enum(["legal", "security", "privacy", "policy"]).optional(),
  moderated_at: z.string().optional(),
  moderation_outcome: z.enum(["restricted", "removed"]).optional(),
};
const hasRemoteBody = (item: { remote_recipe?: unknown; snapshot_recipe?: unknown }) =>
  Boolean(item.remote_recipe ?? item.snapshot_recipe);

export const recipeBookmarkSchema = z.union([
  z.object({
    id,
    target_kind: z.enum(["local", "remote"]),
    availability: z.literal("unavailable"),
    created_at: z.string(),
    ...saveStateFields,
  }),
  z.object({
    id,
    target_kind: z.enum(["local", "remote"]),
    availability: z.literal("available"),
    target: z.object({ local_recipe_id: id.optional(), remote_object_uri: id.optional() }),
    local_recipe: recipeSchema.optional(),
    remote_recipe: remoteRecipeSchema.optional(),
    snapshot_recipe: privateSnapshotRecipeSchema.optional(),
    ...saveStateFields,
    snapshot_available: z.boolean().optional(),
    can_capture_snapshot: z.boolean().optional(),
    saved: z.boolean().optional(),
    created_at: z.string(),
  })
    .refine((item) => item.target_kind === "local" ? item.target.local_recipe_id : item.target.remote_object_uri, "no address for the saved recipe")
    .refine((item) => item.target_kind === "local" || hasRemoteBody(item), "no recipe"),
]);
export type RecipeBookmarkView = z.infer<typeof recipeBookmarkSchema>;

export const recipeBookmarkPageSchema = pageOf(recipeBookmarkSchema);
export type RecipeBookmarkPage = z.infer<typeof recipeBookmarkPageSchema>;

export const cookbookBookmarkSchema = z.discriminatedUnion("availability", [
  z.object({
    id,
    target_kind: z.literal("local_cookbook"),
    availability: z.literal("unavailable"),
    created_at: z.string(),
  }),
  z.object({
    id,
    target_kind: z.literal("local_cookbook"),
    availability: z.literal("available"),
    target: z.object({ local_cookbook_id: id }),
    cookbook: cookbookSchema,
    created_at: z.string(),
  }),
]);
export type CookbookBookmarkView = z.infer<typeof cookbookBookmarkSchema>;

export const cookbookBookmarkPageSchema = pageOf(cookbookBookmarkSchema);
export type CookbookBookmarkPage = z.infer<typeof cookbookBookmarkPageSchema>;

/** Whether something is saved, when only its bookmark's id matters. */
export const savedBookmarkSchema = z.object({ saved: z.literal(true), bookmark_id: id });
export const savedStatusSchema = z.discriminatedUnion("saved", [
  z.object({ saved: z.literal(false) }),
  savedBookmarkSchema,
]);

const libraryRelationshipSchema = z.enum(["owned", "shared", "saved"]);
export type LibraryRelationship = z.infer<typeof libraryRelationshipSchema>;
const savedMatchesBookmark = (item: { relationships: string[]; bookmark_id?: string }) =>
  item.relationships.includes("saved") === Boolean(item.bookmark_id);

export const libraryRecipeItemSchema = z.union([
  z.object({
    availability: z.literal("unavailable"),
    target_kind: z.enum(["local", "remote"]),
    bookmark_id: id,
    created_at: z.string(),
    ...saveStateFields,
  }),
  z.object({
    availability: z.literal("available"),
    target_kind: z.literal("local"),
    relationships: z.array(z.enum([...libraryRelationshipSchema.options, "in_owned_cookbook"])),
    bookmark_id: z.string().optional(),
    membership_role: z.string().optional(),
    in_owned_cookbook: z.boolean().optional(),
    cookbook_contexts: z.array(z.object({ id, membership_role: z.string().optional() })).optional(),
    recipe: recipeSchema,
  })
    .refine(savedMatchesBookmark, "saved without a bookmark, or the reverse")
    .refine((item) => item.relationships.includes("in_owned_cookbook") === (item.in_owned_cookbook === true), "unclear whether it is in an owned cookbook"),
  z.object({
    availability: z.literal("available"),
    target_kind: z.literal("remote"),
    relationships: z.tuple([z.literal("saved")]),
    bookmark_id: id,
    remote_recipe: remoteRecipeSchema.optional(),
    snapshot_recipe: privateSnapshotRecipeSchema.optional(),
    ...saveStateFields,
  }).refine(hasRemoteBody, "no recipe"),
]);
export type LibraryRecipeItem = z.infer<typeof libraryRecipeItemSchema>;

export const libraryCookbookItemSchema = z.union([
  z.object({ availability: z.literal("unavailable"), bookmark_id: id, created_at: z.string() }),
  z.object({
    availability: z.literal("available"),
    relationships: z.array(libraryRelationshipSchema),
    bookmark_id: z.string().optional(),
    membership_role: z.string().optional(),
    cookbook: cookbookSchema,
  }).refine(savedMatchesBookmark, "saved without a bookmark, or the reverse"),
]);
export type LibraryCookbookItem = z.infer<typeof libraryCookbookItemSchema>;

export const libraryCourseItemSchema = z.discriminatedUnion("availability", [
  // Nothing about a course someone can no longer open may reach the page.
  z.strictObject({
    availability: z.literal("unavailable"),
    relationships: z.tuple([z.literal("saved")]),
    bookmark_id: z.string(),
    created_at: z.string(),
  }),
  z.object({
    availability: z.literal("available"),
    relationships: z.array(z.enum(["owned", "saved"])).min(1),
    bookmark_id: z.string().optional(),
    course: courseSchema,
  }),
]);
export type LibraryCourseItem = z.infer<typeof libraryCourseItemSchema>;

export const libraryPageSchemas = {
  recipes: pageOf(libraryRecipeItemSchema),
  cookbooks: pageOf(libraryCookbookItemSchema),
  courses: pageOf(libraryCourseItemSchema),
};
export interface LibraryPage<Item> {
  items: Item[];
  total: number;
  limit: number;
  offset: number;
}

// Creator profiles. A profile shows a person, so unexpected fields are refused.

const creatorProfileSchema = z.strictObject({
  id: z.string(),
  public_name: z.string(),
  bio: z.string(),
  visibility: z.enum(["private", "instance"]),
  created_at: z.string(),
  updated_at: z.string(),
});
export type CreatorProfile = z.infer<typeof creatorProfileSchema>;

export const creatorProfileEnvelopeSchema = z.strictObject({ profile: creatorProfileSchema });
export const ownCreatorProfileEnvelopeSchema = z.strictObject({ profile: creatorProfileSchema.nullable() });
export type CreatorProfileEnvelope = z.infer<typeof ownCreatorProfileEnvelopeSchema>;

const creatorRecipeItemSchema = z.object({ recipe: recipeSchema, role: z.string(), provenance: z.string() });
export type CreatorRecipeItem = z.infer<typeof creatorRecipeItemSchema>;

const creatorCookbookItemSchema = z.object({
  cookbook: z.object({
    id: z.string(),
    title: z.string(),
    description: z.string(),
    visibility: cookbookSchema.shape.visibility,
    created_at: z.string(),
    updated_at: z.string(),
  }),
  role: z.string(),
  provenance: z.string(),
});
export type CreatorCookbookItem = z.infer<typeof creatorCookbookItemSchema>;

const creatorCourseItemSchema = z.strictObject({
  course: z.strictObject({ id, title: id }),
  role: z.literal("creator"),
  provenance: z.literal("self_asserted_at_creation"),
});
export type CreatorCourseItem = z.infer<typeof creatorCourseItemSchema>;

const creatorListOf = <Item extends z.ZodType>(item: Item) =>
  z.object({ profile: creatorProfileSchema, items: z.array(item), limit: count, offset: count });
export const creatorRecipeListSchema = creatorListOf(creatorRecipeItemSchema);
export const creatorCookbookListSchema = creatorListOf(creatorCookbookItemSchema);
export const creatorCourseListSchema = z.strictObject({
  profile: creatorProfileSchema,
  items: z.array(creatorCourseItemSchema),
  total: count,
  limit: z.int().min(1).max(100),
  offset: count.max(1_000_000),
}).refine((list) => list.items.length <= list.limit, "more courses than the page holds");
export type CreatorProfileList<Item> = Omit<z.infer<typeof creatorRecipeListSchema>, "items"> & { items: Item[] };
export type CreatorCourseProfileList = z.infer<typeof creatorCourseListSchema>;

// Federation administration

export const federationIdentitySchema = z.object({
  origin: z.string(),
  key_id: z.string(),
  public_key: z.string(),
  pending_key_id: z.string().optional(),
  pending_public_key: z.string().optional(),
});
export type FederationIdentity = z.infer<typeof federationIdentitySchema>;

export const federationPeerAdminSchema = z.object({
  origin: z.string(),
  enabled: z.boolean(),
  /** The page names a profile it doesn't know instead of hiding every site. */
  exchange_profile: z.string().optional(),
  created_at: z.string(),
  updated_at: z.string(),
  keys: z.array(z.object({
    key_id: z.string(),
    public_key: z.string(),
    status: z.string(),
    created_at: z.string(),
    revoked_at: z.string().optional(),
  })),
});
export type FederationPeerAdmin = z.infer<typeof federationPeerAdminSchema>;

export const federationDeliverySchema = z.object({
  id: z.string(),
  peer_origin: z.string(),
  event_id: z.string(),
  object_id: z.string(),
  sequence: z.int(),
  attempts: count,
  next_attempt: z.int(),
  last_error: z.string(),
  created_at: z.string(),
  /** Only sent when one event is opened. */
  payload: z.unknown().optional(),
});
export type FederationDelivery = z.infer<typeof federationDeliverySchema>;

// What the browser sends, and other shared shapes

export interface OwnerTransferCreatePayload {
  target_user_id: string;
}

export type InstancePalette = "garden" | "plum";

export interface AuthMethods {
  email_link: boolean;
  passkey: boolean;
}

export interface PublicAuthConfig {
  auth_methods: AuthMethods;
  registration_policy: RegistrationPolicy;
  public_instance: boolean;
  courses_enabled: boolean;
  anonymous_home_preset: AnonymousHomePreset;
  course_creator_attribution?: boolean;
  menu_api?: boolean;
  branding?: { site_name?: string; palette?: string };
}

export interface PublicBranding {
  site_name: string;
  palette: InstancePalette;
}

export type CourseCreatorAttribution =
  | { kind: "local_profile" }
  | { kind: "name_claim"; name: string }
  | { kind: "unknown" };

export type MenuCreatorChoice =
  | { kind: "local_profile" }
  | { kind: "name_claim"; name: string }
  | { kind: "unknown" };

export interface RecipeBookmarkTarget {
  local_recipe_id?: string;
  remote_object_uri?: string;
}

export type LibraryType = "recipes" | "cookbooks" | "courses" | "menus";
export interface LibraryMenuItem {
  menu: PrivateMenu;
}

export type RecipeBookmarkStatus =
  | { saved: false }
  | {
      saved: true;
      bookmark_id: string;
      can_capture_snapshot?: boolean;
      bookmark?: RecipeBookmarkView;
    };

export type CookbookBookmarkStatus =
  { saved: false } | { saved: true; bookmark_id: string };

export type CourseBookmarkStatus = { saved: false } | { saved: true; bookmark_id: string };

export interface CookingRecipe {
  servings: number;
  title: string;
  steps: RecipeStep[];
  ingredients: RecipeIngredient[];
}

export interface RecipeWritePayload {
  title: string;
  description: string;
  servings: number;
  prep_time_minutes: number;
  cook_time_minutes: number;
  tags: string[];
  visibility: Recipe["visibility"];
  edit_policy: string;
  cookbook_ids?: string[];
  ingredients: RecipeIngredient[];
  steps: RecipeStep[];
  version?: number;
  confirm_public_access?: true;
}

export type RecipeCreatorAttribution =
  | { kind: "local_profile" }
  | { kind: "name_claim"; name: string }
  | { kind: "unknown" };

export type InitialPublicationState = Exclude<PublicationState, "withdrawn">;

export interface InitialPublicationInput {
  publication_state: InitialPublicationState;
  federation_mode: "off";
  index_eligible: false;
}

export interface RecipeCreatePayload extends Omit<
  RecipeWritePayload,
  "version"
> {
  initial_publication: InitialPublicationInput;
  creator_attribution?: RecipeCreatorAttribution;
}

export interface RecipePublicationInput {
  publication_state: PublicationState;
  federation_mode: FederationMode;
  index_eligible: false;
}

export type PublicRecipe = PublicRecipeDetail;

export function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error ? error.message : fallback;
}

