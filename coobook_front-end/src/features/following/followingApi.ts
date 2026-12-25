import type { PublicRecipeDetail, Recipe } from "../../apiModels";

export interface FollowedCookbook {
  id: string;
  title: string;
  description: string;
  site_name: string;
  site_host: string;
  source_url: string;
  state: "ok" | "unreachable" | "withdrawn";
  recipe_count: number;
  offered_recipe_count: number;
  news_count: number;
  last_read_at: string;
  recipes?: FollowedRecipeSummary[];
}

export interface FollowedRecipeSummary {
  id: string;
  title: string;
  creator_name: string;
  prep_time_minutes: number;
  cook_time_minutes: number;
  step_count: number;
  image?: string;
  news?: "new" | "changed";
}

export interface FollowedCookbookList {
  can_manage: boolean;
  cookbooks: FollowedCookbook[];
}

const problems: Record<string, string> = {
  invalid_cookbook_address:
    "That isn't the address of a cookbook. Open the cookbook on the other site and copy the whole address, starting with https://.",
  own_site: "That cookbook is already on this site.",
  already_following: "This site already follows that cookbook.",
  too_many_followed: "This site follows as many cookbooks as it can. Stop following one first.",
  cookbook_not_offered:
    "That site doesn't offer this cookbook. Its owner needs to make the cookbook public, on a site that allows public browsing.",
  site_unreadable:
    "That site couldn't be read. Check the address, and that the other site is running an up-to-date Cookbook.",
  forbidden: "Only the people who manage this site can change what it follows.",
};

async function request<T>(path: string, failure: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`/api/following${path}`, { cache: "no-store", ...init });
  if (!response.ok) {
    const body = (await response.json().catch(() => null)) as { error?: string } | null;
    throw new Error(problems[body?.error ?? ""] ?? failure);
  }
  return (response.status === 204 ? undefined : await response.json()) as T;
}

export function listFollowedCookbooks() {
  return request<FollowedCookbookList>("", "Could not load the cookbooks this site follows.");
}

export function getFollowedCookbook(id: string) {
  return request<FollowedCookbook>(`/${encodeURIComponent(id)}`, "Could not load this cookbook.");
}

export function getFollowedRecipe(id: string, recipeID: string) {
  return request<PublicRecipeDetail>(
    `/${encodeURIComponent(id)}/recipes/${encodeURIComponent(recipeID)}`,
    "Could not load this recipe.",
  );
}

export function copyFollowedRecipe(id: string, recipeID: string) {
  return request<Recipe>(
    `/${encodeURIComponent(id)}/recipes/${encodeURIComponent(recipeID)}/copy`,
    "Could not save a copy of this recipe.",
    { method: "POST" },
  );
}

export function followCookbook(address: string) {
  return request<FollowedCookbook>("", "Could not follow that cookbook. Try again.", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ address }),
  });
}

export function checkFollowedCookbook(id: string) {
  return request<FollowedCookbook>(`/${encodeURIComponent(id)}/check`, "Could not check for new recipes.", { method: "POST" });
}

export function stopFollowingCookbook(id: string) {
  return request<void>(`/${encodeURIComponent(id)}`, "Could not stop following this cookbook.", { method: "DELETE" });
}

export function followedCookbookHref(id: string, recipeID?: string) {
  return `/following?${new URLSearchParams({ id, ...(recipeID ? { recipe: recipeID } : {}) })}`;
}

/** The site's own name for itself can be anything, so its address always follows. */
export function followedSource(book: Pick<FollowedCookbook, "site_name" | "site_host">) {
  return book.site_name && book.site_name !== "Cookbook"
    ? `${book.site_name} (${book.site_host})`
    : book.site_host;
}
