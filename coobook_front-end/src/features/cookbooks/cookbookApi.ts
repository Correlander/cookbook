import { z } from "zod";
import {
  cookbookInvitationCreatedSchema,
  cookbookInvitationSchema,
  cookbookMemberSchema,
  cookbookSchema,
  publicCookbookRecipeSchema,
  publicCookbookSchema,
  recipeSchema,
} from "../../apiModels.ts";
import type { Cookbook, CookbookInvitation, CookbookMember } from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";

export const COOKBOOK_PAGE_SIZE = 24;

export interface CookbookRecipeQuery {
  offset: number;
  sort: "recent" | "oldest" | "title";
  query: string;
  tag: string;
}

export interface CookbookWriteInput {
  title: string;
  description: string;
  visibility: Cookbook["visibility"];
}

export class CookbookApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code: string,
  ) {
    super(message);
    this.name = "CookbookApiError";
  }
}

async function readJson<Schema extends z.ZodType>(
  url: string,
  schema: Schema,
  failure: string | ((response: Response) => string),
  init?: RequestInit,
): Promise<z.infer<Schema>> {
  const response = await fetch(url, init);
  if (!response.ok) {
    throw new Error(typeof failure === "string" ? failure : failure(response));
  }
  return readReply(response, schema, typeof failure === "string" ? failure : failure(response));
}

async function send(
  url: string,
  failure: string,
  init: RequestInit,
): Promise<void> {
  const response = await fetch(url, init);
  if (!response.ok) throw new Error(failure);
}

export function listCookbooks(offset: number, failure: string) {
  return readJson(
    `/api/cookbooks?limit=${COOKBOOK_PAGE_SIZE}&offset=${offset}`,
    z.array(cookbookSchema),
    failure,
  );
}

export function getCookbook(cookbookID: string, failure: string) {
  return readJson(
    `/api/cookbooks/${encodeURIComponent(cookbookID)}`,
    cookbookSchema,
    failure,
    { cache: "no-store" },
  );
}

export function getPublicCookbook(cookbookID: string, failure: string) {
  return readJson(
    `/api/public/cookbooks/${encodeURIComponent(cookbookID)}`,
    publicCookbookSchema,
    failure,
    { cache: "no-store" },
  );
}

export function listPublicCookbooks(
  query: string,
  offset: number,
  failure: string,
) {
  const params = new URLSearchParams({
    limit: String(COOKBOOK_PAGE_SIZE),
    offset: String(offset),
  });
  if (query.trim()) params.set("q", query.trim());
  return readJson(`/api/public/cookbooks?${params}`, z.array(publicCookbookSchema), failure);
}

export function listCookbookRecipes(
  cookbookID: string,
  filters: CookbookRecipeQuery,
  failure: string | ((response: Response) => string),
) {
  const params = new URLSearchParams({
    cookbook_id: cookbookID,
    limit: String(COOKBOOK_PAGE_SIZE),
    offset: String(filters.offset),
    sort: filters.sort,
  });
  if (filters.query.trim()) params.set("q", filters.query.trim());
  if (filters.tag.trim()) params.set("tag", filters.tag.trim());
  return readJson(`/api/recipes?${params}`, z.array(recipeSchema), failure);
}

export function listPublicCookbookRecipes(
  cookbookID: string,
  filters: CookbookRecipeQuery,
  failure: string,
) {
  const params = new URLSearchParams({
    limit: String(COOKBOOK_PAGE_SIZE),
    offset: String(filters.offset),
    sort: filters.sort,
  });
  if (filters.query.trim()) params.set("q", filters.query.trim());
  if (filters.tag.trim()) params.set("tag", filters.tag.trim());
  return readJson(
    `/api/public/cookbooks/${encodeURIComponent(cookbookID)}/recipes?${params}`,
    z.array(publicCookbookRecipeSchema),
    failure,
  );
}

export function saveCookbook(
  book: Cookbook | undefined,
  input: CookbookWriteInput,
) {
  return fetch(book ? `/api/cookbooks/${book.id}` : "/api/cookbooks", {
      method: book ? "PATCH" : "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        title: input.title,
        description: input.description,
        visibility: book ? input.visibility : "private",
      }),
    }).then(async (response) => {
      if (!response.ok) {
        const code = await readErrorCode(response) ?? "request_failed";
        throw new CookbookApiError(
          response.status === 403
            ? "This instance does not allow that visibility or you cannot edit this cookbook."
            : "Could not save this cookbook. Try again.",
          response.status,
          code,
        );
      }
      return readReply(response, cookbookSchema, "Could not save this cookbook. Try again.");
    });
}

export interface CookbookMembersData {
  members: CookbookMember[];
  invitations: CookbookInvitation[];
}

export async function getCookbookMembers(
  cookbookID: string,
): Promise<CookbookMembersData> {
  const [membersResponse, inviteResponse] = await Promise.all([
    fetch(`/api/cookbooks/${cookbookID}/members`),
    fetch(`/api/cookbooks/${cookbookID}/members/invitations`),
  ]);
  if (!membersResponse.ok || !inviteResponse.ok) {
    throw new Error("Could not load cookbook members.");
  }
  const [members, invitations] = await Promise.all([
    readReply(membersResponse, z.array(cookbookMemberSchema), "Could not load cookbook members."),
    readReply(inviteResponse, z.array(cookbookInvitationSchema), "Could not load cookbook members."),
  ]);
  return { members, invitations };
}

export function createCookbookInvitation(
  cookbookID: string,
  email: string,
  role: CookbookInvitation["role"],
) {
  return readJson(
    `/api/cookbooks/${cookbookID}/members/invitations`,
    cookbookInvitationCreatedSchema,
    "Could not invite this person.",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email, role }),
    },
  );
}

export async function updateCookbookMember(
  cookbookID: string,
  userID: string,
  role: CookbookInvitation["role"],
) {
  await send(
    `/api/cookbooks/${cookbookID}/members`,
    "Could not update this member.",
    {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ user_id: userID, role }),
    },
  );
}

export async function deleteCookbook(cookbookID: string) {
  await send(
    `/api/cookbooks/${encodeURIComponent(cookbookID)}`,
    "Could not delete this cookbook.",
    { method: "DELETE" },
  );
}

export async function removeCookbookMember(
  cookbookID: string,
  userID: string,
  failure = "Could not remove this member.",
) {
  await send(
    `/api/cookbooks/${cookbookID}/members?user_id=${encodeURIComponent(userID)}`,
    failure,
    { method: "DELETE" },
  );
}

export async function removeCookbookRecipe(cookbookID: string, recipeID: string) {
  await send(
    `/api/cookbooks/${encodeURIComponent(cookbookID)}/recipes/${encodeURIComponent(recipeID)}`,
    "Could not take this recipe out of the cookbook.",
    { method: "DELETE" },
  );
}

export async function revokeCookbookInvitation(cookbookID: string, id: string) {
  await send(
    `/api/cookbooks/${cookbookID}/members/invitations?id=${encodeURIComponent(id)}`,
    "Could not revoke this invitation.",
    { method: "DELETE" },
  );
}
