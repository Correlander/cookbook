import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { sampleFollowedSite } from "../test/samples.ts";
import FollowingRoot from "./FollowingRoot.tsx";

const member = { id: "member", email: "member@example.test", display_name: "Member", is_admin: false };
const summary = { creator_name: "Ana", prep_time_minutes: 5, cook_time_minutes: 60, step_count: 1 };
const site = sampleFollowedSite({
  recipe_count: 2,
  news_count: 1,
  cookbooks: [{ id: "chef-book", title: "Weeknight pasta", description: "", recipe_count: 1, news_count: 1 }],
  others: { recipe_count: 1, news_count: 0 },
  recipes: [
    { ...summary, id: "ragu", title: "Ragu", news: "new", cookbook_ids: ["chef-book"] },
    { ...summary, id: "rye", title: "Rye", cookbook_ids: [] },
  ],
});
const ragu = {
  id: "ragu", title: "Ragu", creator_name: "Ana", description: "", ingredients: [{ name: "tomatoes" }], steps: [{ text: "Simmer" }],
  servings: 4, prep_time_minutes: 5, cook_time_minutes: 60, tags: [], version: 1, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
};

function open(search: string, options: { signedIn?: boolean; canManage?: boolean; followed?: object } = {}) {
  window.history.replaceState(null, "", `/following${search}`);
  const calls: string[] = [];
  vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL) => {
    const url = String(input);
    calls.push(url);
    if (url === "/api/auth/me") return Promise.resolve(options.signedIn === false ? Response.json({}, { status: 401 }) : Response.json(member));
    if (url === "/api/following") return Promise.resolve(Response.json({ can_manage: options.canManage ?? false, sites: [site] }));
    if (url === "/api/following/follow-1") return Promise.resolve(Response.json({ ...site, ...options.followed }));
    if (url === "/api/following/follow-1/recipes/ragu") return Promise.resolve(Response.json(ragu));
    return Promise.resolve(Response.json({ error: "not_found" }, { status: 404 }));
  }));
  render(<FollowingRoot />);
  return calls;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
});

it("lists a followed cookbook's recipes, marks news, and names the other site", async () => {
  open("?id=follow-1&cookbook=chef-book");
  expect(await screen.findByRole("heading", { name: "Weeknight pasta" })).toBeTruthy();
  expect(screen.getByText("Following · from Chef Ana (chef.example.com)")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open Ragu" }).getAttribute("href")).toBe("/following?id=follow-1&cookbook=chef-book&recipe=ragu");
  expect(screen.getByText("New")).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Open Rye" })).toBeNull();
  expect(screen.getByRole("link", { name: "See it on chef.example.com" }).getAttribute("href")).toBe("https://chef.example.com/cookbook?id=chef-book");
  expect(screen.queryByRole("button", { name: "Stop following this site" })).toBeNull();
});

it("lists everything followed on a site together", async () => {
  open("?id=follow-1");
  expect(await screen.findByRole("heading", { name: "Chef Ana" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open Ragu" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open Rye" })).toBeTruthy();
});

it("gives site managers the controls", async () => {
  open("?id=follow-1", { canManage: true });
  expect(await screen.findByRole("button", { name: "Stop following this site" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Check for new recipes" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "Change what we follow" }).getAttribute("href")).toBe("/following?choose=chef.example.com");
});

it("opens a followed recipe to cook from, with its source and nothing that changes it", async () => {
  open("?id=follow-1&recipe=ragu");
  expect(await screen.findByText("From Chef Ana (chef.example.com)")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Start cooking mode" })).toBeTruthy();
  expect(screen.getByRole("link", { name: "See it on chef.example.com" }).getAttribute("href")).toBe("https://chef.example.com/recipe?id=ragu");
  for (const name of [/edit/i, /trash/i])
    expect(screen.queryByRole("button", { name })).toBeNull();
});

it("says so when a copy cannot be saved, and lets the reader try again", async () => {
  open("?id=follow-1&recipe=ragu");
  fireEvent.click(await screen.findByRole("button", { name: "Save a copy to my recipes" }));
  expect((await screen.findByRole("alert")).textContent).toBe("Could not save a copy of this recipe.");
  expect(screen.getByRole("button", { name: "Save a copy to my recipes" })).toHaveProperty("disabled", false);
});

it("says so when the other site has stopped sharing", async () => {
  open("?id=follow-1", { followed: { state: "withdrawn", recipes: undefined, recipe_count: 0, cookbooks: [], others: { recipe_count: 0, news_count: 0 } } });
  expect(await screen.findByText(/no longer shares anything with the public/)).toBeTruthy();
});

it("asks a signed-out visitor to sign in without requesting followed recipes", async () => {
  const calls = open("?id=follow-1", { signedIn: false });
  expect(await screen.findByRole("heading", { name: "Sign in to see these recipes" })).toBeTruthy();
  expect(calls.some((url) => url.startsWith("/api/following"))).toBe(false);
});
