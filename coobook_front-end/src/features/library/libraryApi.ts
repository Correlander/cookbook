import { z } from "zod";
import {
  cookbookBookmarkPageSchema,
  cookbookBookmarkSchema,
  libraryPageSchemas,
  recipeBookmarkSchema,
  savedStatusSchema,
} from "../../apiModels.ts";
import type {
  CookbookBookmarkPage,
  CookbookBookmarkStatus,
  CookbookBookmarkView,
  CourseBookmarkStatus,
  LibraryCookbookItem,
  LibraryCourseItem,
  LibraryPage,
  LibraryRecipeItem,
  RecipeBookmarkStatus,
  RecipeBookmarkTarget,
  RecipeBookmarkView,
} from "../../apiModels.ts";
import { parseReply, readErrorCode, readReply } from "../../shared/reply.ts";

const LIBRARY_PAGE_SIZE = 24;

function requestedPage<Page extends { offset: number }>(page: Page, offset: number, failure: string): Page {
  if (page.offset !== offset) throw new Error(failure);
  return page;
}

export async function fetchLibraryCourses(offset = 0, limit = LIBRARY_PAGE_SIZE): Promise<LibraryPage<LibraryCourseItem>> {
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
  const response = await fetch(`/api/library/courses?${params}`, { cache: "no-store", credentials: "same-origin" });
  if (!response.ok) throw new Error("Could not load your courses Library.");
  return requestedPage(await readReply(response, libraryPageSchemas.courses, "Could not load your courses Library."), offset, "Could not load your courses Library.");
}

export async function fetchCourseBookmarkStatus(courseID: string): Promise<CourseBookmarkStatus> {
  if (!courseID) throw new Error("Could not check saved status.");
  const params = new URLSearchParams({ local_course_id: courseID });
  const response = await fetch(`/api/library/course-bookmarks/status?${params}`, { cache: "no-store", credentials: "same-origin" });
  if (!response.ok) throw new Error("Could not check saved status.");
  return readReply(response, savedStatusSchema, "Could not check saved status.");
}

export async function saveCourseBookmark(courseID: string): Promise<{ bookmarkID: string; created: boolean }> {
  const response = await fetch("/api/library/course-bookmarks", { method: "POST", headers: { "Content-Type": "application/json" }, credentials: "same-origin", body: JSON.stringify({ local_course_id: courseID }) });
  if (!response.ok) throw new Error("Could not save this course to your Library.");
  if (response.status !== 200 && response.status !== 201) throw new Error("Could not save this course to your Library.");
  const value = await readReply(response, z.object({ bookmark_id: z.string().min(1) }), "Could not save this course to your Library.");
  return { bookmarkID: value.bookmark_id, created: response.status === 201 };
}

export async function removeCourseBookmark(bookmarkID: string): Promise<void> {
  const response = await fetch(`/api/library/course-bookmarks/${encodeURIComponent(bookmarkID)}`, { method: "DELETE", credentials: "same-origin" });
  if (response.status !== 204) throw new Error("Could not remove this saved course.");
}

export function fetchLibraryPage(type: "recipes", offset?: number, query?: string): Promise<LibraryPage<LibraryRecipeItem>>;
export function fetchLibraryPage(type: "cookbooks", offset?: number): Promise<LibraryPage<LibraryCookbookItem>>;
export async function fetchLibraryPage(
  type: "recipes" | "cookbooks",
  offset = 0,
  query = "",
): Promise<LibraryPage<LibraryRecipeItem> | LibraryPage<LibraryCookbookItem>> {
  const params = new URLSearchParams({
    limit: String(LIBRARY_PAGE_SIZE),
    offset: String(offset),
  });
  if (type === "recipes" && query.trim()) params.set("q", query.trim());
  const response = await fetch(`/api/library/${type}?${params}`, {
    cache: "no-store",
    credentials: "same-origin",
  });
  if (!response.ok) throw new Error(`Could not load your ${type} Library.`);
  const failure = `Could not load your ${type} Library.`;
  const value: unknown = await response.json();
  return type === "recipes"
    ? requestedPage(parseReply(libraryPageSchemas.recipes, value, failure), offset, failure)
    : requestedPage(parseReply(libraryPageSchemas.cookbooks, value, failure), offset, failure);
}

