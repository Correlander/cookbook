/// <reference types="node" />

import { expect, test } from "@playwright/test";
import type { Browser, BrowserContext, Page } from "@playwright/test";
import { signInWithSyntheticEmail } from "./auth";

const baseURL = process.env.PLAYWRIGHT_BASE_URL ?? "http://127.0.0.1:4178";

async function savePrivateProfile(page: Page, publicName: string): Promise<void> {
  const response = await page.request.put("/api/account/creator-profile", {
    headers: { Origin: baseURL },
    data: { public_name: publicName, bio: "", visibility: "private" },
  });
  expect(response.status()).toBe(200);
}

async function attemptCleanup(
  failures: string[],
  label: string,
  operation: () => Promise<void>,
): Promise<void> {
  try {
    await operation();
  } catch (error) {
    failures.push(`${label}: ${error instanceof Error ? error.message : "cleanup failed"}`);
  }
}

async function updatePublicInstance(
  page: Page,
  publicInstance: boolean,
): Promise<void> {
  const response = await page.request.patch("/api/admin/settings", {
    headers: { Origin: baseURL },
    data: {
      public_instance: publicInstance,
      ...(publicInstance ? { confirm_publication: true } : {}),
    },
  });
  expect(response.status()).toBe(200);
}

async function openSignedInContext(browser: Browser): Promise<{
  context: BrowserContext;
  page: Page;
}> {
  const context = await browser.newContext({ baseURL });
  return { context, page: await context.newPage() };
}

