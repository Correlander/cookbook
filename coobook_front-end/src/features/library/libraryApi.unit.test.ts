import { afterEach, expect, it, vi } from "vitest";
import {
  fetchLibraryPage,
  fetchRecipeBookmarkStatus,
  fetchCookbookBookmarkStatus,
  fetchLibraryCourses,
  fetchCourseBookmarkStatus,
  saveCourseBookmark,
  removeCourseBookmark,
  fetchCookbookBookmarks,
  removeCookbookBookmark,
  saveCookbookBookmark,
  saveRecipeBookmark,
} from "./libraryApi.ts";

function jsonResponse(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

afterEach(() => vi.unstubAllGlobals());

it("parses course Library unions and preserves unavailable-reference redaction", async () => {
  const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ items: [
    { availability: "available", relationships: ["owned", "saved"], bookmark_id: "bm-1", course: { id: "course-1", owner_name: "Owner", owner_id: "actor", title: "Basics", description: "", visibility: "private", lesson_count: 2, created_at: "now", updated_at: "now" } },
    { availability: "unavailable", relationships: ["saved"], bookmark_id: "bm-2", created_at: "then" },
  ], total: 2, limit: 24, offset: 0 }));
  vi.stubGlobal("fetch", fetchMock);
  const page = await fetchLibraryCourses();
  expect(fetchMock).toHaveBeenCalledWith("/api/library/courses?limit=24&offset=0", { cache: "no-store", credentials: "same-origin" });
  expect(page.items[1]).toEqual({ availability: "unavailable", relationships: ["saved"], bookmark_id: "bm-2", created_at: "then" });
});

it("rejects malformed available course credits and attribution bodies on unavailable references", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ items: [{
    availability: "available", relationships: ["saved"], bookmark_id: "bm-1",
    course: { id: "course-1", owner_name: "Owner", title: "Basics", description: "", visibility: "private", lesson_count: 2, created_at: "now", updated_at: "now", creator_attributions: [{ subject_kind: "local", role: "creator", provenance: "x", profile: { id: "p", public_name: "Private", visibility: "hidden" } }] },
  }], total: 1, limit: 24, offset: 0 })));
  await expect(fetchLibraryCourses()).rejects.toThrow("Could not load your courses Library.");

  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ items: [{
    availability: "unavailable", relationships: ["saved"], bookmark_id: "bm-1", created_at: "then", creator_name: "stale claim",
  }], total: 1, limit: 24, offset: 0 })));
  await expect(fetchLibraryCourses()).rejects.toThrow("Could not load your courses Library.");
});

it("uses exact course saved-status, idempotent save and reference removal endpoints", async () => {
  const fetchMock = vi.fn()
    .mockResolvedValueOnce(jsonResponse({ saved: true, bookmark_id: "bm-1" }))
    .mockResolvedValueOnce(jsonResponse({ bookmark_id: "bm-1", course_id: "course-1", created_at: "now" }, 200))
    .mockResolvedValueOnce(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetchMock);
  expect(await fetchCourseBookmarkStatus("course-1")).toEqual({ saved: true, bookmark_id: "bm-1" });
  expect(await saveCourseBookmark("course-1")).toEqual({ bookmarkID: "bm-1", created: false });
  await removeCourseBookmark("bm-1");
  expect(fetchMock.mock.calls.map(([url]) => String(url))).toEqual([
    "/api/library/course-bookmarks/status?local_course_id=course-1", "/api/library/course-bookmarks", "/api/library/course-bookmarks/bm-1",
  ]);
});

it("reads the matching canonical Library endpoint with server paging metadata", async () => {
  const recipe = {
    id: "recipe-1", title: "Soup", description: "", creator_name: "Author", can_edit: false, can_delete: false,
    version: 1, servings: 2, prep_time_minutes: 0, cook_time_minutes: 5, ingredients: [], steps: [{ text: "Cook" }],
    tags: [], visibility: "public", created_at: "2026-01-01", updated_at: "2026-01-02",
  };
  const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ items: [{ availability: "available", relationships: ["saved", "shared"], bookmark_id: "bookmark-1", recipe }], total: 25, limit: 24, offset: 24 }));
  vi.stubGlobal("fetch", fetchMock);
  const page = await fetchLibraryPage("recipes", 24);
  expect(fetchMock).toHaveBeenCalledWith("/api/library/recipes?limit=24&offset=24", { cache: "no-store", credentials: "same-origin" });
  expect(page.total).toBe(25);
  expect(page.items[0]?.availability).toBe("available");
});

