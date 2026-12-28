import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type {
  Cookbook,
  PublicCookbook,
  PublicCookbookRecipe,
  Recipe,
} from "../../apiModels";
import CookbookDetail from "./CookbookDetail.tsx";

const cookbook: Cookbook = {
  id: "cookbook-1",
  title: "Family table",
  description: "Meals we keep.",
  visibility: "private",
  owner_id: "owner-1",
  creator_attributions: [
    {
      subject_kind: "local",
      profile: {
        id: "book-profile",
        public_name: "Collection keeper",
        visibility: "private",
      },
      role: "creator",
      provenance: "local_record_creation",
    },
  ],
};

const recipe: Recipe = {
  id: "recipe-1",
  owner_id: "owner-1",
  creator_name: "Legacy Cook",
  creator_attributions: [
    {
      subject_kind: "local",
      profile: {
        id: "recipe-profile",
        public_name: "Recipe Adapter",
        visibility: "instance",
      },
      role: "adapter",
      provenance: "adapter_source",
    },
    {
      subject_kind: "external_claim",
      name_claim: "Recipe Adapter",
      role: "contributor",
      provenance: "portable_claim",
    },
  ],
  title: "Tomato soup",
  description: "A warm soup.",
  ingredients: [{ name: "Tomato" }],
  steps: [{ text: "Cook." }],
  servings: 2,
  prep_time_minutes: 5,
  cook_time_minutes: 10,
  tags: [],
  visibility: "private",
  can_edit: true,
  can_delete: true,
  version: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

const publicCookbook: PublicCookbook = {
  id: "public-book",
  title: "Summer table",
  description: "Seasonal recipes.",
  recipe_count: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

const publicRecipe: PublicCookbookRecipe = {
  id: "public-recipe",
  creator_name: "Legacy Cook",
  title: "Tomato salad",
  description: "Fresh and simple.",
  ingredients: [{ name: "Tomatoes" }],
  steps: [{ text: "Slice." }],
  servings: 2,
  prep_time_minutes: 5,
  cook_time_minutes: 0,
  tags: [],
  visibility: "public",
  version: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("separates collection creator from recipe credits and keeps recipe cards non-interactive inside anchors", async () => {
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const url = String(input);
    if (url.startsWith("/api/recipes?cookbook_id=cookbook-1"))
      return Promise.resolve(jsonResponse([recipe]));
    if (
      url ===
      "/api/library/cookbook-bookmarks/status?local_cookbook_id=cookbook-1"
    )
      return Promise.resolve(jsonResponse({ saved: false }));
    return Promise.resolve(jsonResponse({}, 404));
  });
  vi.stubGlobal("fetch", fetchMock);

  render(
    <CookbookDetail
      initialBook={cookbook}
      mode="authenticated"
      currentUserID="reader-1"
    />,
  );

  const collectionCredits = await screen.findByRole("region", {
    name: "Cookbook creator credits",
  });
  expect(
    within(collectionCredits).getByText(
      "Collection creator · Recorded when the cookbook was created",
    ),
  ).toBeTruthy();
  expect(
    within(collectionCredits)
      .getByRole("link", { name: "Collection keeper" })
      .getAttribute("href"),
  ).toBe("/creator?id=book-profile");

  const recipeCard = await screen.findByRole("link", {
    name: "Open Tomato soup",
  });
  expect(recipeCard.textContent).toContain("By Legacy Cook");
  expect(recipeCard.textContent).toContain("Adapted by Recipe Adapter");
  expect(recipeCard.textContent).toContain("With help from Recipe Adapter (unverified)");
  expect(recipeCard.querySelector("a")).toBeNull();
  expect(screen.queryByRole("link", { name: "Recipe Adapter" })).toBeNull();
  expect(
    screen.getByRole("button", { name: "Save Family table to Library" }),
  ).toBeTruthy();
  expect(
    fetchMock.mock.calls.some(([input]) =>
      String(input).startsWith("/api/library/cookbook-bookmarks?"),
    ),
  ).toBe(false);
});

it("keeps public cookbook recipes on their independent legacy text projection", async () => {
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    if (String(input).startsWith("/api/public/cookbooks/public-book/recipes?"))
      return Promise.resolve(jsonResponse([publicRecipe]));
    return Promise.resolve(jsonResponse({}, 404));
  });
  vi.stubGlobal("fetch", fetchMock);

  render(
    <CookbookDetail
      initialBook={publicCookbook}
      mode="public"
      currentUserID={null}
    />,
  );

  const recipeCard = await screen.findByRole("link", {
    name: "Open Tomato salad",
  });
  expect(recipeCard.textContent).toContain("By Legacy Cook");
  expect(
    screen.queryByRole("region", { name: "Cookbook creator credits" }),
  ).toBeNull();
  expect(
    screen.queryByRole("region", { name: "Recipe creator credits" }),
  ).toBeNull();
  expect(screen.queryByRole("link", { name: "Legacy Cook" })).toBeNull();
  expect(
    screen.getByRole("link", { name: "Sign in to save this cookbook" }),
  ).toBeTruthy();
  expect(
    fetchMock.mock.calls.some(([input]) =>
      String(input).includes("/api/library/cookbook-bookmarks/status"),
    ),
  ).toBe(false);
});

