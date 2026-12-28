import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";
import {
  openAccountMenu,
  openCapturedSignInLink,
  signInWithSyntheticEmail,
} from "./auth";

const baseURL = process.env.PLAYWRIGHT_BASE_URL ?? "http://127.0.0.1:4178";

async function post<T = { id: string }>(page: Page, path: string, data: object): Promise<T> {
  const response = await page.request.post(path, { headers: { Origin: baseURL }, data });
  expect(response.ok()).toBe(true);
  return (await response.json()) as T;
}

function recipeData(title: string, cookbookIDs: string[] = []) {
  return {
    title, description: "", servings: 4, prep_time_minutes: 10, cook_time_minutes: 25, tags: [],
    visibility: "private", edit_policy: "owner_only", cookbook_ids: cookbookIDs,
    ingredients: [{ name: "red lentils", quantity: "200 g" }],
    steps: [{ text: "Rinse the lentils." }, { text: "Simmer until soft." }],
  };
}

/** Answers the next browser confirmation and returns its question. */
function answerConfirmation(page: Page, accept: boolean): Promise<string> {
  return new Promise((resolve, reject) => {
    page.once("dialog", (dialog) => {
      const question = dialog.message();
      (accept ? dialog.accept() : dialog.dismiss()).then(() => resolve(question), reject);
    });
  });
}

// A flat picture, 64 by 48, in the format that iPhones use.
const iphonePhoto = Buffer.from(
  "AAAAHGZ0eXBoZWljAAAAAG1pZjFoZWljbWlhZgAAA35tZXRhAAAAAAAAACFoZGxyAAAAAAAAAABwaWN0AAAAAAAAAAAAAAAAAAAAAA5waXRtAAAAAAABAAAAImlsb2MAAAAAREAAAQABAAAAAAOiAAEAAAAAAAAAHgAAACNpaW5mAAAAAAABAAAAFWluZmUCAAAAAAEAAGh2YzEAAAAC/mlwcnAAAALeaXBjbwAAAHZodmNDAQNwAAAAAAAAAAAAHvAA/P34+AAADwMgAAEAGEABDAH//wNwAAADAJAAAAMAAAMAHroCQCEAAQAqQgEBA3AAAAMAkAAAAwAAAwAeoCCBBZbq5Ka5uAhoMCAAAAMAIAAAAwAhIgABAAZEAcFzwIkAAAAUaXNwZQAAAAAAAABAAAAAQAAAAChjbGFwAAAAQAAAAAEAAAAwAAAAAQAAAAAAAAAC////8AAAAAIAAAIUY29scnByb2YAAAIIAAAAAAQwAABtbnRyUkdCIFhZWiAH4AABAAEAAAAAAABhY3NwAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAQAA9tYAAQAAAADTLQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAlkZXNjAAAA8AAAAGRyWFlaAAABVAAAABRnWFlaAAABaAAAABRiWFlaAAABfAAAABR3dHB0AAABkAAAABRyVFJDAAABpAAAAChnVFJDAAABpAAAAChiVFJDAAABpAAAAChjcHJ0AAABzAAAADxtbHVjAAAAAAAAAAEAAAAMZW5VUwAAAEYAAAAcAEQAaQBzAHAAbABhAHkAIABQADMAIABHAGEAbQB1AHQAIAB3AGkAdABoACAAcwBSAEcAQgAgAFQAcgBhAG4AcwBmAGUAcgAAWFlaIAAAAAAAAIPeAAA9vv///7tYWVogAAAAAAAASr4AALE2AAAKuVhZWiAAAAAAAAAoOwAAEQwAAMjNWFlaIAAAAAAAAPbWAAEAAAAA0y1wYXJhAAAAAAAEAAAAAmZmAADypwAADVkAABPQAAAKWwAAAAAAAAAAbWx1YwAAAAAAAAABAAAADGVuVVMAAAAgAAAAHABHAG8AbwBnAGwAZQAgAEkAbgBjAC4AIAAyADAAMQA2AAAAEHBpeGkAAAAAAwgICAAAABhpcG1hAAAAAAAAAAEAAQWBAoMEBQAAACZtZGF0AAAAGigBrwngOSMkv//f4///kW7kPy6RK1Y6nc/A",
  "base64",
);

