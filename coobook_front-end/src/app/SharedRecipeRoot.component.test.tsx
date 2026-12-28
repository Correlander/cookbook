import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import SharedRecipeRoot from "./SharedRecipeRoot.tsx";
import { samplePublicConfig, sampleRecipe } from "../test/samples.ts";

/** A server whose link GOOD opens a recipe with a photo. */
function open(token: string, status = 200) {
  window.history.replaceState(null, "", `/shared#${token}`);
  const sent: string[] = [];
  vi.stubGlobal("fetch", vi.fn((path: string, init?: RequestInit) => {
    if (path === "/api/public/config") return Promise.resolve(new Response(JSON.stringify(samplePublicConfig())));
    if (!path.startsWith("/api/public/shared-recipe")) return Promise.resolve(new Response("null", { status: 401 }));
    const link = new Headers(init?.headers).get("Authorization");
    sent.push(`${path} ${link}`);
    if (link !== "Bearer GOOD") return Promise.resolve(new Response("{}", { status: 404 }));
    return Promise.resolve(path.endsWith("/photo")
      // jsdom's FileReader only takes jsdom's own Blob, not the one Response makes.
      ? Object.assign(new Response(), { blob: () => Promise.resolve(new Blob(["photo"], { type: "image/webp" })) })
      : new Response(JSON.stringify(sampleRecipe({ title: "Gran's stew", steps: [{ text: "Simmer" }], image: "/api/public/shared-recipe/photo" })), { status }));
  }));
  const page = render(<SharedRecipeRoot />);
  return { sent, page };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

it("shows the recipe and photo to read and cook, and offers nothing else", async () => {
  const { sent, page } = open("GOOD");
  expect(await screen.findByRole("heading", { name: "Gran's stew" })).toBeTruthy();
  expect(screen.getByText("Shared with you by private link")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Start cooking mode" })).toBeTruthy();
  for (const action of ["Share", "Edit recipe", "Create a copy"]) expect(screen.queryByRole("button", { name: action })).toBeNull();
  await vi.waitFor(() => expect(page.container.querySelector("img")?.src).toMatch(/^data:image\/webp/));
  expect(sent).toEqual(["/api/public/shared-recipe Bearer GOOD", "/api/public/shared-recipe/photo Bearer GOOD"]);
});

it.each(["STOPPED", "", "not a link"])("explains a link that opens nothing: %j", async (token) => {
  open(token);
  expect(await screen.findByRole("heading", { name: "This link doesn’t open a recipe" })).toBeTruthy();
});

it("doesn't blame the link when the server fails", async () => {
  open("GOOD", 500);
  expect(await screen.findByRole("heading", { name: "Could not load this recipe" })).toBeTruthy();
});

it("opens another link pasted into the same tab", async () => {
  open("STOPPED");
  await screen.findByRole("heading", { name: "This link doesn’t open a recipe" });
  act(() => {
    window.location.hash = "GOOD";
    window.dispatchEvent(new HashChangeEvent("hashchange"));
  });
  expect(await screen.findByRole("heading", { name: "Gran's stew" })).toBeTruthy();
});
