import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ShareRecipe from "./ShareRecipe.tsx";

const address = `${window.location.origin}/recipe?id=soup%261`;

function share(status: number, writeText = vi.fn(() => Promise.resolve())) {
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const fetchPublic = vi.fn(() => Promise.resolve(new Response(null, { status })));
  vi.stubGlobal("fetch", fetchPublic);
  render(<ShareRecipe recipeID="soup&1" />);
  fireEvent.click(screen.getByRole("button", { name: "Share" }));
  return { writeText, fetchPublic };
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("copies a public recipe's link and says anyone can use it", async () => {
  const { writeText, fetchPublic } = share(200);
  expect((await screen.findByRole("status")).textContent).toContain("Anyone can open it");
  expect(writeText).toHaveBeenCalledWith(address);
  expect(fetchPublic).toHaveBeenCalledWith("/api/public/recipes/soup%261");
});

it("warns that a private recipe's link won't open for others", async () => {
  share(404);
  const message = (await screen.findByRole("status")).textContent;
  expect(message).toContain("isn’t public");
  expect(message).not.toContain("Anyone");
});

it("promises nothing when it can't check, and shows a link it can't copy", async () => {
  share(500, vi.fn(() => Promise.reject(new Error("blocked"))));
  expect((await screen.findByRole("status")).textContent).toBe(`Copy this link: ${address}`);
});
