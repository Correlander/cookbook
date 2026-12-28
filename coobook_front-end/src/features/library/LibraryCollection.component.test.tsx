import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import LibraryCollection from "./LibraryCollection.tsx";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it("links to menus and says whose they are, without save or sharing actions", () => {
  const menu = { id: "a".repeat(32), title: "Dinner plan", note: "Friday", yours: true, version: 1, created_at: "2026-11-04T20:00:00Z", updated_at: "2026-11-04T21:00:00Z", entries: [] };
  render(<LibraryCollection type="menus" page={{ items: [{ menu }], total: 1, limit: 24, offset: 0 }} userID="owner" busyBookmarkID="" onBookmarkChange={vi.fn()} onMutationUncertain={vi.fn()} onRemoveUnavailable={vi.fn()} />);
  expect(screen.getByRole("link", { name: "Open Dinner plan" }).getAttribute("href")).toBe(`/menu?id=${menu.id}`);
  expect(screen.getByText("Yours · 0 recipes")).toBeTruthy();
  expect(screen.queryByRole("button")).toBeNull();
  expect(document.body.textContent).not.toContain("shared with you");
});

it("renders course owner labels, canonical links, and removable redacted references", () => {
  const remove = vi.fn();
  render(<LibraryCollection type="courses" userID="owner-1" busyBookmarkID="" onBookmarkChange={vi.fn()} onMutationUncertain={vi.fn()} onRemoveUnavailable={remove} page={{
    total: 2, limit: 24, offset: 0, items: [
      { availability: "available", relationships: ["owned"], course: { id: "course-1", owner_id: "owner-1", owner_name: "Current Custodian", title: "Bread", description: "Starter", visibility: "public", lesson_count: 3, created_at: "now", updated_at: "now", creator_name: "Claimed chef", creator_attributions: [{ subject_kind: "external_claim", name_claim: "Imported teacher", role: "creator", provenance: "portable_claim" }] } },
      { availability: "unavailable", relationships: ["saved"], bookmark_id: "opaque-course", created_at: "then" },
    ],
  }} />);
  expect(screen.getByRole("link", { name: "Open Bread" }).getAttribute("href")).toBe("/course?id=course-1");
  expect(screen.getByText("Owner: Current Custodian")).toBeTruthy();
  expect(screen.getByText("By Claimed chef (unverified)")).toBeTruthy();
  expect(screen.getByText("Unverified course creator claim: Imported teacher")).toBeTruthy();
  expect(document.body.textContent).not.toContain("opaque-course");
  fireEvent.click(screen.getByRole("button", { name: "Remove unavailable course reference" }));
  expect(remove).toHaveBeenCalledWith("opaque-course");
});

it("labels owner, creator, membership and saved facts separately", () => {
  const onBookmarkChange = vi.fn();
  const onRemoveUnavailable = vi.fn();
  render(<LibraryCollection type="recipes" userID="reader" busyBookmarkID="" onBookmarkChange={onBookmarkChange} onMutationUncertain={vi.fn()} onRemoveUnavailable={onRemoveUnavailable} page={{
    total: 1, limit: 24, offset: 0, items: [{
      availability: "available", relationships: ["owned", "shared", "saved"], membership_role: "editor", in_owned_cookbook: true,
      recipe: { id: "local-1", owner_id: "reader", creator_name: "Original author", title: "Adapted stew", description: "", ingredients: [], steps: [{ text: "Cook." }], servings: 1, prep_time_minutes: 0, cook_time_minutes: 1, tags: [], visibility: "private", can_edit: true, can_delete: true, version: 1, created_at: "2026-01-01", updated_at: "2026-01-01" },
    }],
  }} />);
  expect(screen.getByRole("link", { name: "Open Adapted stew" }).getAttribute("href")).toBe("/recipe?id=local-1");
  expect(screen.getByText("Owned by you · Shared with you · editor · Saved to Library · In a cookbook you own")).toBeTruthy();
  expect(screen.getByText("By Original author")).toBeTruthy();
});

it("renders owned-cookbook context without claiming a save, membership, or creator credit", () => {
  render(<LibraryCollection type="recipes" userID="reader" busyBookmarkID="" onBookmarkChange={vi.fn()} onMutationUncertain={vi.fn()} onRemoveUnavailable={vi.fn()} page={{
    total: 1, limit: 24, offset: 0, items: [{
      availability: "available", relationships: ["in_owned_cookbook"],
      in_owned_cookbook: true, cookbook_contexts: [{ id: "owner-book" }],
      recipe: { id: "linked-1", owner_id: "cookbook-owner", title: "Cookbook soup", description: "", creator_name: "", ingredients: [], steps: [{ text: "Cook." }], servings: 1, prep_time_minutes: 0, cook_time_minutes: 1, tags: [], visibility: "private", can_edit: false, can_delete: false, version: 1, created_at: "2026-01-01", updated_at: "2026-01-01" },
    }],
  }} />);
  expect(screen.getByText("In a cookbook you own")).toBeTruthy();
  expect(screen.queryByText("Saved to Library")).toBeNull();
  expect(screen.queryByText(/Shared with you · /)).toBeNull();
  expect(screen.queryByText("By cookbook-owner")).toBeNull();
  expect(screen.getByRole("button", { name: "Bookmark" })).toBeTruthy();
});

it("removes unavailable references through the parent without exposing stale content", () => {
  const remove = vi.fn();
  render(<LibraryCollection type="cookbooks" userID="reader" busyBookmarkID="" onBookmarkChange={vi.fn()} onMutationUncertain={vi.fn()} onRemoveUnavailable={remove} page={{
    total: 1, limit: 24, offset: 0, items: [{ availability: "unavailable", bookmark_id: "opaque-1", created_at: "2026-10-01" }],
  }} />);
  expect(document.body.textContent).not.toContain("Private old title");
  fireEvent.click(screen.getByRole("button", { name: "Remove unavailable cookbook reference" }));
  expect(remove).toHaveBeenCalledWith("opaque-1");
});

it("shows a recipe's photo and total time", () => {
  const { container } = render(<LibraryCollection type="recipes" userID="cook" busyBookmarkID="" onBookmarkChange={vi.fn()} onMutationUncertain={vi.fn()} onRemoveUnavailable={vi.fn()} page={{
    total: 1, limit: 24, offset: 0, items: [{
      availability: "available", relationships: ["owned"],
      recipe: { id: "r1", owner_id: "cook", title: "Pie", image: "/api/media/pie.webp", description: "", creator_name: "", ingredients: [], steps: [{ text: "Bake." }], servings: 1, prep_time_minutes: 30, cook_time_minutes: 45, tags: [], visibility: "private", can_edit: true, can_delete: true, version: 1, created_at: "2026-01-01", updated_at: "2026-01-01" },
    }],
  }} />);
  expect(container.querySelector("img")?.getAttribute("src")).toBe("/api/media/pie.webp");
  expect(screen.getByText("1 hr 15 min · 1 step")).toBeTruthy();
});
