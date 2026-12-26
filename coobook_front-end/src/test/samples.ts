import type { Cookbook, Recipe } from "../apiModels.ts";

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