it("serializes a trimmed recipe query and never sends search to cookbooks", async () => {
  const fetchMock = vi.fn().mockImplementation(() => Promise.resolve(jsonResponse({ items: [], total: 0, limit: 24, offset: 0 })));
  vi.stubGlobal("fetch", fetchMock);
  await fetchLibraryPage("recipes", 0, "  tomato soup  ");
  expect(fetchMock).toHaveBeenLastCalledWith("/api/library/recipes?limit=24&offset=0&q=tomato+soup", { cache: "no-store", credentials: "same-origin" });
  await fetchLibraryPage("recipes", 0, "   ");
  expect(fetchMock).toHaveBeenLastCalledWith("/api/library/recipes?limit=24&offset=0", { cache: "no-store", credentials: "same-origin" });
  await fetchLibraryPage("cookbooks", 0);
  expect(fetchMock).toHaveBeenLastCalledWith("/api/library/cookbooks?limit=24&offset=0", { cache: "no-store", credentials: "same-origin" });
});

it("rejects malformed union rows and strips extra metadata from unavailable entries", async () => {
  const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ items: [{ availability: "unavailable", bookmark_id: "saved-1", created_at: "2026-01-01", recipe: { title: "stale secret" }, local_recipe_id: "private-id" }], total: 1, limit: 24, offset: 0 }));
  vi.stubGlobal("fetch", fetchMock);
  const page = await fetchLibraryPage("recipes");
  expect(page.items[0]).toEqual({ availability: "unavailable", bookmark_id: "saved-1", created_at: "2026-01-01" });

  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ items: [{ availability: "available", relationships: ["friend"], recipe: {} }], total: 1, limit: 24, offset: 0 })));
  await expect(fetchLibraryPage("recipes")).rejects.toThrow("Could not load your recipes Library.");
});

it("accepts an owned-cookbook-only recipe relationship without inventing a save or membership", async () => {
  const recipe = {
    id: "owned-cookbook-recipe", title: "Soup", description: "", creator_name: "",
    can_edit: false, can_delete: false, version: 1, servings: 1,
    prep_time_minutes: 0, cook_time_minutes: 1, ingredients: [], steps: [{ text: "Cook" }],
    tags: [], visibility: "private", created_at: "2026-01-01", updated_at: "2026-01-01",
  };
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ items: [{
    availability: "available", relationships: ["in_owned_cookbook"],
    in_owned_cookbook: true, cookbook_contexts: [{ id: "owner-book" }], recipe,
  }], total: 1, limit: 24, offset: 0 })));

  const page = await fetchLibraryPage("recipes");
  expect(page.items[0]).toMatchObject({
    availability: "available", relationships: ["in_owned_cookbook"],
    in_owned_cookbook: true, cookbook_contexts: [{ id: "owner-book" }],
  });
  const [item] = page.items;
  if (item?.availability !== "available" || !("recipe" in item)) throw new Error("wrong kind of item");
  expect(item.bookmark_id).toBeUndefined();
  expect(item.membership_role).toBeUndefined();
});

it("checks exact recipe status by one target and never treats an error as unsaved", async () => {
  const fetchMock = vi.fn().mockResolvedValue(jsonResponse({ saved: true, bookmark_id: "bookmark-1" }));
  vi.stubGlobal("fetch", fetchMock);
  await expect(fetchRecipeBookmarkStatus({ local_recipe_id: "recipe a&b" })).resolves.toEqual({ saved: true, bookmark_id: "bookmark-1" });
  expect(fetchMock).toHaveBeenCalledWith("/api/library/bookmarks/status?local_recipe_id=recipe+a%26b", { cache: "no-store", credentials: "same-origin" });
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse({ saved: false }, 404)));
  await expect(fetchRecipeBookmarkStatus({ local_recipe_id: "private-id" })).rejects.toThrow("Could not check saved status.");
});

it("sends only the recipe to save and says whether it was newly saved", async () => {
  const bookmark = { id: "bm-1", target: { local_recipe_id: "recipe-1" }, availability: "available", created_at: "now" };
  const fetchMock = vi.fn()
    .mockResolvedValueOnce(jsonResponse(bookmark, 201))
    .mockResolvedValueOnce(jsonResponse(bookmark, 200));
  vi.stubGlobal("fetch", fetchMock);
  await expect(saveRecipeBookmark({ local_recipe_id: "recipe-1" })).resolves.toEqual({ bookmark, created: true });
  expect(JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))).toEqual({ target: { local_recipe_id: "recipe-1" } });
  await expect(saveRecipeBookmark({ local_recipe_id: "recipe-1" })).resolves.toEqual({ bookmark, created: false });
});

