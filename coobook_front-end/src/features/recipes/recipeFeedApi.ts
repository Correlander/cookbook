import { z } from "zod";
export const RECIPE_PAGE_SIZE = 24;

import { recipeSchema } from "../../apiModels.ts";
import type { Recipe } from "../../apiModels.ts";
import { readReply } from "../../shared/reply.ts";

export type RecipeFeedEntry = Recipe;

export interface RecipePageRequest {
  signedIn: boolean;
  query?: string;
  offset?: number;
}

export async function fetchRecipePage({
  signedIn,
  query = "",
  offset = 0,
}: RecipePageRequest): Promise<RecipeFeedEntry[]> {
  const endpoint = signedIn ? "/api/recipes" : "/api/public/recipes";
  const params = new URLSearchParams({
    limit: String(RECIPE_PAGE_SIZE),
    offset: String(offset),
  });
  if (query.trim()) params.set("q", query.trim());

  const response = await fetch(`${endpoint}?${params}`);
  const failure = offset === 0 ? "Recipes unavailable" : "Could not load more recipes.";
  if (!response.ok) throw new Error(failure);

  return readReply(response, z.array(recipeSchema), failure);
}
