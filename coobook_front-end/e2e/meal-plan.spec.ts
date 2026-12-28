import { expect, test } from "@playwright/test";
import { signInWithSyntheticEmail } from "./auth";

const baseURL = process.env.PLAYWRIGHT_BASE_URL ?? "http://127.0.0.1:4178";

test("an owner plans a meal backwards from dinner and cooks every dish on one phone screen", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/");
  await signInWithSyntheticEmail(page, page.request, "meal-plan@example.test", "Meal planner");

  const post = async (path: string, data: object): Promise<{ id: string; version: number }> => {
    const response = await page.request.post(path, { headers: { Origin: baseURL }, data });
    expect(response.ok()).toBe(true);
    return (await response.json()) as { id: string; version: number };
  };
  const menu = await post("/api/menus", { title: "Sunday dinner", note: "" });
  let version = menu.version;
  const recipeIDs: Record<string, string> = {};
  for (const dish of [
    { title: "Green salad", servings: 4, prep: 15, cook: 0, ingredients: [{ name: "lettuce", quantity: "1" }, { name: "Olive oil", quantity: "2 tbsp" }], steps: ["Wash and dry the leaves.", "Dress just before serving."] },
    { title: "Roast chicken", servings: 4, prep: 20, cook: 90, ingredients: [{ name: "chicken thighs", quantity: "8" }], steps: ["Heat the oven to 200°C and season the chicken.", "Roast until the juices run clear."] },
    { title: "Crispy potatoes", servings: 4, prep: 15, cook: 45, ingredients: [{ name: "potatoes", quantity: "800 g" }, { name: "olive oil", quantity: "1 tablespoon", notes: "for roasting" }], steps: ["Cut and oil the potatoes.", "Roast, turning once.", "Salt and plate."] },
  ]) {
    const recipe = await post("/api/recipes", {
      title: dish.title, description: "", servings: dish.servings, prep_time_minutes: dish.prep, cook_time_minutes: dish.cook,
      tags: [], visibility: "private", edit_policy: "owner_only", cookbook_ids: [], ingredients: dish.ingredients,
      steps: dish.steps.map((text) => ({ text })),
    });
    recipeIDs[dish.title] = recipe.id;
    version = (await post(`/api/menus/${menu.id}/entries`, { recipe_id: recipe.id, label: "", note: "", serving_note: "", version })).version;
  }

  // Today, because the server forgets a meal six hours after its serving time.
  const afternoon = new Date();
  afternoon.setHours(16, 45, 0, 0);
  await page.clock.setFixedTime(afternoon);
  await page.goto(`/menu?id=${menu.id}`);
  await page.getByRole("button", { name: "Cook this meal" }).click();
  await page.getByLabel("Eat at").fill("18:45");
  await page.getByLabel("People").fill("6");
  const starts = page.getByRole("list", { name: "When to start each dish" }).getByRole("listitem");
  await expect(starts).toHaveText([/4:55\sPM\s*Roast chicken/, /5:45\sPM\s*Crispy potatoes/, /6:30\sPM\s*Green salad/, /6:45\sPM\s*Eat/]);

  await expect(page.getByText(/add minutes to every step of Green salad, Roast chicken, Crispy potatoes/)).toBeVisible();

  // Time every step of two dishes in the recipe form. The plan then sees them clash before dinner.
  for (const [dish, steps] of [
    ["Green salad", [[10, false], [5, false]]],
    ["Crispy potatoes", [[15, false], [40, true], [5, false]]],
  ] as const) {
    await page.goto(`/recipe?id=${recipeIDs[dish]}`);
    await page.getByRole("button", { name: "Edit recipe" }).click();
    const form = page.getByRole("dialog", { name: "Edit recipe" });
    for (const [index, [minutes, handsOff]] of steps.entries()) {
      await form.getByLabel(`Minutes for step ${index + 1} (optional)`).fill(String(minutes));
      if (handsOff) await form.getByLabel(`Hands-off: I can walk away during step ${index + 1}`).check();
    }
    await form.getByRole("button", { name: "Save changes" }).click();
    await expect(form).toBeHidden();
  }
  await expect(page.getByText("(40 min, hands-off)")).toBeVisible();
  await page.goto(`/menu?id=${menu.id}`);
  await page.getByRole("button", { name: "Cook this meal" }).click();
  await expect(page.getByText(/6:40\sPM to 6:45\sPM: Crispy potatoes and Green salad/)).toBeVisible();
  await expect(page.getByText(/add minutes to every step of Roast chicken\./)).toBeVisible();

  await page.getByRole("button", { name: "Start cooking" }).click();
  const cooking = page.getByRole("dialog", { name: "Sunday dinner" });
  await expect(cooking.getByRole("status")).toHaveText(/Next: start Roast chicken at 4:55\sPM/);
  await cooking.getByRole("button", { name: "Start Roast chicken" }).click();
  await cooking.getByText("Ingredients").first().click();
  await expect(cooking.getByText("12 chicken thighs")).toBeVisible();
  await cooking.getByRole("button", { name: "Next step for Roast chicken" }).click();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await page.reload();
  await page.getByRole("button", { name: "Cook this meal" }).click();
  await page.getByRole("button", { name: "Continue cooking" }).click();
  await expect(cooking.getByText("Roast until the juices run clear.")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(cooking).toBeHidden();

  // The shopping list opens straight from the menu, for the six people chosen above.
  await page.reload();
  await page.getByRole("button", { name: "Shopping list" }).click();
  const shopping = page.getByRole("dialog", { name: "Sunday dinner" });
  await expect(shopping.getByRole("listitem")).toHaveText([/1\.5 lettuce/, /4\.5 tbsp Olive oil\s*Green salad, Crispy potatoes \(for roasting\)/, /12 chicken thighs/, /1200 g potatoes/]);
  await shopping.getByRole("checkbox", { name: /chicken thighs/ }).check();
  await expect(shopping.getByText("3 of 4 left to buy")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.reload();
  await page.getByRole("button", { name: "Shopping list" }).click();
  await expect(shopping.getByRole("checkbox", { name: /chicken thighs/ })).toBeChecked();
});
