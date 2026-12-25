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
  for (const dish of [
    { title: "Green salad", servings: 4, prep: 15, cook: 0, ingredients: [{ name: "lettuce", quantity: "1" }], steps: ["Wash and dry the leaves.", "Dress just before serving."] },
    { title: "Roast chicken", servings: 4, prep: 20, cook: 90, ingredients: [{ name: "chicken thighs", quantity: "8" }], steps: ["Heat the oven to 200°C and season the chicken.", "Roast until the juices run clear."] },
    { title: "Crispy potatoes", servings: 4, prep: 15, cook: 45, ingredients: [{ name: "potatoes", quantity: "800 g" }], steps: ["Cut and oil the potatoes.", "Roast, turning once."] },
  ]) {
    const recipe = await post("/api/recipes", {
      title: dish.title, description: "", servings: dish.servings, prep_time_minutes: dish.prep, cook_time_minutes: dish.cook,
      tags: [], visibility: "private", edit_policy: "owner_only", cookbook_ids: [], ingredients: dish.ingredients,
      steps: dish.steps.map((text) => ({ text })),
    });
    version = (await post(`/api/menus/${menu.id}/entries`, { recipe_id: recipe.id, label: "", note: "", serving_note: "", version })).version;
  }

  await page.clock.setFixedTime(new Date(2026, 11, 25, 16, 45));
  await page.goto(`/menu?id=${menu.id}`);
  await page.getByRole("button", { name: "Cook this meal" }).click();
  await page.getByLabel("Eat at").fill("18:45");
  await page.getByLabel("People").fill("6");
  const starts = page.getByRole("list", { name: "When to start each dish" }).getByRole("listitem");
  await expect(starts).toHaveText([/4:55\sPM\s*Roast chicken/, /5:45\sPM\s*Crispy potatoes/, /6:30\sPM\s*Green salad/, /6:45\sPM\s*Eat/]);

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
});
