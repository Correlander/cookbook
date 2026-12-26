import { afterEach, expect, it, vi } from "vitest";
import { recipeSchema } from "../apiModels.ts";
import { sampleRecipe } from "../test/samples.ts";
import { parseReply, readErrorCode } from "./reply.ts";

afterEach(() => vi.restoreAllMocks());

it("shows the person a plain sentence and names the wrong field in the console", () => {
  const log = vi.spyOn(console, "error").mockImplementation(() => {});
  expect(() => parseReply(recipeSchema, { ...sampleRecipe(), servings: "four" }, "Could not load this recipe."))
    .toThrow("Could not load this recipe.");
  expect(String(log.mock.calls[0]?.[0])).toContain("servings");
});

it("opens a recipe saved without ingredients or steps, which the server sends as null", () => {
  const recipe = parseReply(recipeSchema, { ...sampleRecipe(), ingredients: null, steps: null }, "Could not load this recipe.");
  expect(recipe).toMatchObject({ ingredients: [], steps: [] });
});

it("survives a refusal that isn't JSON", async () => {
  expect(await readErrorCode(new Response("<html>", { status: 502 }))).toBeUndefined();
  expect(await readErrorCode(Response.json({ error: "version_conflict" }, { status: 409 }))).toBe("version_conflict");
});
