import type { z } from "zod";
import {
  followedCookbookListSchema,
  followedCookbookSchema,
  publicRecipeDetailSchema,
  recipeSchema,
} from "../../apiModels.ts";
import type { FollowedCookbook } from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";

export type { FollowedCookbook, FollowedCookbookList, FollowedRecipeSummary } from "../../apiModels.ts";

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

async function send(path: string, failure: string, init?: RequestInit): Promise<Response> {
  const response = await fetch(`/api/following${path}`, { cache: "no-store", ...init });
  if (!response.ok) throw new Error(problems[await readErrorCode(response) ?? ""] ?? failure);
  return response;
}

async function request<Schema extends z.ZodType>(
  path: string,
  schema: Schema,
  failure: string,
  init?: RequestInit,
): Promise<z.infer<Schema>> {
  return readReply(await send(path, failure, init), schema, failure);
}

export function listFollowedCookbooks() {
  return request("", followedCookbookListSchema, "Could not load the cookbooks this site follows.");
}

export function getFollowedCookbook(id: string) {
  return request(`/${encodeURIComponent(id)}`, followedCookbookSchema, "Could not load this cookbook.");
}

export function getFollowedRecipe(id: string, recipeID: string) {
  return request(
    `/${encodeURIComponent(id)}/recipes/${encodeURIComponent(recipeID)}`,
    publicRecipeDetailSchema,
    "Could not load this recipe.",
  );
}

export function copyFollowedRecipe(id: string, recipeID: string) {
  return request(
    `/${encodeURIComponent(id)}/recipes/${encodeURIComponent(recipeID)}/copy`,
    recipeSchema,
    "Could not save a copy of this recipe.",
    { method: "POST" },
  );
}

export function followCookbook(address: string) {
  return request("", followedCookbookSchema, "Could not follow that cookbook. Try again.", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ address }),
  });
}

export function checkFollowedCookbook(id: string) {
  return request(`/${encodeURIComponent(id)}/check`, followedCookbookSchema, "Could not check for new recipes.", { method: "POST" });
}

export async function stopFollowingCookbook(id: string): Promise<void> {
  await send(`/${encodeURIComponent(id)}`, "Could not stop following this cookbook.", { method: "DELETE" });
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