test("owners can publish and withdraw a public recipe without losing owner access", async ({
  browser,
  page,
}) => {
  const admin = await openSignedInContext(browser);
  let adminContextChangedPublicSetting = false;
  let originalPublicInstance: boolean | undefined;
  let anonymousContext: BrowserContext | undefined;
  let anonymousPage: Page | undefined;
  let profilePage: Page | undefined;
  let publisherProfileTouched = false;
  let publisherProfileID = "";
  let title = "";
  let recipeId = "";
  let primaryFailure: unknown;
  let publicationWrites = 0;

  try {
    await test.step("Admin setup and public browsing setting", async () => {
      await admin.page.goto("/");
      const adminUser = await signInWithSyntheticEmail(
        admin.page,
        admin.page.request,
        "admin-recipe-publication@example.test",
        "Synthetic Admin",
      );
      expect(adminUser.is_admin).toBe(true);
      const settingsResponse = await admin.page.request.get("/api/admin/settings");
      expect(settingsResponse.status()).toBe(200);
      const settings = (await settingsResponse.json()) as {
        public_instance: boolean;
      };
      originalPublicInstance = settings.public_instance;
      if (!originalPublicInstance) {
        await updatePublicInstance(admin.page, true);
        adminContextChangedPublicSetting = true;
      }
    });

    await test.step("Recipe owner sign-in and creation", async () => {
      await signInWithSyntheticEmail(
        page,
        page.request,
        `publication-owner-${Date.now()}@example.test`,
        "Synthetic Recipe Owner",
      );
      page.on("request", (request) => {
        if (request.method() === "PUT" && new URL(request.url()).pathname.endsWith("/publication"))
          publicationWrites += 1;
      });
      const profileResponse = await page.request.get("/api/account/creator-profile");
      expect(profileResponse.status()).toBe(200);
      const currentProfile = (await profileResponse.json()) as { profile: unknown };
      expect(currentProfile.profile).toBeNull();
      await page.getByRole("button", { name: "Add a recipe" }).last().click();
      const recipeForm = page.getByRole("dialog", { name: "Add a recipe" });
      await page.getByLabel("Title").fill(`Publication proof ${Date.now()}`);
      title = await page.getByLabel("Title").inputValue();
      await page.getByLabel("Ingredient 1", { exact: true }).fill(
        "Synthetic tomatoes",
      );
      await page.getByLabel("Step 1", { exact: true }).fill("Slice the tomatoes.");
      await expect(recipeForm.getByLabel("Whose recipe is it?")).toHaveValue("local_profile");
      // Stay unnamed, so publishing below still needs a completed profile.
      await recipeForm.getByLabel("Your name on recipes").fill("");
      await page.getByLabel("Who can see it?").selectOption("public_unpublished");
      await page.getByRole("checkbox", { name: /anyone can read/i }).check();
      const createResponsePromise = page.waitForResponse(
        (response) =>
          response.request().method() === "POST" &&
          new URL(response.url()).pathname === "/api/recipes",
      );
      await page.getByRole("button", { name: "Save recipe" }).click();
      const createResponse = await createResponsePromise;
      expect(createResponse.status()).toBe(200);
      const createdRecipe = (await createResponse.json()) as {
        id: string;
        title: string;
      };
      expect(createdRecipe.title).toBe(title);
      recipeId = createdRecipe.id;
      publisherProfileTouched = true;

      anonymousContext = await browser.newContext({ baseURL });
      anonymousPage = await anonymousContext.newPage();
    });

    const anonPage = anonymousPage!;
    const anonymousPolicyRequests: string[] = [];
    await test.step("Confirm unpublished recipe stays anonymous-hidden", async () => {
      anonPage.on("request", (request) => {
        if (request.url().includes(`/api/recipes/${recipeId}/publication`))
          anonymousPolicyRequests.push(request.url());
      });
      const beforePublish = await anonPage.request.get(
        "/api/public/recipes?limit=24&offset=0",
      );
      expect(beforePublish.status()).toBe(200);
      const unpublishedRows = (await beforePublish.json()) as Array<{
        id: string;
        title: string;
      }>;
      expect(unpublishedRows.some((recipe) => recipe.id === recipeId)).toBe(false);
    });

    await test.step("Open owner recipe dialog", async () => {
      const recipeCard = page.getByRole("button", { name: `Open ${title}` });
      await expect(recipeCard).toBeVisible();
      await recipeCard.click({ timeout: 5_000 });
      await expect(page.getByRole("dialog", { name: title })).toBeVisible();
    });

    const publicationResponsePromise = page.waitForResponse(
      (response) =>
        response.request().method() === "GET" &&
        new URL(response.url()).pathname ===
          `/api/recipes/${recipeId}/publication`,
    );
    await test.step("Open owner publication settings", async () => {
      const recipeDialog = page.getByRole("dialog", { name: title });
      const managePublication = recipeDialog.getByRole("button", {
        name: "Manage publication",
      });
      await recipeDialog.getByText("Manage recipe").click();
      await expect(managePublication).toBeVisible();
      await expect(managePublication).toBeEnabled();
      await managePublication.click();
    });

    await test.step("Verify owner publication GET and strong ETag", async () => {
      const publicationResponse = await publicationResponsePromise;
      expect(publicationResponse.status()).toBe(200);
      const etag = publicationResponse.headers()["etag"] ?? "";
      expect(
        /^"sha256:[a-f0-9]{64}"$/.test(etag),
        "owner publication GET returns a strong ETag through the same-origin proxy",
      ).toBe(true);
    });

    await test.step("Confirm publication controls are ready", async () => {
      await expect(page.getByText("Current status")).toBeVisible();
      const currentStatus = page
        .locator("dl > div")
        .filter({ has: page.getByText("Current status", { exact: true }) })
        .locator("dd");
      await expect(currentStatus).toHaveText("Not published");
      const publicationState = page.getByLabel("Public browsing status");
      await expect(publicationState).toBeVisible();
      await expect(publicationState).toBeEnabled();
      await publicationState.selectOption("published");
    });

    await test.step("Show private profile setup after denied publish, then resubmit explicitly", async () => {
      const publishResponsePromise = page.waitForResponse(
        (response) =>
          response.request().method() === "PUT" &&
          new URL(response.url()).pathname ===
            `/api/recipes/${recipeId}/publication`,
      );
      await page.getByRole("button", { name: "Save publication settings" }).click();
      const denied = await publishResponsePromise;
      expect(denied.status()).toBe(409);
      expect(await denied.json()).toEqual({ error: "publisher_profile_required" });
      expect(publicationWrites).toBe(1);
      await expect(page.getByRole("dialog", { name: title })).toBeVisible();
      await expect(page.getByLabel("Public browsing status")).toHaveValue("published");
      const profilePagePromise = page.context().waitForEvent("page");
      await page.getByRole("link", { name: "Set up your creator profile (opens in a new tab)" }).click();
      profilePage = await profilePagePromise;
      await expect(profilePage).toHaveURL(/\/account\/creator-profile$/);
      const name = `Private publisher ${Date.now()}`;
      await profilePage.getByLabel("Public name").fill(name);
      await expect(profilePage.getByLabel("Profile visibility")).toHaveValue("private");
      publisherProfileTouched = true;
      await profilePage.getByRole("button", { name: "Save profile" }).click();
      await expect(profilePage.getByRole("status")).toContainText("Creator profile saved.");
      const selfProfileResponse = await page.request.get("/api/account/creator-profile");
      expect(selfProfileResponse.status()).toBe(200);
      const selfProfile = (await selfProfileResponse.json()) as { profile: { id: string; visibility: string } };
      expect(selfProfile.profile.visibility).toBe("private");
      publisherProfileID = selfProfile.profile.id;
      expect((await page.request.get(`/api/creator-profiles/${publisherProfileID}`)).status()).toBe(200);
      expect((await anonPage.request.get(`/api/creator-profiles/${publisherProfileID}`)).status()).toBe(401);

      const retryPromise = page.waitForResponse(
        (response) => response.request().method() === "PUT" &&
          new URL(response.url()).pathname === `/api/recipes/${recipeId}/publication`,
      );
      await page.getByRole("button", { name: "Save publication settings" }).click();
      expect((await retryPromise).status()).toBe(200);
      expect(publicationWrites).toBe(2);
      const ownerRead = await page.request.get(`/api/recipes/${recipeId}`);
      expect(ownerRead.status()).toBe(200);
    });

    await test.step("Verify anonymous published list and detail", async () => {
      await anonPage.goto("/");
      await expect(
        anonPage.getByRole("button", { name: `Open ${title}` }),
      ).toBeVisible();
      await anonPage
        .getByRole("button", { name: `Open ${title}` })
        .click();
      await expect(
        anonPage.getByRole("dialog", { name: title }),
      ).toBeVisible();
      await expect(
        anonPage.getByText("Manage recipe"),
      ).toHaveCount(0);
      expect(anonymousPolicyRequests).toEqual([]);
    });

    await test.step("Give other recipe apps the published recipe from its link", async () => {
      await anonPage.goto(`/recipe?id=${recipeId}`);
      await expect(anonPage.getByRole("heading", { name: title, exact: true })).toBeVisible();
      // An app reads the page as it is sent, without running its scripts.
      const sent = await (await anonPage.request.get(`/recipe?id=${recipeId}`)).text();
      const data = /<script type="application\/ld\+json">(.*?)<\/script>/.exec(sent)?.[1];
      expect(JSON.parse(data ?? "null")).toMatchObject({
        "@type": "Recipe",
        name: title,
        url: `${baseURL}/recipe?id=${recipeId}`,
        recipeIngredient: ["Synthetic tomatoes"],
        recipeInstructions: [{ "@type": "HowToStep", text: "Slice the tomatoes." }],
      });
    });

    await test.step("Withdraw and preserve owner access", async () => {
      await page.getByLabel("Public browsing status").selectOption("withdrawn");
      await page
        .getByRole("checkbox", { name: /withdrawing hides this recipe/i })
        .check();
      const withdrawResponsePromise = page.waitForResponse(
        (response) =>
          response.request().method() === "PUT" &&
          new URL(response.url()).pathname ===
            `/api/recipes/${recipeId}/publication`,
      );
      await page.getByRole("button", { name: "Save publication settings" }).click();
      expect((await withdrawResponsePromise).status()).toBe(200);

      await anonPage.goto("/");
      await expect(
        anonPage.getByRole("button", { name: `Open ${title}` }),
      ).toHaveCount(0);
      expect(
        (await anonPage.request.get("/api/public/recipes?limit=24&offset=0")).status(),
      ).toBe(200);
      expect((await page.request.get(`/api/recipes/${recipeId}`)).status()).toBe(200);
      const ownersPage = await page.request.get(`/recipe?id=${recipeId}`);
      expect(ownersPage.status()).toBe(200);
      expect(await ownersPage.text()).not.toContain("ld+json");
    });
  } catch (error) {
    primaryFailure = error;
  }
  const cleanupFailures: string[] = [];
  if (recipeId)
    await attemptCleanup(cleanupFailures, "Delete recipe fixture", async () => {
      const response = await page.request.delete(`/api/recipes/${recipeId}`, { headers: { Origin: baseURL } });
      expect(response.status()).toBe(200);
    });
  if (publisherProfileTouched)
    await attemptCleanup(cleanupFailures, "Reset owner profile", async () => savePrivateProfile(page, ""));
  const profileTab = profilePage;
  if (profileTab)
    await attemptCleanup(cleanupFailures, "Close profile tab", () => profileTab.close());
  if (adminContextChangedPublicSetting && originalPublicInstance === false)
    await attemptCleanup(cleanupFailures, "Restore public-instance setting", async () => updatePublicInstance(admin.page, false));
  const contexts = [anonymousContext, admin.context].filter((context): context is BrowserContext => Boolean(context));
  const closeResults = await Promise.allSettled(contexts.map((context) => context.close()));
  closeResults.forEach((result) => {
    if (result.status === "rejected") cleanupFailures.push(`Close browser context: ${result.reason instanceof Error ? result.reason.message : "cleanup failed"}`);
  });
  if (primaryFailure) {
    if (primaryFailure instanceof Error && cleanupFailures.length)
      primaryFailure.message += `\nCleanup also reported: ${cleanupFailures.join("; ")}`;
    throw primaryFailure;
  }
  if (cleanupFailures.length) throw new Error(cleanupFailures.join("; "));
});

