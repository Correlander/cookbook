import type { Cookbook, FollowedSite, PublicAuthConfig, Recipe } from "../apiModels.ts";

/** A complete recipe as the server sends it; a test names only what it cares about. */
export function sampleRecipe(fields: Partial<Recipe> = {}): Recipe {
  return {
    id: "recipe-1",
    title: "Soup",
    description: "",
    creator_name: "Cook",
    ingredients: [],
    steps: [],
    servings: 1,
    prep_time_minutes: 0,
    cook_time_minutes: 0,
    tags: [],
    visibility: "private",
    can_edit: false,
    can_delete: false,
    version: 1,
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    ...fields,
  };
}

/** A complete cookbook as the server sends it. */
export function sampleCookbook(fields: Partial<Cookbook> = {}): Cookbook {
  return {
    id: "book-1",
    title: "Family book",
    description: "",
    visibility: "private",
    owner_id: "owner-1",
    ...fields,
  };
}

/** A Cookbook's public settings as the server sends them. */
export function samplePublicConfig(fields: Partial<PublicAuthConfig> = {}): PublicAuthConfig {
  return {
    auth_methods: { email_link: true, passkey: false },
    registration_policy: "invite_only",
    public_instance: false,
    courses_enabled: false,
    anonymous_home_preset: "library_first",
    branding: { site_name: "Cookbook", palette: "garden" },
    ...fields,
  };
}

/** Another site this one follows, as the server sends it. */
export function sampleFollowedSite(fields: Partial<FollowedSite> = {}): FollowedSite {
  return {
    id: "follow-1",
    site_name: "Chef Ana",
    site_host: "chef.example.com",
    state: "ok",
    everything: false,
    offered_recipe_count: 0,
    recipe_count: 0,
    news_count: 0,
    last_read_at: "2026-12-25T09:00:00Z",
    cookbooks: [],
    others: { recipe_count: 0, news_count: 0 },
    ...fields,
  };
}