export async function fetchRecipeBookmarkStatus(
  target: RecipeBookmarkTarget,
): Promise<RecipeBookmarkStatus> {
  if (!target.local_recipe_id) throw new Error("Could not check saved status.");
  const params = new URLSearchParams({ local_recipe_id: target.local_recipe_id });
  const response = await fetch(`/api/library/bookmarks/status?${params}`, {
    cache: "no-store",
    credentials: "same-origin",
  });
  if (!response.ok) throw new Error("Could not check saved status.");
  return readReply(response, savedStatusSchema, "Could not check saved status.");
}

export interface RecipeBookmarkSaveResult {
  bookmark: RecipeBookmarkView;
  created: boolean;
}

export async function saveRecipeBookmark(
  target: RecipeBookmarkTarget,
): Promise<RecipeBookmarkSaveResult> {
  const response = await fetch("/api/library/bookmarks", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    body: JSON.stringify({ target }),
  });
  if (!response.ok) {
    const code = await readErrorCode(response);
    if (code === "bookmark_limit_reached")
      throw new Error("Your Library has reached its saved recipe limit.");
    throw new Error("Could not save this recipe to your Library.");
  }
  return {
    bookmark: await readReply(response, recipeBookmarkSchema, "Could not save this recipe to your Library."),
    created: response.status === 201,
  };
}

export async function removeRecipeBookmark(bookmarkID: string): Promise<void> {
  const response = await fetch(
    `/api/library/bookmarks/${encodeURIComponent(bookmarkID)}`,
    { method: "DELETE" },
  );
  if (!response.ok) throw new Error("Could not remove this saved recipe.");
}

export async function fetchCookbookBookmarks(
  offset = 0,
): Promise<CookbookBookmarkPage> {
  const params = new URLSearchParams({
    limit: String(LIBRARY_PAGE_SIZE),
    offset: String(offset),
  });
  const response = await fetch(`/api/library/cookbook-bookmarks?${params}`, {
    cache: "no-store",
    credentials: "same-origin",
  });
  if (!response.ok) throw new Error("Could not load saved cookbooks.");
  return requestedPage(await readReply(response, cookbookBookmarkPageSchema, "Could not load saved cookbooks."), offset, "Could not load saved cookbooks.");
}

export async function fetchCookbookBookmarkStatus(
  cookbookID: string,
): Promise<CookbookBookmarkStatus> {
  const params = new URLSearchParams({ local_cookbook_id: cookbookID });
  const response = await fetch(
    `/api/library/cookbook-bookmarks/status?${params}`,
    { cache: "no-store", credentials: "same-origin" },
  );
  if (!response.ok) throw new Error("Could not check saved status.");
  return readReply(response, savedStatusSchema, "Could not check saved status.");
}

export interface CookbookBookmarkSaveResult {
  bookmark: CookbookBookmarkView;
  created: boolean;
}

export async function saveCookbookBookmark(
  cookbookID: string,
): Promise<CookbookBookmarkSaveResult> {
  const response = await fetch("/api/library/cookbook-bookmarks", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    body: JSON.stringify({ local_cookbook_id: cookbookID }),
  });
  if (!response.ok) {
    const code = await readErrorCode(response);
    if (code === "cookbook_bookmark_limit_reached")
      throw new Error("Your Library has reached its saved cookbook limit.");
    throw new Error("Could not save this cookbook to your Library.");
  }
  if (response.status !== 200 && response.status !== 201)
    throw new Error("Could not save this cookbook to your Library.");
  const bookmark = await readReply(response, cookbookBookmarkSchema, "Could not save this cookbook to your Library.");
  if (bookmark.availability !== "available")
    throw new Error("Could not save this cookbook to your Library.");
  return { bookmark, created: response.status === 201 };
}

export async function removeCookbookBookmark(
  bookmarkID: string,
): Promise<void> {
  const response = await fetch(
    `/api/library/cookbook-bookmarks/${encodeURIComponent(bookmarkID)}`,
    { method: "DELETE", credentials: "same-origin" },
  );
  if (response.status !== 204)
    throw new Error("Could not remove this saved cookbook.");
}