it("uses the bounded status read to show saved state without scanning the Library", async () => {
  const calls: string[] = [];
  const fetchMock = vi.fn((input: RequestInfo | URL) => {
    const url = String(input);
    calls.push(url);
    if (url.startsWith("/api/public/cookbooks/public-book/recipes?"))
      return Promise.resolve(jsonResponse([publicRecipe]));
    if (
      url ===
      "/api/library/cookbook-bookmarks/status?local_cookbook_id=public-book"
    )
      return Promise.resolve(
        jsonResponse({ saved: true, bookmark_id: "saved-later-page" }),
      );
    return Promise.resolve(jsonResponse({}, 404));
  });
  vi.stubGlobal("fetch", fetchMock);

  render(
    <CookbookDetail
      initialBook={{ ...cookbook, id: "public-book", title: "Summer table" }}
      mode="authenticated"
      currentUserID="reader-1"
    />,
  );

  expect(
    await screen.findByRole("button", {
      name: "Remove Summer table from Library",
    }),
  ).toBeTruthy();
  expect(calls).toContain(
    "/api/library/cookbook-bookmarks/status?local_cookbook_id=public-book",
  );
  expect(
    calls.some((url) => url.startsWith("/api/library/cookbook-bookmarks?")),
  ).toBe(false);
});

function stubFamilyCookbook(recipes: Recipe[]) {
  const removed: string[] = [];
  vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (init?.method === "DELETE") {
      removed.push(url);
      return Promise.resolve(jsonResponse({ status: "recipe_removed" }));
    }
    if (url.startsWith("/api/recipes?cookbook_id=cookbook-1"))
      return Promise.resolve(jsonResponse(recipes));
    return Promise.resolve(jsonResponse({ saved: false }));
  }));
  return removed;
}

it("offers adding a recipe only to people who may", async () => {
  stubFamilyCookbook([recipe]);
  const view = render(
    <CookbookDetail
      initialBook={{ ...cookbook, can_add_recipes: true }}
      mode="authenticated"
      currentUserID="editor-1"
    />,
  );
  expect(
    screen.getByRole("link", { name: "Add a recipe" }).getAttribute("href"),
  ).toBe("/create?type=recipes&cookbook=cookbook-1");
  await screen.findByRole("link", { name: "Open Tomato soup" });
  expect(screen.queryByRole("button", { name: /out of this cookbook/ })).toBeNull();
  view.unmount();

  render(
    <CookbookDetail
      initialBook={{ ...cookbook, can_add_recipes: false }}
      mode="authenticated"
      currentUserID="viewer-1"
    />,
  );
  await screen.findByRole("link", { name: "Open Tomato soup" });
  expect(screen.queryByRole("link", { name: "Add a recipe" })).toBeNull();
});

it("lets the cookbook's owner take out a relative's recipe after confirming", async () => {
  const theirs: Recipe = { ...recipe, id: "recipe-2", title: "Adam's bread" };
  delete theirs.owner_id;
  const removed = stubFamilyCookbook([recipe, theirs]);
  const confirm = vi.fn(() => false);
  vi.stubGlobal("confirm", confirm);
  render(
    <CookbookDetail
      initialBook={{ ...cookbook, can_add_recipes: true }}
      mode="authenticated"
      currentUserID="owner-1"
    />,
  );
  const button = await screen.findByRole("button", {
    name: "Take Adam's bread out of this cookbook",
  });
  expect(screen.getAllByRole("button", { name: /out of this cookbook/ })).toHaveLength(1);
  fireEvent.click(button);
  expect(removed).toEqual([]);

  confirm.mockReturnValue(true);
  fireEvent.click(button);
  await waitFor(() =>
    expect(screen.queryByRole("link", { name: "Open Adam's bread" })).toBeNull(),
  );
  expect(removed).toEqual(["/api/cookbooks/cookbook-1/recipes/recipe-2"]);
  expect(screen.getByRole("link", { name: "Open Tomato soup" })).toBeTruthy();
});

it("asks before the owner deletes a cookbook, and says when it failed", async () => {
  const removed = stubFamilyCookbook([recipe]);
  const confirm = vi.fn(() => false);
  vi.stubGlobal("confirm", confirm);
  render(<CookbookDetail initialBook={cookbook} mode="authenticated" currentUserID="owner-1" />);
  await screen.findByRole("link", { name: "Open Tomato soup" });
  expect(screen.queryByRole("button", { name: "Leave cookbook" })).toBeNull();

  fireEvent.click(screen.getByRole("button", { name: "Delete cookbook" }));
  expect(confirm).toHaveBeenCalledWith(expect.stringContaining("No recipe is deleted"));
  expect(removed).toEqual([]);

  confirm.mockReturnValue(true);
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response("{}", { status: 500 }))));
  fireEvent.click(screen.getByRole("button", { name: "Delete cookbook" }));
  expect(await screen.findByText("Could not delete this cookbook.")).toBeTruthy();
});

it("offers leaving only to someone who was invited", async () => {
  stubFamilyCookbook([recipe]);
  const { rerender } = render(
    <CookbookDetail key="reader" initialBook={cookbook} mode="authenticated" currentUserID="reader-1" />,
  );
  await screen.findByRole("link", { name: "Open Tomato soup" });
  expect(screen.queryByRole("button", { name: "Leave cookbook" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Delete cookbook" })).toBeNull();

  rerender(
    <CookbookDetail key="member" initialBook={{ ...cookbook, is_member: true }} mode="authenticated" currentUserID="reader-1" />,
  );
  expect(await screen.findByRole("button", { name: "Leave cookbook" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Delete cookbook" })).toBeNull();
});
