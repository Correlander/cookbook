import type { RecipeIngredient } from "../../apiModels";

export interface IngredientRow {
  id: string;
  quantity: string;
  name: string;
  notes: string;
}

const amount = String.raw`(?:\d+\s+\d+[/⁄]\d+|\d+[/⁄]\d+|\d+(?:[.,]\d+)?\s*[¼½¾⅓⅔⅛⅜⅝⅞]?|[¼½¾⅓⅔⅛⅜⅝⅞])`;
const unit = "(?:cups?|tablespoons?|tbsps?|teaspoons?|tsps?|ounces?|oz|pounds?|lbs?|grams?|g|kilograms?|kg|millilit(?:er|re)s?|ml|lit(?:er|re)s?|l|pints?|quarts?|cloves?|cans?|tins?|slices?|sticks?|bunch(?:es)?|pinch(?:es)?)";
const leadingAmount = new RegExp(
  String.raw`^(${amount}(?:(?:\s*[-–]\s*|\s+to\s+)${amount})?(?:\s*${unit}\b\.?)?)\s+(?:of\s+)?(\S.*)$`,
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

/** Split a line such as "2 cups flour, sifted" or "1 onion (diced)" into a row. */
export function parseIngredientLine(line: string): IngredientRow {
  const text = line
    .trim()
    .replace(/^(?:[-*•▢☐]\s*)/u, "")
    .replace(/^(\d+) and (?=\d+[/⁄]\d)/u, "$1 ");
  const match = text.match(leadingAmount);
  const quantity = match?.[1]?.trim() ?? "";
  const notes: string[] = [];
  let name = match ? match[2] : text;
  /** The pattern names the part that stays, before or after the note. */
  function moveToNotes(pattern: RegExp) {
    const found = name.match(pattern)?.groups;
    if (!found) return;
    name = found.name;
    notes.push(found.note.replace(/^\((.*)\)$/u, "$1").trim());
  }
  // The same amount in another unit, as in "1 cup (240 ml) milk". Without a
  // unit it belongs to the name, as in "1 (400 g) can".
  if (/\p{L}/u.test(quantity)) moveToNotes(/^\((?<note>[^()]*)\)\s*(?<name>\S.*)$/u);
  moveToNotes(/^(?<name>.*\S)\s*\((?<note>\([^()]*\)|[^()]*)\)$/u);
  // A comma inside brackets doesn't end the name.
  moveToNotes(/^(?<name>(?:[^,()]|\([^()]*\))+),(?<note>.*)$/u);
  return createIngredientRow({ quantity, name: name.trim(), notes: notes.filter(Boolean).join(", ") });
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
