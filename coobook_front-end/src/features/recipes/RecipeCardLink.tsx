import type { Recipe } from "../../apiModels";
import RecipeCardContents from "./RecipeCardContents.tsx";
import { recipeRelationshipLabel } from "./recipeRelationship.ts";

export default function RecipeCardLink({
  recipe,
  currentUserID,
}: {
  recipe: Recipe;
  currentUserID: string;
}) {
  return (
    <a
      className="recipe-card block"
      href={`/recipe?id=${encodeURIComponent(recipe.id)}`}
      aria-label={`Open ${recipe.title}`}
    >
      <RecipeCardContents
        title={recipe.title}
        creatorName={recipe.creator_name}
        creatorAttributions={recipe.creator_attributions}
        image={recipe.image}
        prepMinutes={recipe.prep_time_minutes}
        cookMinutes={recipe.cook_time_minutes}
        stepCount={recipe.steps?.length ?? 0}
        relationshipLabel={recipeRelationshipLabel(recipe, currentUserID)}
      />
    </a>
  );
}
