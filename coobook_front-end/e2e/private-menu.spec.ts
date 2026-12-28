import { expect, test } from "@playwright/test";
import type { Browser, BrowserContext, Page } from "@playwright/test";
import { signInWithSyntheticEmail } from "./auth";

const baseURL = process.env.PLAYWRIGHT_BASE_URL ?? "http://127.0.0.1:4178";

async function openContext(browser: Browser): Promise<{ context: BrowserContext; page: Page }> {
  const context = await browser.newContext({ baseURL });
  return { context, page: await context.newPage() };
}

async function createPrivateRecipe(page: Page, title: string): Promise<{ id: string }> {
  const response = await page.request.post("/api/recipes", {
    headers: { Origin: baseURL },
    data: {
      title,
      description: "Private menu journey fixture.",
      servings: 2,
      prep_time_minutes: 5,
      cook_time_minutes: 10,
      tags: [],
      visibility: "private",
      edit_policy: "owner_only",
      cookbook_ids: [],
      ingredients: [{ name: "Tomato", quantity: "2" }],
      steps: [{ text: "Cook the tomatoes." }, { text: "Season with salt." }],
      initial_publication: { publication_state: "unpublished" },
    },
  });
  expect(response.status()).toBe(200);
  const value: unknown = await response.json();
  if (!value || typeof value !== "object" || !("id" in value) || typeof value.id !== "string")
    throw new Error("The recipe API returned an invalid private recipe.");
  return { id: value.id };
}

async function tabTo(page: Page, target: import("@playwright/test").Locator): Promise<void> {
  for (let step = 0; step < 20; step++) {
    if (await target.evaluate((element) => element === document.activeElement)) return;
    await page.keyboard.press("Tab");
  }
  await expect(target).toBeFocused();
}