it("uses bounded no-store pagination and strips all target fields from unavailable rows", async () => {
  const fetchMock = vi.fn().mockResolvedValue(
    jsonResponse({
      items: [
        {
          id: "saved-1",
          target_kind: "local_cookbook",
          availability: "unavailable",
          created_at: "2026-10-01T00:00:00Z",
          target: { local_cookbook_id: "revoked-cookbook" },
          cookbook: { id: "revoked-cookbook", title: "Stale private title" },
        },
      ],
      total: 25,
      limit: 24,
      offset: 24,
    }),
  );
  vi.stubGlobal("fetch", fetchMock);

  const page = await fetchCookbookBookmarks(24);

  expect(fetchMock).toHaveBeenCalledWith(
    "/api/library/cookbook-bookmarks?limit=24&offset=24",
    { cache: "no-store", credentials: "same-origin" },
  );
  expect(page.total).toBe(25);
  expect(page.items[0]).toEqual({
    id: "saved-1",
    target_kind: "local_cookbook",
    availability: "unavailable",
    created_at: "2026-10-01T00:00:00Z",
  });
  expect(page.items[0]).not.toHaveProperty("target");
  expect(page.items[0]).not.toHaveProperty("cookbook");
});

it("rejects malformed paged cookbook bookmark payloads", async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValue(
      jsonResponse({ items: {}, total: 0, limit: 24, offset: 0 }),
    );
  vi.stubGlobal("fetch", fetchMock);

  await expect(fetchCookbookBookmarks()).rejects.toThrow(
    "Could not load saved cookbooks.",
  );
});

it("reads exact saved status without an account identifier", async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValue(
      jsonResponse({ saved: true, bookmark_id: "bookmark-1" }),
    );
  vi.stubGlobal("fetch", fetchMock);

  await expect(fetchCookbookBookmarkStatus("cookbook id")).resolves.toEqual({
    saved: true,
    bookmark_id: "bookmark-1",
  });
  expect(fetchMock).toHaveBeenCalledWith(
    "/api/library/cookbook-bookmarks/status?local_cookbook_id=cookbook+id",
    { cache: "no-store", credentials: "same-origin" },
  );
});

it("keeps malformed and unavailable status responses unknown through errors", async () => {
  const malformedFetch = vi
    .fn()
    .mockResolvedValue(jsonResponse({ saved: true }));
  vi.stubGlobal("fetch", malformedFetch);
  await expect(fetchCookbookBookmarkStatus("book-1")).rejects.toThrow(
    "Could not check saved status.",
  );

  const notFoundFetch = vi.fn().mockResolvedValue(jsonResponse({}, 404));
  vi.stubGlobal("fetch", notFoundFetch);
  await expect(fetchCookbookBookmarkStatus("book-1")).rejects.toThrow(
    "Could not check saved status.",
  );
});

it("accepts successful save and idempotent duplicate responses without sending actor identity", async () => {
  const bookmark = {
    id: "bookmark-1",
    target_kind: "local_cookbook",
    target: { local_cookbook_id: "book-1" },
    availability: "available",
    cookbook: {
      id: "book-1",
      title: "Garden table",
      description: "",
      visibility: "public",
      owner_id: "owner-1",
    },
    created_at: "2026-10-01T00:00:00Z",
  };
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(jsonResponse(bookmark, 201))
    .mockResolvedValueOnce(jsonResponse(bookmark, 200));
  vi.stubGlobal("fetch", fetchMock);

  await expect(saveCookbookBookmark("book-1")).resolves.toEqual({
    bookmark,
    created: true,
  });
  await expect(saveCookbookBookmark("book-1")).resolves.toEqual({
    bookmark,
    created: false,
  });
  expect(fetchMock).toHaveBeenNthCalledWith(
    1,
    "/api/library/cookbook-bookmarks",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      credentials: "same-origin",
      body: JSON.stringify({ local_cookbook_id: "book-1" }),
    },
  );
});

it("removes only the account's bookmark row using its escaped opaque ID", async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValue(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", fetchMock);

  await expect(removeCookbookBookmark("bookmark/id")).resolves.toBeUndefined();
  expect(fetchMock).toHaveBeenCalledWith(
    "/api/library/cookbook-bookmarks/bookmark%2Fid",
    { method: "DELETE", credentials: "same-origin" },
  );
});
