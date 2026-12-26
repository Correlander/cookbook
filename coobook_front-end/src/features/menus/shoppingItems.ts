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
  /** What each dish needs. Ticks are saved per dish, so everyone's list adds up even if they can't open every dish. */
  parts: { dishID: string; amount: string }[];
}

interface Dish {
  id: string;
  name: string;
  ingredients: RecipeIngredient[];
}

interface Line {
  name: string;
  quantities: string[];
  uses: Set<string>;
  parts: Map<string, string>;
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
  const items = new Map<string, Line>();
  for (const dish of dishes) {
    for (const { name, quantity, notes } of dish.ingredients) {
      const key = ingredientKey(name);
      const item: Line = items.get(key) ?? { name: name.trim(), quantities: [], uses: new Set(), parts: new Map() };
      item.quantities.push(quantity?.trim() ?? "");
      item.uses.add(notes?.trim() ? `${dish.name} (${notes.trim()})` : dish.name);
      const earlier = item.parts.get(dish.id);
      item.parts.set(dish.id, earlier === undefined ? quantity?.trim() ?? "" : `${earlier} + ${quantity?.trim() ?? ""}`);
      items.set(key, item);
    }
  }
  return [...items].map(([key, { name, quantities, uses, parts }]) => {
    const amount = addQuantities(quantities);
    // One dish says how much and another does not: the total alone would be too little.
    return { key, name, amount: amount && quantities.includes("") ? `${amount} + some more` : amount, uses: [...uses], parts: [...parts].map(([dishID, partAmount]) => ({ dishID, amount: partAmount })) };
  });
}

/** Plain text to paste into a message or notes app. */
export function shoppingText(title: string, items: ShoppingItem[]): string {
  return [title, ...items.map((item) => `- ${[item.amount, item.name].filter(Boolean).join(" ")}`)].join("\n");
}
