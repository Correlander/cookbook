import { publicRecipeDetailSchema, recipeSchema } from "../../apiModels.ts";
import type { PublicRecipeDetail, Recipe } from "../../apiModels.ts";
import { readReply } from "../../shared/reply.ts";

export type RecipeDetailRead = Recipe | PublicRecipeDetail;

export async function fetchRecipeDetail(
  recipeID: string,
  signedIn: boolean,
): Promise<RecipeDetailRead> {
  const endpoint = signedIn ? "/api/recipes/" : "/api/public/recipes/";
  const response = await fetch(
    `${endpoint}${encodeURIComponent(recipeID)}`,
    { cache: "no-store" },
  );
  if (!response.ok) throw new Error("Recipe unavailable");
  return signedIn
    ? readReply(response, recipeSchema, "Recipe unavailable")
    : readReply(response, publicRecipeDetailSchema, "Recipe unavailable");
}
