import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import FollowedCookbooks from "./FollowedCookbooks.tsx";

const pasta = {
  id: "follow-1",
  title: "Weeknight pasta",
  description: "",
  site_name: "Chef Ana",
  site_host: "chef.example.com",
  source_url: "https://chef.example.com/cookbook?id=chef-book",
  state: "ok",
  recipe_count: 2,
  offered_recipe_count: 2,
  news_count: 1,
  last_read_at: "2026-12-25T09:00:00Z",
};

function stubFollowing(list: unknown, onFollow?: () => Response) {
  const calls: { method: string; body: unknown }[] = [];
  vi.stubGlobal("fetch", vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
    calls.push({ method: init?.method ?? "GET", body: init?.body });
    return Promise.resolve(init?.method === "POST" && onFollow ? onFollow() : Response.json(list));
  }));
  return calls;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("shows family members where a followed cookbook comes from, without controls to change it", async () => {
  stubFollowing({ can_manage: false, cookbooks: [pasta] });
  render(<FollowedCookbooks />);
  expect(await screen.findByText("From Chef Ana (chef.example.com)")).toBeTruthy();
  expect(screen.getByText("2 recipes · 1 new or changed")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open Weeknight pasta" }).getAttribute("href")).toBe("/following?id=follow-1");
  expect(screen.queryByRole("button")).toBeNull();
});

it("stays out of the way when nothing is followed and the reader cannot change that", async () => {
  const calls = stubFollowing({ can_manage: false, cookbooks: [] });
  const { container } = render(<FollowedCookbooks />);
  await vi.waitFor(() => expect(calls).toHaveLength(1));
  await Promise.resolve();
  expect(container.textContent).toBe("");
});

it("lets a site manager follow a cookbook by its address and explains a refusal", async () => {
  let refused = true;
  const calls = stubFollowing({ can_manage: true, cookbooks: [] }, () =>
    refused ? Response.json({ error: "cookbook_not_offered" }, { status: 422 }) : Response.json(pasta, { status: 201 }));
  render(<FollowedCookbooks />);
  const address = await screen.findByLabelText("Follow a cookbook on another Cookbook site");
  fireEvent.change(address, { target: { value: pasta.source_url } });
  fireEvent.click(screen.getByRole("button", { name: "Follow" }));
  expect((await screen.findByRole("alert")).textContent).toContain("make the cookbook public");
  refused = false;
  fireEvent.click(screen.getByRole("button", { name: "Follow" }));
  expect(await screen.findByRole("link", { name: "Open Weeknight pasta" })).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
  expect(calls.at(-1)).toEqual({ method: "POST", body: JSON.stringify({ address: pasta.source_url }) });
});
