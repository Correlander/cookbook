import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ShareRecipe from "./ShareRecipe.tsx";

const address = `${window.location.origin}/recipe?id=soup%261`;

function share(status: number, writeText = vi.fn(() => Promise.resolve()), embedStatus = 404) {
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const fetchPublic = vi.fn((path: string) => Promise.resolve(new Response(null, { status: path.includes("/embed?") ? embedStatus : status })));
  vi.stubGlobal("fetch", fetchPublic);
  render(<ShareRecipe recipeID="soup&1" title={'Mum\'s "best" <soup>'} isOwner={false} />);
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

it("offers code for another website, for a card or the full recipe", async () => {
  const { writeText } = share(200, undefined, 200);
  const code = () => screen.getByLabelText<HTMLTextAreaElement>("Code to paste").value;
  await screen.findByText("Show it on another website");
  const pasted = () => new DOMParser().parseFromString(code(), "text/html").body;
  expect(pasted().children).toHaveLength(1);
  const frame = pasted().querySelector("iframe");
  expect(frame?.title).toBe('Mum\'s "best" <soup>');
  expect(frame?.getAttribute("src")).toBe(`${window.location.origin}/api/public/embed?id=soup%261`);

  fireEvent.click(screen.getByRole("radio", { name: "The full recipe" }));
  expect(pasted().querySelector("iframe")?.getAttribute("src")).toBe(`${window.location.origin}/api/public/embed?id=soup%261&full`);
  fireEvent.click(screen.getByRole("button", { name: "Copy code" }));
  expect(await screen.findByText("Code copied.")).toBeTruthy();
  expect(writeText).toHaveBeenLastCalledWith(code());
});

it.each([[200, 404], [404, 200]])("offers no code when the recipe answers %i and the embed %i", async (recipe, embed) => {
  const { fetchPublic } = share(recipe, undefined, embed);
  await screen.findByRole("status");
  await vi.waitFor(() => expect(fetchPublic).toHaveBeenCalledTimes(recipe === 200 ? 2 : 1));
  await Promise.resolve();
  expect(screen.queryByText("Show it on another website")).toBeNull();
});
