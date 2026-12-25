import type { RecipeIngredient } from "../../apiModels";

export interface IngredientRow {
  id: string;
  quantity: string;
  name: string;
  notes: string;
}

const amount = String.raw`(?:\d+\s+\d+/\d+|\d+/\d+|\d+(?:[.,]\d+)?\s*[¼½¾⅓⅔⅛⅜⅝⅞]?|[¼½¾⅓⅔⅛⅜⅝⅞])`;
const unit = "(?:cups?|tablespoons?|tbsps?|teaspoons?|tsps?|ounces?|oz|pounds?|lbs?|grams?|g|kilograms?|kg|millilit(?:er|re)s?|ml|lit(?:er|re)s?|l|pints?|quarts?|cloves?|cans?|tins?|slices?|sticks?|bunch(?:es)?|pinch(?:es)?)";
const leadingAmount = new RegExp(
  String.raw`^(${amount}(?:\s*[-–]\s*${amount})?(?:\s*${unit}\b\.?)?)\s+(?:of\s+)?(\S.*)$`,
  "iu",
);

export function createIngredientRow(
  ingredient: Partial<RecipeIngredient> = {},
): IngredientRow {
  return {
    id: globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random()}`,
    quantity: ingredient.quantity || "",
    name: ingredient.name || "",
    notes: ingredient.notes || "",
  };
}

/** Split a pasted line such as "2 cups flour, sifted" into a row. */
export function parseIngredientLine(line: string): IngredientRow {
  const text = line.trim().replace(/^(?:[-*•▢☐]\s*)/u, "");
  const match = text.match(leadingAmount);
  const rest = match ? match[2]! : text;
  const comma = rest.indexOf(",");
  return createIngredientRow({
    quantity: match?.[1]?.trim(),
    name: (comma > 0 ? rest.slice(0, comma) : rest).trim(),
    notes: comma > 0 ? rest.slice(comma + 1).trim() : "",
  });
}

export function ingredientRowsToPayload(rows: IngredientRow[]): RecipeIngredient[] {
  return rows
    .map(({ quantity, name, notes }) => ({
      name: name.trim(),
      quantity: quantity.trim(),
      notes: notes.trim(),
    }))
    .filter((item) => item.name);
}
