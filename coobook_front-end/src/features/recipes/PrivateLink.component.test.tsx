import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import PrivateLink from "./PrivateLink.tsx";

const made = "2026-12-27T12:00:00Z";

/** Answers each request in turn and records its method. */
function show(replies: [body: object, status?: number][], isPublic = false) {
  const methods: string[] = [];
  vi.stubGlobal("fetch", vi.fn((path: string, init: RequestInit) => {
    expect(path).toBe("/api/recipes/soup%261/share-link");
    const [body, status] = replies[methods.push(String(init.method)) - 1];
    return Promise.resolve(new Response(JSON.stringify(body), { status: status ?? 200 }));
  }));
  render(<PrivateLink recipeID="soup&1" isPublic={isPublic} />);
  return methods;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("makes a link, copies it and stops it", async () => {
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const methods = show([[{ allowed: true }], [{ allowed: true, created_at: made, token: "SECRET" }], [{ allowed: true }]]);
  fireEvent.click(await screen.findByRole("button", { name: "Make a private link" }));
  const address = `${window.location.origin}/shared#SECRET`;
  expect((await screen.findByLabelText<HTMLInputElement>("Private link")).value).toBe(address);
  fireEvent.click(screen.getByRole("button", { name: "Copy private link" }));
  expect((await screen.findByRole("status")).textContent).toBe("Private link copied.");
  expect(writeText).toHaveBeenCalledWith(address);
  fireEvent.click(screen.getByRole("button", { name: "Stop sharing" }));
  expect(await screen.findByText("The private link no longer opens this recipe.")).toBeTruthy();
  expect(screen.queryByLabelText("Private link")).toBeNull();
  expect(methods).toEqual(["GET", "POST", "DELETE"]);
});

it("says a new link stops the one that exists", async () => {
  show([[{ allowed: true, created_at: made }]]);
  expect(await screen.findByRole("button", { name: "Make a new link" })).toBeTruthy();
  expect(screen.getByText(/A new link stops that one/)).toBeTruthy();
});

it("says who can allow links when the site doesn't", async () => {
  show([[{ allowed: false }]]);
  expect(await screen.findByText(/ask whoever runs this site/)).toBeTruthy();
  expect(screen.queryByRole("button")).toBeNull();
});

it("only mentions a public recipe's link when it has one", async () => {
  const methods = show([[{ allowed: true }]], true);
  await vi.waitFor(() => expect(methods).toHaveLength(1));
  await Promise.resolve();
  expect(screen.queryByText("Private link")).toBeNull();
  cleanup();
  show([[{ allowed: true, created_at: made }]], true);
  expect(await screen.findByRole("button", { name: "Stop sharing" })).toBeTruthy();
});

it("doesn't claim a link stopped when the server refused", async () => {
  show([[{ allowed: true, created_at: made }], [{ error: "storage_error" }, 500]]);
  fireEvent.click(await screen.findByRole("button", { name: "Stop sharing" }));
  expect(await screen.findByText("Could not change the private link. Try again.")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Stop sharing" })).toBeTruthy();
});