test("ordinary owners create, order, reopen, and cook from private menus while other members can only cook from them", async ({ browser }) => {
  const creator = await openContext(browser);
  let reader: { context: BrowserContext; page: Page } | undefined;
  let anonymous: { context: BrowserContext; page: Page } | undefined;
  let recipe: { id: string } | undefined;
  let menuID = "";
  let menuTitle = "";
  let menuCreateSucceeded = false;
  let menuCreateBody = "";
  let primaryFailure: unknown;
  const cleanupFailures: string[] = [];

  try {
    await creator.page.goto("/");
    const creatorUser = await signInWithSyntheticEmail(creator.page, creator.page.request, "private-menu-creator@example.test", "Private menu creator");
    expect(creatorUser.is_admin).toBe(false);
    recipe = await createPrivateRecipe(creator.page, `Private menu recipe ${Date.now()}`);

    await creator.page.goto("/create?type=menus");
    creator.page.on("request", (request) => {
      if (new URL(request.url()).pathname === "/api/menus" && request.method() === "POST") menuCreateBody = request.postData() ?? "";
    });
    creator.page.on("response", (response) => {
      const request = response.request();
      if (new URL(response.url()).pathname === "/api/menus" && request.method() === "POST" && response.status() === 201)
        menuCreateSucceeded = true;
    });
    menuTitle = `Dinner menu ${Date.now()}-${Math.random().toString(36).slice(2)}`;
    const menuForm = creator.page.getByRole("dialog").locator("form");
    const menuNote = menuForm.getByLabel("Note", { exact: true });
    const creatorCredit = creator.page.getByRole("combobox", { name: "Whose menu is it?" });
    await tabTo(creator.page, menuNote);
    await expect(menuNote).toBeVisible();
    await expect(menuNote).toBeInViewport();
    await expect(menuNote).toHaveCSS("outline-width", "3px");
    await expect(menuNote).toHaveCSS("outline-color", "rgb(0, 0, 0)");
    await expect(menuNote).toHaveCSS("outline-offset", "3px");
    await expect(menuNote).toHaveCSS("box-shadow", "rgb(255, 255, 255) 0px 0px 0px 3px");
    await tabTo(creator.page, creatorCredit);
    await expect(creatorCredit).toBeVisible();
    await expect(creatorCredit).toBeInViewport();
    await expect(creatorCredit).toHaveCSS("outline-width", "3px");
    await expect(creatorCredit).toHaveCSS("outline-color", "rgb(0, 0, 0)");
    await expect(creatorCredit).toHaveCSS("outline-offset", "3px");
    await expect(creatorCredit).toHaveCSS("box-shadow", "rgb(255, 255, 255) 0px 0px 0px 3px");
    await menuForm.getByLabel("Title", { exact: true }).fill(menuTitle);
    await menuNote.fill("Keep the courses in order.");
    await creatorCredit.selectOption("local_profile");
    await creator.page.getByRole("button", { name: "Create menu" }).click();
    await expect(creator.page).toHaveURL(/\/menu\?id=[a-f0-9]{32}$/);
    menuID = new URL(creator.page.url()).searchParams.get("id") ?? "";
    expect(menuID).toMatch(/^[a-f0-9]{32}$/);
    await expect(creator.page.getByRole("heading", { name: menuTitle })).toBeVisible();
    expect(JSON.parse(menuCreateBody)).toMatchObject({ creator_attribution: { kind: "local_profile" } });
    const staticShell = await creator.page.request.get(`/menu?id=${menuID}`);
    expect(staticShell.status()).toBe(200);
    expect(staticShell.headers()["cache-control"]).toBe("no-store");
    expect(staticShell.headers()["content-security-policy"]).toContain("script-src 'self'");
    expect(await staticShell.text()).not.toContain("Dinner menu");

    const picker = creator.page.getByRole("searchbox", { name: "Search local recipes" });
    await picker.fill("Private menu recipe");
    await creator.page.getByRole("button", { name: new RegExp(`Add Private menu recipe`) }).click();
    const firstEntry = creator.page.getByRole("form", { name: /Add Private menu recipe/ });
    await firstEntry.getByLabel("Label", { exact: true }).fill("First course");
    await firstEntry.getByLabel("Note", { exact: true }).fill("Serve first.");
    await firstEntry.getByLabel("Serving note", { exact: true }).fill("Two portions.");
    await firstEntry.getByRole("button", { name: "Add recipe to menu" }).click();
    // Adding the first course clears the picker, so wait for that before using it again.
    await expect(creator.page.getByText("Serve first.")).toBeVisible();
    await expect(firstEntry).toBeHidden();

    await picker.fill("Private menu recipe");
    await creator.page.getByRole("button", { name: new RegExp(`Add Private menu recipe`) }).click();
    const secondEntry = creator.page.getByRole("form", { name: /Add Private menu recipe/ });
    await secondEntry.getByLabel("Label", { exact: true }).fill("Second course");
    await secondEntry.getByLabel("Note", { exact: true }).fill("Serve second.");
    await secondEntry.getByRole("button", { name: "Add recipe to menu" }).click();
    await expect(creator.page.getByText("Serve first.")).toBeVisible();
    await expect(creator.page.getByText("Serve second.")).toBeVisible();
    await creator.page.getByRole("button", { name: "Move Second course up" }).click();
    const orderedEntries = creator.page.locator("article[aria-labelledby='menu-title-heading'] ol > li");
    const secondCourse = orderedEntries.filter({ has: creator.page.getByRole("heading", { name: "Second course", exact: true }) });
    const firstCourse = orderedEntries.filter({ has: creator.page.getByRole("heading", { name: "First course", exact: true }) });
    await expect(secondCourse).toBeVisible();
    await expect(firstCourse).toBeVisible();
    await expect(secondCourse).toHaveCount(1);
    await expect(firstCourse).toHaveCount(1);
    await expect.poll(() => secondCourse.evaluate((entry) => Array.from(entry.parentElement?.children ?? []).indexOf(entry))).toBe(0);
    await expect.poll(() => firstCourse.evaluate((entry) => Array.from(entry.parentElement?.children ?? []).indexOf(entry))).toBe(1);

    await creator.page.getByRole("button", { name: "Edit menu" }).click();
    const editMenuForm = creator.page.getByRole("dialog").locator("form");
    await editMenuForm.getByLabel("Title", { exact: true }).fill("Dinner menu revised");
    await creator.page.getByRole("button", { name: "Save menu" }).click();
    await expect(creator.page.getByRole("heading", { name: "Dinner menu revised" })).toBeVisible();
    await creator.page.reload();
    await expect(creator.page.getByRole("heading", { name: "Dinner menu revised" })).toBeVisible();
    await expect(secondCourse.getByText("Serve second.", { exact: true })).toBeVisible();

    await creator.page.goto("/library?type=menus");
    await expect(creator.page.getByRole("link", { name: "Open Dinner menu revised" })).toBeVisible();
    await expect(creator.page.getByText("Yours · 2 recipes")).toBeVisible();
    await creator.page.getByRole("link", { name: "Open Dinner menu revised" }).click();
    await expect(creator.page).toHaveURL(new RegExp(`/menu\\?id=${menuID}$`));
    const recipeLink = firstCourse.getByRole("link", { name: /Private menu recipe/ });
    await expect(recipeLink).toHaveCount(1);
    await recipeLink.click();
    const cookingOpener = creator.page.getByRole("button", { name: "Start cooking mode" });
    await expect(cookingOpener).toBeVisible();
    await cookingOpener.click();
    const cookingDialog = creator.page.getByRole("dialog").filter({
      has: creator.page.getByText("Cooking mode", { exact: true }),
    });
    await expect(cookingDialog).toBeVisible();
    expect(await cookingDialog.evaluate((dialog) => dialog.closest('.cooking-backdrop')?.parentElement === document.body)).toBe(true);
    await expect(cookingDialog).toHaveAccessibleName(/Private menu recipe/);
    await expect(cookingDialog.getByText("Cooking mode", { exact: true })).toBeVisible();
    await expect(cookingDialog.getByRole("button", { name: "Next step" })).toBeVisible();
    await creator.page.keyboard.press("Tab");
    const portaledFocusedControl = creator.page.locator(":focus");
    await expect(portaledFocusedControl).toBeVisible();
    expect(await portaledFocusedControl.evaluate((control) => control.closest('[role="dialog"]') !== null)).toBe(true);
    const portaledFocusStyle = await portaledFocusedControl.evaluate((control) => {
      const style = getComputedStyle(control);
      return { outlineWidth: style.outlineWidth, outlineColor: style.outlineColor, outlineOffset: style.outlineOffset, boxShadow: style.boxShadow };
    });
    expect(portaledFocusStyle).toEqual({
      outlineWidth: "3px",
      outlineColor: "rgb(0, 0, 0)",
      outlineOffset: "3px",
      boxShadow: "rgb(255, 255, 255) 0px 0px 0px 3px",
    });
    await cookingDialog.getByRole("button", { name: "Close cooking mode" }).click();
    await expect(cookingOpener).toBeFocused();
    await cookingOpener.click();
    await expect(cookingDialog).toBeVisible();
    await cookingDialog.getByRole("button", { name: "Next step" }).click();
    await expect(cookingDialog.getByRole("status")).toHaveText("Step 2 of 2");
    await expect(cookingDialog.getByRole("heading", { name: "Season with salt." })).toBeVisible();
    await expect(cookingDialog.getByRole("button", { name: "Finished" })).toBeVisible();

    reader = await openContext(browser);
    await reader.page.goto("/");
    const readerUser = await signInWithSyntheticEmail(reader.page, reader.page.request, "private-menu-reader@example.test", "Private menu reader");
    expect(readerUser.is_admin).toBe(false);
    const readerAPI = await reader.page.request.get(`/api/menus/${menuID}`, { headers: { Origin: baseURL } });
    expect(readerAPI.status()).toBe(200);
    expect(await readerAPI.text()).toContain("Private menu recipe ");
    await reader.page.goto(`/menu?id=${menuID}`);
    await expect(reader.page.getByRole("heading", { name: "Dinner menu revised" })).toBeVisible();
    await expect(reader.page.getByText("This recipe is no longer available.")).toHaveCount(0);
    await expect(reader.page.getByRole("link", { name: /Private menu recipe/ }).first()).toBeVisible();
    await expect(reader.page.getByRole("button", { name: "Delete menu" })).toHaveCount(0);

    anonymous = await openContext(browser);
    const anonymousAPI = await anonymous.page.request.get(`/api/menus/${menuID}`, { headers: { Origin: baseURL } });
    expect(anonymousAPI.status()).toBe(401);
    await anonymous.page.goto(`/menu?id=${menuID}`);
    await expect(anonymous.page.getByRole("heading", { name: "Sign in to view this menu" })).toBeVisible();
    await expect(anonymous.page.getByRole("heading", { name: "Dinner menu revised" })).toHaveCount(0);
  } catch (error) {
    primaryFailure = error;
  } finally {
    const originHeaders = { Origin: baseURL };
    if (!menuID && menuCreateSucceeded) {
      try {
        const page = await creator.page.request.get("/api/library/menus?limit=100&offset=0", { headers: originHeaders });
        if (!page.ok()) cleanupFailures.push(`Could not rediscover created menu for cleanup (HTTP ${page.status()}).`);
        else {
          const value: unknown = await page.json();
          if (!value || typeof value !== "object" || !("menus" in value) || !Array.isArray(value.menus))
            cleanupFailures.push("Could not parse the owner menu list while rediscovering the created menu for cleanup.");
          else {
            const created = value.menus.find((menu) => menu && typeof menu === "object" && "title" in menu && menu.title === menuTitle);
            if (!created || typeof created !== "object" || !("id" in created) || typeof created.id !== "string")
              cleanupFailures.push("The successful menu creation was not found in the first owner menu page during cleanup.");
            else menuID = created.id;
          }
        }
      } catch (error) {
        cleanupFailures.push(error instanceof Error ? error.message : "Menu cleanup rediscovery failed.");
      }
    }
    if (menuID) {
      try {
        const latest = await creator.page.request.get(`/api/menus/${menuID}`, { headers: originHeaders });
        if (!latest.ok()) cleanupFailures.push(`Could not read created menu for cleanup (HTTP ${latest.status()}).`);
        else {
          const value: unknown = await latest.json();
          if (!value || typeof value !== "object" || !("version" in value) || typeof value.version !== "number")
            cleanupFailures.push("Could not parse created menu version for cleanup.");
          else {
            const deletion = await creator.page.request.delete(`/api/menus/${menuID}?version=${value.version}`, { headers: originHeaders });
            if (deletion.status() !== 200) cleanupFailures.push(`Created menu cleanup failed (HTTP ${deletion.status()}).`);
          }
        }
      } catch (error) {
        cleanupFailures.push(error instanceof Error ? error.message : "Menu cleanup failed.");
      }
    }
    if (recipe) {
      try {
        const deletion = await creator.page.request.delete(`/api/recipes/${recipe.id}`, { headers: originHeaders });
        if (!deletion.ok()) cleanupFailures.push(`Created recipe cleanup failed (HTTP ${deletion.status()}).`);
      } catch (error) {
        cleanupFailures.push(error instanceof Error ? error.message : "Recipe cleanup failed.");
      }
    }
    await anonymous?.context.close();
    await reader?.context.close();
    await creator.context.close();
  }
  if (primaryFailure) {
    if (cleanupFailures.length && primaryFailure instanceof Error)
      primaryFailure.message += `\nCleanup also reported: ${cleanupFailures.join("; ")}`;
    throw primaryFailure;
  }
  if (cleanupFailures.length) throw new Error(cleanupFailures.join("; "));
});
