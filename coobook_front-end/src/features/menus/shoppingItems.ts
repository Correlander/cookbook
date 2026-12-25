import type { RecipeIngredient } from "../../apiModels";
import { addQuantities } from "../../quantity.ts";

export interface ShoppingItem {
  /** The same ingredient keeps its key when amounts or dishes change. */
  key: string;
  name: string;
  /** Empty when no recipe gives an amount. */
  amount: string;
  /** Which dishes use it, with the recipe's own note, as in "Roast chicken (skin on)". */
  uses: string[];
}

interface Dish {
  name: string;
  ingredients: RecipeIngredient[];
}

/** Lowercase, with the last word made singular, so "Onions" and "onion" are one item. */
function ingredientKey(name: string): string {
  return name.trim().toLowerCase().replace(/\s+/g, " ")
    .replace(/([^aeiou\s])ies$/, "$1y")
    .replace(/(tomato|potato|mango)es$/, "$1")
    .replace(/([^su\s])s$/, "$1");
}

/** One item per ingredient across the meal, in the order the dishes mention them. */
export function shoppingList(dishes: Dish[]): ShoppingItem[] {
  const items = new Map<string, { name: string; quantities: string[]; uses: Set<string> }>();
  for (const dish of dishes) {
    for (const { name, quantity, notes } of dish.ingredients) {
      const key = ingredientKey(name);
      const item = items.get(key) ?? { name: name.trim(), quantities: [], uses: new Set() };
      item.quantities.push(quantity?.trim() ?? "");
      item.uses.add(notes?.trim() ? `${dish.name} (${notes.trim()})` : dish.name);
      items.set(key, item);
    }
  }
  return [...items].map(([key, { name, quantities, uses }]) => {
    const amount = addQuantities(quantities);
    // One dish says how much and another does not: the total alone would be too little.
    return { key, name, amount: amount && quantities.includes("") ? `${amount} + some more` : amount, uses: [...uses] };
  });
}

/** Plain text to paste into a message or notes app. */
export function shoppingText(title: string, items: ShoppingItem[]): string {
  return [title, ...items.map((item) => `- ${[item.amount, item.name].filter(Boolean).join(" ")}`)].join("\n");
}
