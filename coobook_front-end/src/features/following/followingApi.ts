import type { z } from "zod";
import {
  followedSiteListSchema,
  followedSiteSchema,
  publicRecipeDetailSchema,
  recipeSchema,
  siteOfferSchema,
} from "../../apiModels.ts";
import type { FollowChoices, FollowedSite } from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";

const problems: Record<string, string> = {
  invalid_site_address:
    "That isn't the address of a site this one can read. Open the other site and copy its address, starting with https://.",
  own_site: "That is this site's own address.",
  too_many_followed: "This site follows as many sites as it can. Stop following one first.",
  not_offered: "That site doesn't share anything with the public. Its owner needs to allow public browsing first.",
  site_unreadable:
    "That site couldn't be read. Check the address, and that the other site is running an up-to-date Cookbook.",
  nothing_chosen: "Tick something first.",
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

function withBody(method: string, body: object): RequestInit {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}

export function listFollowedSites() {
  return request("", followedSiteListSchema, "Could not load what this site follows.");
}

export function getFollowedSite(id: string) {
  return request(`/${encodeURIComponent(id)}`, followedSiteSchema, "Could not load these recipes.");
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

/** Reads what another site shares, without following anything yet. */
export function lookAtSite(address: string) {
  return request("/look", siteOfferSchema, "Could not read that site. Try again.", withBody("POST", { address }));
}

export function chooseFollowed(address: string, choices: FollowChoices) {
  return request("", followedSiteSchema, "Could not save your choice. Try again.", withBody("PUT", { address, ...choices }));
}

export function checkFollowedSite(id: string) {
  return request(`/${encodeURIComponent(id)}/check`, followedSiteSchema, "Could not check for new recipes.", { method: "POST" });
}

export async function stopFollowingSite(id: string): Promise<void> {
  await send(`/${encodeURIComponent(id)}`, "Could not stop following this site.", { method: "DELETE" });
}

/** One cookbook of a followed site, or its recipes that are in none of them. */
export interface FollowedGroup {
  id: string;
  title: string;
  description: string;
  recipe_count: number;
  news_count: number;
}

const othersID = "~others";

export function followedGroups(site: FollowedSite): FollowedGroup[] {
  if (site.others.recipe_count === 0) return site.cookbooks;
  const title = site.everything ? "Other recipes" : "Single recipes";
  return [...site.cookbooks, { ...site.others, id: othersID, title, description: "" }];
}

export function recipesInGroup(site: FollowedSite, group: FollowedGroup | undefined) {
  const recipes = site.recipes ?? [];
  if (!group) return recipes;
  return recipes.filter((recipe) =>
    group.id === othersID ? recipe.cookbook_ids.length === 0 : recipe.cookbook_ids.includes(group.id));
}

export function followedHref(id: string, groupID?: string, recipeID?: string) {
  return `/following?${new URLSearchParams({
    id,
    ...(groupID ? { cookbook: groupID } : {}),
    ...(recipeID ? { recipe: recipeID } : {}),
  })}`;
}

export function chooseHref(address: string) {
  return `/following?${new URLSearchParams({ choose: address })}`;
}

type SiteIdentity = Pick<FollowedSite, "site_name" | "site_host">;

export function siteName(site: SiteIdentity) {
  return site.site_name && site.site_name !== "Cookbook" ? site.site_name : site.site_host;
}

/** The site's own name for itself can be anything, so its address always follows. */
export function followedSource(site: SiteIdentity) {
  const name = siteName(site);
  return name === site.site_host ? name : `${name} (${site.site_host})`;
}

export function countRecipes(count: number) {
  return `${count} ${count === 1 ? "recipe" : "recipes"}`;
}