test("a photo straight from an iPhone shows on the recipe", async ({ page }) => {
  await signInWithSyntheticEmail(page, page.request, "photo-cook@example.test", "Photo Cook");
  await page.getByRole("button", { name: "Add a recipe" }).last().click();
  const form = page.getByRole("dialog", { name: "Add a recipe" });
  await form.getByLabel("Title", { exact: true }).fill("Photographed stew");
  await form.getByLabel("Ingredient 1", { exact: true }).fill("beans");
  await form.getByLabel("Step 1", { exact: true }).fill("Simmer.");
  await form.getByLabel(/^Photo/).setInputFiles({ name: "IMG_0001.HEIC", mimeType: "image/heic", buffer: iphonePhoto });
  await form.getByRole("button", { name: "Save recipe" }).click();
  await expect(form).toBeHidden();
  await page.getByRole("button", { name: "Open Photographed stew" }).first().click();
  const photo = page.getByRole("dialog", { name: "Photographed stew" }).locator('img[src*="/image"]').first();
  await expect.poll(() => photo.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(64);
});

test("a recipe copied from a website keeps its credit after an edit", async ({ page }) => {
  await signInWithSyntheticEmail(page, page.request, "copying-cook@example.test", "Copying Cook");
  // The server refuses private addresses, so no test website can be read for
  // real here. recipe_import_test.go covers reading one.
  await page.route("**/api/recipes/import", (route) => route.fulfill({ json: {
    source_address: "https://recipes.example.com/carrot-soup",
    recipes: [{
      title: "Website carrot soup", description: "Warming.", author: "Ana Reyes",
      ingredients: [{ name: "2 cups carrots (sliced)" }, { name: "salt, to taste" }],
      steps: [{ text: "Chop." }, { text: "Simmer." }],
      servings: 12, prep_time_minutes: 10, cook_time_minutes: 30, tags: ["soup"],
      warnings: [{ code: "servings_unclear", detail: "12 cups" }],
    }],
  } }));
  await page.getByRole("button", { name: "Add a recipe" }).last().click();
  const form = page.getByRole("dialog", { name: "Add a recipe" });
  await form.getByLabel(/Copy a recipe from a website/).fill("recipes.example.com/carrot-soup");
  await form.getByRole("button", { name: "Fill in" }).click();
  await expect(form.getByText("Check the servings. The page says “12 cups”.")).toBeVisible();
  await expect(form.getByLabel("Their name")).toHaveValue("Ana Reyes");
  await form.getByLabel("Servings", { exact: true }).fill("4");
  await form.getByRole("button", { name: "Save recipe" }).click();
  await expect(form).toBeHidden();

  await page.getByRole("button", { name: "Open Website carrot soup" }).first().click();
  await page.getByRole("dialog", { name: "Website carrot soup" }).getByRole("button", { name: "Edit recipe" }).click();
  const editor = page.getByRole("dialog", { name: "Edit recipe" });
  await expect(editor.getByLabel(/Copy a recipe from a website/)).toHaveCount(0);
  await editor.getByLabel("Title", { exact: true }).fill("Our carrot soup");
  await editor.getByRole("button", { name: "Save changes" }).click();
  await expect(editor).toBeHidden();
  await page.getByRole("button", { name: "Open Our carrot soup" }).first().click();
  const recipe = page.getByRole("dialog", { name: "Our carrot soup" });
  await expect(recipe.getByText("By Ana Reyes", { exact: true })).toBeVisible();
  await expect(recipe.getByRole("link", { name: "See the original on recipes.example.com" }))
    .toHaveAttribute("href", "https://recipes.example.com/carrot-soup");
  await expect(recipe.locator(".recipe-columns ul").getByRole("listitem"))
    .toHaveText(["2 cups carrots — sliced", "salt — to taste"]);
});

test("a cook saves, finds, edits, restores, bins and recovers a recipe", async ({ page }) => {
  await signInWithSyntheticEmail(page, page.request, "everyday-cook@example.test", "Everyday Cook");

  await page.getByRole("button", { name: "Add a recipe" }).last().click();
  const form = page.getByRole("dialog", { name: "Add a recipe" });
  await form.getByLabel("Title", { exact: true }).fill("Lentil soup");
  await form.getByLabel("Description", { exact: true }).fill("The one for cold evenings.");
  await form.getByLabel("Amount 1", { exact: true }).fill("200 g");
  await form.getByLabel("Ingredient 1", { exact: true }).fill("red lentils");
  await form.getByLabel("Note 1", { exact: true }).fill("rinsed");
  await form.getByRole("button", { name: "Add an ingredient" }).click();
  await form.getByLabel("Amount 2", { exact: true }).fill("2");
  await form.getByLabel("Ingredient 2", { exact: true }).fill("carrots");
  await form.getByLabel("Step 1", { exact: true }).fill("Simmer until soft.");
  await form.getByLabel("Minutes for step 1 (optional)").fill("25");
  await form.getByLabel("Hands-off: I can walk away during step 1").check();
  await form.getByRole("button", { name: "Add an instruction step" }).click();
  await form.getByLabel("Step 2", { exact: true }).fill("Chop the carrots.");
  await form.getByRole("button", { name: "Move step 2 up" }).click();
  await form.getByLabel("Servings", { exact: true }).fill("4");
  await form.getByLabel("Prep (minutes)").fill("10");
  await form.getByLabel("Cook (minutes)").fill("35");
  await form.getByLabel("Tags (comma separated)").fill("winter, soup");
  await form.getByRole("button", { name: "Save recipe" }).click();
  await expect(form).toBeHidden();

  // It appears on Home straight away, and everything typed is there.
  await page.getByRole("button", { name: "Open Lentil soup" }).first().click();
  const recipe = page.getByRole("dialog", { name: "Lentil soup" });
  const ingredients = recipe.locator(".recipe-columns ul").getByRole("listitem");
  const steps = recipe.locator(".recipe-columns ol").getByRole("listitem");
  await expect(recipe.getByText("The one for cold evenings.")).toBeVisible();
  await expect(recipe.getByText("Prep 10 min · Cook 35 min")).toBeVisible();
  await expect(recipe.getByText("winter", { exact: true })).toBeVisible();
  await expect(recipe.getByText("soup", { exact: true })).toBeVisible();
  await expect(ingredients).toHaveText(["200 g red lentils — rinsed", "2 carrots"]);
  await expect(steps).toHaveText(["Chop the carrots.", "Simmer until soft. (25 min, hands-off)"]);

  // Cooking for more people changes the amounts, in cooking mode too.
  await recipe.getByLabel("Servings").fill("6");
  await expect(ingredients).toHaveText(["300 g red lentils — rinsed", "3 carrots"]);
  await recipe.getByRole("button", { name: "Start cooking mode" }).click();
  const cooking = page.locator("[data-cooking-mode]");
  await expect(cooking.getByText("300 g red lentils")).toBeVisible();
  await expect(cooking.getByRole("status")).toHaveText("Step 1 of 2");
  await expect(cooking.getByText("Chop the carrots.")).toBeVisible();
  await cooking.getByRole("button", { name: "Next step" }).click();
  await expect(cooking.getByText("Simmer until soft.")).toBeVisible();
  await page.keyboard.press("ArrowLeft");
  await expect(cooking.getByText("Chop the carrots.")).toBeVisible();
  await page.keyboard.press("ArrowRight");
  await expect(cooking.getByRole("status")).toHaveText("Step 2 of 2");
  await cooking.getByRole("button", { name: "Close cooking mode" }).click();
  await expect(cooking).toBeHidden();

  // Two edits in a row, so there is an older version to go back to.
  const edit = async (from: string, to: string) => {
    await page.getByRole("dialog", { name: from }).getByRole("button", { name: "Edit recipe" }).click();
    const editor = page.getByRole("dialog", { name: "Edit recipe" });
    await expect(editor.getByLabel("Title", { exact: true })).toHaveValue(from);
    await editor.getByLabel("Title", { exact: true }).fill(to);
    await editor.getByRole("button", { name: "Save changes" }).click();
    await expect(editor).toBeHidden();
    await page.getByRole("button", { name: `Open ${to}` }).first().click();
  };
  await edit("Lentil soup", "Spicy lentil soup");
  await edit("Spicy lentil soup", "Lentil stew");

  const stew = page.getByRole("dialog", { name: "Lentil stew" });
  await stew.getByText("Manage recipe").click();
  await stew.getByRole("button", { name: "Version history" }).click();
  const secondVersion = stew.locator(".passkey-row", { hasText: "Version 2: Spicy lentil soup" });
  await secondVersion.getByRole("button", { name: "Compare" }).click();
  await expect(stew.getByText('"Spicy lentil soup" → "Lentil stew"')).toBeVisible();
  const restoreQuestion = answerConfirmation(page, true);
  await secondVersion.getByRole("button", { name: "Restore" }).click();
  expect(await restoreQuestion).toContain("Restore version 2");
  const restored = page.getByRole("dialog", { name: "Spicy lentil soup" });
  await expect(restored).toBeVisible();
  await expect(restored.locator(".recipe-columns ul").getByRole("listitem"))
    .toHaveText(["200 g red lentils — rinsed", "2 carrots"]);
  await expect(restored.getByText("The one for cold evenings.")).toBeVisible();

  // Saying no keeps the recipe. Saying yes bins it, and the bin gives it back.
  const moveToTrash = restored.getByRole("button", { name: "Move to trash" });
  const refused = answerConfirmation(page, false);
  await moveToTrash.click();
  expect(await refused).toContain("Spicy lentil soup");
  await expect(moveToTrash).toBeEnabled();
  await expect(restored).toBeVisible();
  const agreed = answerConfirmation(page, true);
  await moveToTrash.click();
  await agreed;
  await expect(restored).toBeHidden();
  const card = page.getByRole("button", { name: "Open Spicy lentil soup" });
  await expect(card).toHaveCount(0);
  await page.reload();
  await page.getByRole("button", { name: "View recipe trash" }).click();
  await expect(card).toHaveCount(0);
  await page.locator(".recipe-trash .passkey-row", { hasText: "Spicy lentil soup" })
    .getByRole("button", { name: "Restore" }).click();
  await expect(card.first()).toBeVisible();
  await page.reload();
  await expect(card.first()).toBeVisible();
});

test("an edit from an out-of-date tab is refused instead of overwriting the newer one", async ({ page, context }) => {
  await signInWithSyntheticEmail(page, page.request, "two-tabs@example.test", "Two Tabs");
  const { id } = await post(page, "/api/recipes", recipeData("Dal"));
  const olderTab = await context.newPage();
  for (const tab of [page, olderTab]) {
    await tab.goto(`/recipe?id=${id}`);
    await tab.getByRole("button", { name: "Edit recipe" }).click();
  }
  const save = async (tab: Page, title: string) => {
    const form = tab.getByRole("dialog", { name: "Edit recipe" });
    await form.getByLabel("Title", { exact: true }).fill(title);
    await form.getByRole("button", { name: "Save changes" }).click();
    return form;
  };
  await expect(await save(page, "Dal with spinach")).toBeHidden();
  const refused = await save(olderTab, "Dal with potato");
  await expect(refused.getByText("This recipe changed elsewhere. Reload it before saving.")).toBeVisible();
  await expect(refused.getByLabel("Title", { exact: true })).toHaveValue("Dal with potato");
  await page.reload();
  await expect(page.getByRole("heading", { name: "Dal with spinach", exact: true })).toBeVisible();
});

test("a household shares a cookbook, cooks one meal on two phones, copies a recipe, hands a recipe over and signs out", async ({ page, browser }) => {
  const ownerName = "Household owner with a deliberately long display name";
  await signInWithSyntheticEmail(page, page.request, "household-owner@example.test", ownerName);
  const book = await post(page, "/api/cookbooks", { title: "Family suppers", description: "", visibility: "private" });
  const { id: recipeID } = await post(page, "/api/recipes", recipeData("Shared dal", [book.id]));

  await page.goto(`/cookbook?id=${book.id}`);
  await page.getByRole("button", { name: "Share and manage members" }).click();
  const members = page.getByRole("dialog", { name: "Cookbook members" });
  await members.getByLabel("Invite by email").fill("household-cousin@example.test");
  await members.getByRole("button", { name: "Create invitation" }).click();
  const invitationLink = members.getByRole("status").getByRole("link");
  const invitation = await invitationLink.getAttribute("href");

  const cousinContext = await browser.newContext({ baseURL });
  try {
    const cousin = await cousinContext.newPage();
    await cousin.goto(invitation!);
    const signIn = cousin.getByRole("dialog", { name: "Accept your invitation" });
    await signIn.getByLabel("Your name").fill("Cousin");
    await signIn.getByLabel("Email address").fill("household-cousin@example.test");
    await signIn.getByRole("button", { name: "Request sign-in link" }).click();
    await openCapturedSignInLink(cousin, "household-cousin@example.test");

    await cousin.goto(`/recipe?id=${recipeID}`);
    await expect(cousin.getByRole("heading", { name: "Shared dal", exact: true })).toBeVisible();
    await expect(cousin.getByRole("button", { name: "Edit recipe" })).toHaveCount(0);

    // Both open the same menu. What one does shows on the other's phone, without reloading.
    const menu = await post(page, "/api/menus", { title: "Friday supper", note: "" });
    await post(page, `/api/menus/${menu.id}/entries`, { recipe_id: recipeID, label: "", note: "", serving_note: "", version: 1 });
    await cousin.goto("/library?type=menus");
    await cousin.getByRole("link", { name: "Open Friday supper" }).click();
    await page.goto(`/menu?id=${menu.id}`);
    for (const person of [page, cousin]) await person.getByRole("button", { name: "Cook this meal" }).click();
    await page.getByLabel("People").fill("6");
    await expect(cousin.getByLabel("People")).toHaveValue("6");
    const cooking = (person: Page) => person.getByRole("dialog", { name: "Friday supper" });
    for (const person of [page, cousin]) await person.getByRole("button", { name: "Start cooking" }).click();
    await cooking(cousin).getByRole("button", { name: "Start Shared dal" }).click();
    await expect(cooking(page).getByText("Rinse the lentils.")).toBeVisible();
    await cooking(page).getByRole("button", { name: "Finish Shared dal" }).or(cooking(page).getByRole("button", { name: "Next step for Shared dal" })).click();
    await expect(cooking(cousin).getByText("Simmer until soft.")).toBeVisible();
    for (const person of [page, cousin]) {
      await person.keyboard.press("Escape");
      await person.getByRole("button", { name: "Shopping list" }).click();
    }
    const tick = (person: Page) => cooking(person).getByRole("checkbox").first();
    await tick(cousin).check();
    await expect(tick(page)).toBeChecked();
    await cousin.goto(`/recipe?id=${recipeID}`);
    await page.goto(`/cookbook?id=${book.id}`);

    await cousin.getByRole("button", { name: "Create a copy" }).click();
    await expect(cousin.getByText("Owned by you · Your copy")).toBeVisible();
    await expect(cousin.locator(".recipe-columns ol").getByRole("listitem"))
      .toHaveText(["Rinse the lentils.", "Simmer until soft."]);

    // The owner changes what the cousin may do, then removes them.
    await page.reload();
    await page.getByRole("button", { name: "Share and manage members" }).click();
    await members.getByLabel("Role for Cousin").selectOption("editor");
    await expect(members.getByText("household-cousin@example.test · editor")).toBeVisible();
    const removal = answerConfirmation(page, true);
    await members.locator(".passkey-row", { hasText: "Cousin" }).getByRole("button", { name: "Remove" }).click();
    expect(await removal).toContain("the recipes they added will leave it too");
    await expect(members.getByLabel("Role for Cousin")).toHaveCount(0);
    expect((await cousin.request.get(`/api/recipes/${recipeID}`)).status()).toBe(404);

    // Handing a recipe over asks first.
    await page.goto(`/recipe?id=${recipeID}`);
    await page.getByText("Manage recipe").click();
    await page.getByLabel("Transfer ownership to an existing account").fill("household-cousin@example.test");
    const transfer = page.getByRole("button", { name: "Transfer recipe" });
    const refused = answerConfirmation(page, false);
    await transfer.click();
    expect(await refused).toContain("household-cousin@example.test");
    expect((await cousin.request.get(`/api/recipes/${recipeID}`)).status()).toBe(404);
    const agreed = answerConfirmation(page, true);
    await transfer.click();
    await agreed;
    await expect(page).toHaveURL(/\/library(\?|$)/);
    expect((await cousin.request.get(`/api/recipes/${recipeID}`)).status()).toBe(200);
  } finally {
    await cousinContext.close();
  }

  // A long name mustn't push the menu off a tablet screen.
  await page.setViewportSize({ width: 768, height: 1024 });
  const accountButton = page.getByRole("button", { name: `${ownerName} account menu` });
  await expect(accountButton).toBeInViewport({ ratio: 1 });
  expect((await accountButton.boundingBox())!.width).toBeLessThan(200);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await openAccountMenu(page);
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByRole("link", { name: "Sign in" }).first()).toBeVisible();
  expect((await page.request.get("/api/auth/me")).status()).toBe(401);
});