test("someone without an account opens a private recipe by its link, until it is stopped", async ({ browser, page }) => {
  const admin = await openSignedInContext(browser);
  const visitor = await browser.newContext({ baseURL });
  const allowLinks = (allowed: boolean) =>
    admin.page.request.patch("/api/admin/settings", { headers: { Origin: baseURL }, data: { share_links_enabled: allowed } });
  try {
    await signInWithSyntheticEmail(admin.page, admin.page.request, "admin-recipe-publication@example.test", "Synthetic Admin");
    await signInWithSyntheticEmail(page, page.request, "link-sharer@example.test", "Link Sharer");
    const created = await page.request.post("/api/recipes", {
      headers: { Origin: baseURL },
      data: { title: "Gran's secret stew", ingredients: [{ name: "beans", quantity: "200 g" }], steps: [{ text: "Simmer slowly." }], servings: 4, visibility: "private" },
    });
    expect(created.ok()).toBe(true);
    const { id } = (await created.json()) as { id: string };
    const photo = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAACAAAAAYCAIAAAAUMWhjAAAAJElEQVR4nGPYGmNFU8QwasGoBaMWjFowasGoBaMWjFowNCwAAI7D4S5cH655AAAAAElFTkSuQmCC", "base64");
    const uploaded = await page.request.put(`/api/recipes/${id}/image`, {
      headers: { Origin: baseURL },
      multipart: { image: { name: "stew.png", mimeType: "image/png", buffer: photo } },
    });
    expect(uploaded.status()).toBe(200);

    await page.goto(`/recipe?id=${id}`);
    await page.getByRole("button", { name: "Share", exact: true }).click();
    await expect(page.getByText(/ask whoever runs this site/)).toBeVisible();
    expect((await allowLinks(true)).status()).toBe(200);
    await page.reload();
    await page.getByRole("button", { name: "Share", exact: true }).click();
    await page.getByRole("button", { name: "Make a private link" }).click();
    const link = await page.getByLabel("Private link", { exact: true }).inputValue();

    const reader = await visitor.newPage();
    const requested: string[] = [];
    reader.on("request", (request) => requested.push(`${request.url()} ${request.headers().referer ?? ""}`));
    await reader.goto(link);
    await expect(reader.getByRole("heading", { name: "Gran's secret stew", level: 2 })).toBeVisible();
    await expect(reader.getByText("Simmer slowly.")).toBeVisible();
    await expect.poll(() => reader.locator(".recipe-dialog__image").evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(32);
    // No address or referrer carries the link's secret.
    const secret = link.split("#")[1];
    expect(requested.filter((line) => line.includes(secret))).toEqual([]);
    expect((await visitor.request.get(`/api/public/recipes/${id}`)).status()).toBe(404);

    await page.getByRole("button", { name: "Stop sharing" }).click();
    await expect(page.getByText("The private link no longer opens this recipe.")).toBeVisible();
    await reader.reload();
    await expect(reader.getByRole("heading", { name: "This link doesn’t open a recipe" })).toBeVisible();
  } finally {
    await allowLinks(false);
    await admin.context.close();
    await visitor.close();
  }
});
