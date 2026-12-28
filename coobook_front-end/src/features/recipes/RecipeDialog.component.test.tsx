import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { PublicRecipeDetail, Recipe } from "../../apiModels.ts";
import RecipeDialog from "./RecipeDialog.tsx";

const recipe: Recipe = {
  id: "recipe-1",
  owner_id: "owner-1",
  creator_name: "Avery Cook",
  creator_attributions: [
    {
      subject_kind: "local",
      profile: { id: "profile-1", public_name: "Avery Cook", visibility: "instance" },
      role: "creator",
      provenance: "self_asserted_at_creation",
    },
    {
      subject_kind: "external_claim",
      name_claim: "Avery Cook",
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
  can_edit: false,
  can_delete: false,
  version: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

const publicRecipe: PublicRecipeDetail = {
  id: "public-recipe",
  creator_name: "Legacy Cook",
  title: "Tomato soup",
  description: "A warm soup.",
  ingredients: [{ name: "Tomato" }],
  steps: [{ text: "Cook." }],
  servings: 2,
  prep_time_minutes: 5,
  cook_time_minutes: 10,
  tags: [],
  version: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

function renderRecipeDialog(currentRecipe: Recipe | PublicRecipeDetail, currentUserID: string | null) {
  return render(
    <RecipeDialog
      recipe={currentRecipe}
      currentUserID={currentUserID}
      onClose={vi.fn()}
      onEdit={vi.fn()}
      onRestored={vi.fn()}
      onDelete={vi.fn(async () => {})}
      onTransfer={vi.fn()}
      canEdit={false}
      canDelete={false}
      canFork={false}
      presentation="page"
    />,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("keeps legacy text separate while linking only explicit local typed attribution", () => {
  renderRecipeDialog(recipe, "reader-1");

  expect(screen.getByText("By Avery Cook")).toBeTruthy();
  const credits = screen.getByRole("region", { name: "Recipe creator credits" });
  expect(within(credits).getByRole("link", { name: "Avery Cook" }).getAttribute("href"))
    .toBe("/creator?id=profile-1");
  expect(within(credits).getByText("Unverified creator claim: Avery Cook")).toBeTruthy();
  expect(within(credits).getByText("Creator · Self-reported when added")).toBeTruthy();
  expect(within(credits).getByText("Contributor · Imported claim")).toBeTruthy();
  expect(within(credits).getAllByRole("link")).toHaveLength(1);
});

it("does not render typed profile links for the anonymous public projection", () => {
  renderRecipeDialog(publicRecipe, null);

  expect(screen.getByText("By Legacy Cook")).toBeTruthy();
  expect(screen.queryByRole("region", { name: "Recipe creator credits" })).toBeNull();
  expect(screen.queryByRole("link", { name: "Legacy Cook" })).toBeNull();
});

it("links a copy saved from another site to its original, but not a copy made here", () => {
  const { unmount } = renderRecipeDialog({ ...recipe, source_recipe_id: "https://chef.example.com/recipe?id=soup" }, "owner-1");
  expect(screen.getByText(/A copy of a recipe by Avery Cook/)).toBeTruthy();
  expect(screen.getByRole("link", { name: "See the original on chef.example.com" }).getAttribute("href"))
    .toBe("https://chef.example.com/recipe?id=soup");
  unmount();
  renderRecipeDialog({ ...recipe, source_recipe_id: "recipe-0" }, "owner-1");
  expect(screen.queryByRole("link", { name: /See the original/ })).toBeNull();
});

it("says that restoring a version makes the recipe public, and only then confirms it", async () => {
  const current: Recipe = { ...recipe, can_edit: true, version: 3 };
  const revision = (version: number, visibility: string) => ({ id: `revision-${version}`, version, title: "Tomato soup", editor_name: "Avery", visibility, created_at: "2026-01-01T00:00:00Z" });
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.endsWith("/revisions")) return Promise.resolve(Response.json([revision(3, "private"), revision(2, "public"), revision(1, "private")]));
    if (init?.method === "POST") return Promise.resolve(Response.json({ error: "visibility_owner_only" }, { status: 403 }));
    return Promise.resolve(Response.json({}, { status: 404 }));
  });
  vi.stubGlobal("fetch", fetchMock);
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
  render(
    <RecipeDialog recipe={current} currentUserID="owner-1" onClose={vi.fn()} onEdit={vi.fn()} onRestored={vi.fn()} onDelete={vi.fn()} onTransfer={vi.fn()} canEdit canDelete={false} canFork={false} />,
  );
  fireEvent.click(screen.getByRole("button", { name: "Version history", hidden: true }));
  const [publicVersion, privateVersion] = await screen.findAllByRole("button", { name: "Restore", hidden: true });
  const sent = () => fetchMock.mock.calls.filter(([, init]) => init?.method === "POST").map(([, init]) => JSON.parse(String(init?.body)) as unknown);

  fireEvent.click(publicVersion);
  await screen.findByText(/Only the recipe’s owner can restore this version/);
  expect(confirm.mock.lastCall?.[0]).toContain("makes the recipe public again");
  expect(sent()).toEqual([{ expected_version: 3, confirm_public_access: true }]);

  await waitFor(() => expect(privateVersion.hasAttribute("disabled")).toBe(false));
  fireEvent.click(privateVersion);
  await waitFor(() => expect(sent()).toHaveLength(2));
  expect(confirm.mock.lastCall?.[0]).toBe("Restore version 1 as a new revision?");
  expect(sent()[1]).toEqual({ expected_version: 3 });
});
