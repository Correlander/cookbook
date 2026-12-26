import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { SiteOffer } from "../../apiModels.ts";
import { sampleFollowedSite } from "../../test/samples.ts";
import ChooseFollowed from "./ChooseFollowed.tsx";

function recipe(id: string, title: string, ...cookbookIDs: string[]) {
  return { id, title, creator_name: "Ana", prep_time_minutes: 10, cook_time_minutes: 15, cookbook_ids: cookbookIDs };
}

const offer: SiteOffer = {
  site_name: "Chef Ana",
  site_host: "chef.example.com",
  recipe_count: 4,
  follow_id: "",
  choices: { everything: false, cookbook_ids: [], recipe_ids: [] },
  cookbooks: [{ id: "pasta", title: "Weeknight pasta", description: "" }, { id: "bread", title: "Bread at home", description: "" }],
  recipes: [recipe("ragu", "Ragu", "pasta"), recipe("orzo", "Orzo", "pasta"), recipe("rye", "Rye", "bread"), recipe("lemons", "Preserved lemons")],
};

function open(changes: Partial<SiteOffer> = {}, answers: { look?: () => Response; save?: () => Response } = {}) {
  const calls: { url: string; method: string; body: unknown }[] = [];
  const assign = vi.fn();
  vi.stubGlobal("location", { assign });
  vi.stubGlobal("fetch", vi.fn((url: string, init: RequestInit) => {
    calls.push({ url, method: init.method ?? "GET", body: JSON.parse(String(init.body)) });
    if (url.endsWith("/look")) return Promise.resolve(answers.look?.() ?? Response.json({ ...offer, ...changes }));
    return Promise.resolve(answers.save?.() ?? Response.json(sampleFollowedSite()));
  }));
  render(<ChooseFollowed address="chef.example.com" />);
  return { calls, assign };
}

const box = (name: RegExp) => screen.getByRole<HTMLInputElement>("checkbox", { name });
const choice = () => within(screen.getByRole("complementary", { name: "Your choice" })).getByRole("status").textContent;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("follows a whole cookbook and a single recipe, and says so in words first", async () => {
  const { calls, assign } = open();
  expect(await screen.findByRole("heading", { name: "What do you want from Chef Ana?" })).toBeTruthy();
  expect(choice()).toContain("Nothing yet");
  fireEvent.click(box(/^Weeknight pasta/));
  fireEvent.click(box(/^Rye/));
  expect(choice()).toBe("All of Weeknight pasta and Rye.");
  // The cookbook brings its recipes, so they can't be ticked apart from it.
  expect([box(/^Ragu/).checked, box(/^Ragu/).disabled]).toEqual([true, true]);
  expect(box(/^Preserved lemons/).checked).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Follow" }));
  await vi.waitFor(() => expect(assign).toHaveBeenCalledWith("/following?id=follow-1"));
  expect(calls.at(-1)).toEqual({
    url: "/api/following",
    method: "PUT",
    body: { address: "chef.example.com", everything: false, cookbook_ids: ["pasta"], recipe_ids: ["rye"] },
  });
});

it("ticks everything at once, and gives the earlier ticks back when that is undone", async () => {
  open();
  await screen.findByRole("heading", { name: "What do you want from Chef Ana?" });
  fireEvent.click(box(/^Rye/));
  fireEvent.click(box(/^Everything on this site/));
  expect(choice()).toBe("Everything on Chef Ana, including what it shares later.");
  expect([box(/^Weeknight pasta/).checked, box(/^Preserved lemons/).disabled]).toEqual([true, true]);
  fireEvent.click(box(/^Everything on this site/));
  expect(choice()).toBe("Rye.");
});

it("starts from what is followed now, and keeps choices the other site isn't sharing", async () => {
  const { calls } = open({ follow_id: "follow-1", choices: { everything: false, cookbook_ids: ["gone"], recipe_ids: ["rye"] } });
  await screen.findByRole("heading", { name: "What do you want from Chef Ana?" });
  expect(box(/^Rye/).checked).toBe(true);
  expect(screen.getByText(/One thing you chose earlier isn't shared right now/)).toBeTruthy();
  fireEvent.click(box(/^Rye/));
  fireEvent.click(box(/^Preserved lemons/));
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await vi.waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1]?.body).toMatchObject({ cookbook_ids: ["gone"], recipe_ids: ["lemons"] });
});

it("finds recipes by name or by their cookbook's name", async () => {
  open();
  const find = await screen.findByLabelText("Find a recipe");
  fireEvent.change(find, { target: { value: "lemon" } });
  expect(screen.queryByRole("checkbox", { name: /^Ragu/ })).toBeNull();
  expect(box(/^Preserved lemons/)).toBeTruthy();
  fireEvent.change(find, { target: { value: "bread" } });
  expect(box(/^Rye/)).toBeTruthy();
  fireEvent.change(find, { target: { value: "sushi" } });
  expect(screen.getByText("Nothing Chef Ana shares has that in its name.")).toBeTruthy();
});

it("saves nothing until something is ticked, and explains a refusal", async () => {
  const { calls, assign } = open({}, { save: () => Response.json({ error: "site_unreadable" }, { status: 422 }) });
  fireEvent.click(await screen.findByRole("button", { name: "Follow" }));
  expect(screen.getByRole("alert").textContent).toBe("Tick something first.");
  expect(calls).toHaveLength(1);
  fireEvent.click(box(/^Rye/));
  fireEvent.click(screen.getByRole("button", { name: "Follow" }));
  await vi.waitFor(() => expect(screen.getByRole("alert").textContent).toContain("couldn't be read"));
  expect(screen.getByRole("button", { name: "Follow" })).toHaveProperty("disabled", false);
  expect(assign).not.toHaveBeenCalled();
});

it("offers the address again when the site can't be followed", async () => {
  open({}, { look: () => Response.json({ error: "not_offered" }, { status: 422 }) });
  expect((await screen.findByRole("alert")).textContent).toContain("doesn't share anything with the public");
  expect(screen.getByLabelText("Follow another Cookbook site")).toHaveProperty("value", "chef.example.com");
});
