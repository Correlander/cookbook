import { expect, it } from "vitest";
import { shoppingList, shoppingText } from "./shoppingItems.ts";

it("puts the same ingredient from several dishes on one line", () => {
  const items = shoppingList([
    { id: "soup", name: "Soup", ingredients: [{ name: "Onions", quantity: "2", notes: "sliced" }, { name: "salt" }] },
    { id: "salad", name: "Salad", ingredients: [{ name: "onion", quantity: "1" }, { name: "lettuce", quantity: "1 head" }] },
  ]);
  expect(items).toEqual([
    { key: "onion", name: "Onions", amount: "3", uses: ["Soup (sliced)", "Salad"], parts: [{ dishID: "soup", amount: "2" }, { dishID: "salad", amount: "1" }] },
    { key: "salt", name: "salt", amount: "", uses: ["Soup"], parts: [{ dishID: "soup", amount: "" }] },
    { key: "lettuce", name: "lettuce", amount: "1 head", uses: ["Salad"], parts: [{ dishID: "salad", amount: "1 head" }] },
  ]);
  expect(shoppingText("Dinner", items)).toBe("Dinner\n- 3 Onions\n- salt\n- 1 head lettuce");
});

it("says when one dish gives no amount", () => {
  expect(shoppingList([
    { id: "soup", name: "Soup", ingredients: [{ name: "butter", quantity: "50 g" }] },
    { id: "toast", name: "Toast", ingredients: [{ name: "Butter", quantity: "" }] },
  ])[0]!.amount).toBe("50 g + some more");
});

it("matches plurals without merging different ingredients", () => {
  const names = (...list: string[]) => shoppingList([{ id: "dish", name: "Dish", ingredients: list.map((name) => ({ name })) }]).map((item) => item.name);
  expect(names("potato", "Potatoes", "cherry", "cherries", "bay leaf")).toEqual(["potato", "cherry", "bay leaf"]);
  expect(names("red onion", "onion", "asparagus", "swiss", "olive oil", "olives")).toHaveLength(6);
});
