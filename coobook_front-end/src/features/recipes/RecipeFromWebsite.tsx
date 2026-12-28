import { useEffect, useRef, useState } from "react";
import { errorMessage, recipeImportSchema } from "../../apiModels.ts";
import type { ImportedRecipe, RecipeImport } from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";
import { formatMinutes } from "../../steps.ts";

const failure = "Could not read that page. Try again, or type the recipe in below.";

const problems: Record<string, string> = {
  invalid_page_address: "That isn’t the address of a web page. Copy it from your browser’s address bar.",
  no_recipe_found: "That page has no recipe that Cookbook can read. You can still type it in below.",
  page_not_found: "That website has no page at this address. Check the link.",
  page_refused: "That website doesn’t let other programs read its pages. You can still type the recipe in below.",
  page_too_large: "That page is too large to read. You can still type the recipe in below.",
  rate_limited: "That’s a lot of recipes at once. Wait a minute and try again.",
};

function warningText({ code, detail }: ImportedRecipe["warnings"][number]): string {
  const said = detail ? ` The page says “${detail}”.` : "";
  switch (code) {
    case "no_ingredients": return "The page lists no ingredients.";
    case "no_steps": return "The page gives no instructions.";
    case "servings_unclear": return `Check the servings.${said}`;
    case "prep_time_unclear": return `Check the prep time.${said}`;
    case "cook_time_unclear": return `Check the cooking time.${said}`;
    case "only_total_time": return `The page gives only a total time, ${formatMinutes(Number(detail))}. Fill in the prep and cooking times.`;
    case "shortened": return "Part of the recipe was too long and was cut.";
    default: return "Check that everything came across.";
  }
}

interface RecipeFromWebsiteProps {
  /** Puts the recipe in the form. Returns false if the person decided against it. */
  onFound: (recipe: ImportedRecipe, sourceAddress: string) => boolean;
}

export default function RecipeFromWebsite({ onFound }: RecipeFromWebsiteProps) {
  const [address, setAddress] = useState("");
  const [reading, setReading] = useState(false);
  const [error, setError] = useState("");
  const [choices, setChoices] = useState<RecipeImport | null>(null);
  const [filled, setFilled] = useState<{ recipe: ImportedRecipe; site: string } | null>(null);
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);

  function choose(recipe: ImportedRecipe, source: string) {
    if (!onFound(recipe, source)) return;
    setChoices(null);
    setFilled({ recipe, site: new URL(source).host });
  }

  async function read(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const controller = new AbortController();
    request.current = controller;
    setReading(true);
    setError("");
    setChoices(null);
    setFilled(null);
    try {
      const response = await fetch("/api/recipes/import", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ address }),
        signal: controller.signal,
      });
      if (!response.ok) throw new Error(problems[(await readErrorCode(response)) ?? ""] ?? failure);
      const found = await readReply(response, recipeImportSchema, failure);
      if (controller.signal.aborted) return;
      if (found.recipes.length === 1) choose(found.recipes[0], found.source_address);
      else setChoices(found);
    } catch (cause: unknown) {
      if (!controller.signal.aborted)
        setError(cause instanceof TypeError ? failure : errorMessage(cause, failure));
    } finally {
      if (!controller.signal.aborted) setReading(false);
    }
  }

  return (
    <form className="recipe-from-website" onSubmit={read}>
      <label htmlFor="recipe-website">Copy a recipe from a website (optional)</label>
      <div className="recipe-from-website__address">
        <input
          id="recipe-website"
          inputMode="url"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          placeholder="Paste the link to the recipe"
          value={address}
          maxLength={2000}
          required
          onChange={(event) => setAddress(event.target.value)}
        />
        <button className="button button--green" type="submit" disabled={reading}>
          {reading ? "Reading…" : "Fill in"}
        </button>
      </div>
      {error && <p className="form-message" role="alert">{error}</p>}
      {choices && (
        <fieldset className="form-choice-group">
          <legend>That page has {choices.recipes.length} recipes. Which one?</legend>
          {choices.recipes.map((recipe, index) => (
            <button
              key={index}
              className="text-link"
              type="button"
              onClick={() => choose(recipe, choices.source_address)}
            >
              {recipe.title}
            </button>
          ))}
        </fieldset>
      )}
      {filled && (
        <div role="status">
          <p className="field-hint">
            Filled in from {filled.site}. Check it below, then save. Photos
            aren’t copied.
          </p>
          {filled.recipe.warnings.length > 0 && (
            <ul>
              {filled.recipe.warnings.map((warning) => (
                <li key={warning.code}>{warningText(warning)}</li>
              ))}
            </ul>
          )}
        </div>
      )}
    </form>
  );
}
