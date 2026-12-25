interface RelatedRecipe {
  owner_id?: string;
  source_recipe_id?: string;
  source_origin?: string;
  visibility?: string;
}

/** The short line on a recipe card saying why this person can see the recipe. */
export function recipeRelationshipLabel(
  recipe: RelatedRecipe,
  currentUserID?: string | null,
): string {
  if (recipe.source_origin) return `From ${recipe.source_origin}`;
  if (currentUserID && recipe.owner_id === currentUserID)
    return recipe.source_recipe_id ? "Your copy" : "Yours";
  return !currentUserID || recipe.visibility === "public"
    ? "Public"
    : "Shared with you";
}
