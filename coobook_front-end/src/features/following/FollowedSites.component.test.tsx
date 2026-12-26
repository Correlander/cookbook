import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { sampleFollowedSite } from "../../test/samples.ts";
import FollowedSites from "./FollowedSites.tsx";

const chef = sampleFollowedSite({
  recipe_count: 3,
  news_count: 1,
  cookbooks: [{ id: "chef-book", title: "Weeknight pasta", description: "", recipe_count: 2, news_count: 1 }],
  others: { recipe_count: 1, news_count: 0 },
});

function stubFollowing(list: unknown) {
  const fetched = vi.fn(() => Promise.resolve(Response.json(list)));
  vi.stubGlobal("fetch", fetched);
  return fetched;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("shows family members where followed recipes come from, without controls to change it", async () => {
  stubFollowing({ can_manage: false, sites: [chef] });
  render(<FollowedSites />);
  expect(await screen.findAllByText("From Chef Ana (chef.example.com)")).toHaveLength(2);
  expect(screen.getByText("2 recipes · 1 new or changed")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open Weeknight pasta from Chef Ana" }).getAttribute("href")).toBe("/following?id=follow-1&cookbook=chef-book");
  expect(screen.getByRole("heading", { name: "Single recipes" })).toBeTruthy();
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.queryByRole("link", { name: /Change what we follow/ })).toBeNull();
});

it("stays out of the way when nothing is followed and the reader cannot change that", async () => {
  const fetched = stubFollowing({ can_manage: false, sites: [] });
  const { container } = render(<FollowedSites />);
  await vi.waitFor(() => expect(fetched).toHaveBeenCalledTimes(1));
  await Promise.resolve();
  expect(container.textContent).toBe("");
});

it("lets a site manager change a site's choices or give another site's address", async () => {
  stubFollowing({ can_manage: true, sites: [chef] });
  render(<FollowedSites />);
  const change = await screen.findByRole("link", { name: "Change what we follow from Chef Ana" });
  expect(change.getAttribute("href")).toBe("/following?choose=chef.example.com");
  const address = screen.getByLabelText("Follow another Cookbook site");
  const form = address.closest("form");
  expect([form?.getAttribute("action"), address.getAttribute("name")]).toEqual(["/following", "choose"]);
  expect(screen.getByRole("button", { name: "See what they share" })).toBeTruthy();
});
