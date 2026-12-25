import type { z } from "zod";
import {
  creatorCookbookListSchema,
  creatorCourseListSchema,
  creatorProfileEnvelopeSchema,
  creatorRecipeListSchema,
  ownCreatorProfileEnvelopeSchema,
} from "../../apiModels.ts";
import type {
  CreatorCookbookItem,
  CreatorCourseProfileList,
  CreatorProfile,
  CreatorProfileEnvelope,
  CreatorProfileList,
  CreatorRecipeItem,
} from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";

export const CREATOR_PROFILE_PAGE_SIZE = 24;

export class CreatorProfileApiError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
  ) {
    super(message);
    this.name = "CreatorProfileApiError";
  }
}

export { CreatorProfileApiError as CreatorProfileRequestError };

async function requestJSON<Schema extends z.ZodType>(
  url: string,
  schema: Schema,
  init?: RequestInit,
): Promise<z.infer<Schema>> {
  const response = await fetch(url, { cache: "no-store", ...init });
  if (!response.ok) {
    const code = await readErrorCode(response);
    throw new CreatorProfileApiError(
      code ?? "Could not load this creator profile.",
      response.status,
      code,
    );
  }
  try {
    return await readReply(response, schema, "The creator profile response was not valid.");
  } catch {
    throw malformedResponse();
  }
}

function malformedResponse(): CreatorProfileApiError {
  return new CreatorProfileApiError(
    "The creator profile response was not valid.",
    502,
    "invalid_creator_profile_response",
  );
}

export function getSelfCreatorProfile(): Promise<CreatorProfileEnvelope> {
  return requestJSON("/api/account/creator-profile", ownCreatorProfileEnvelopeSchema);
}

export const getMyCreatorProfile = getSelfCreatorProfile;

export function saveSelfCreatorProfile(
  input: Pick<CreatorProfile, "public_name" | "bio" | "visibility">,
) {
  return requestJSON("/api/account/creator-profile", creatorProfileEnvelopeSchema, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  });
}

export function getCreatorProfile(profileID: string): Promise<{ profile: CreatorProfile }> {
  return requestJSON(`/api/creator-profiles/${encodeURIComponent(profileID)}`, creatorProfileEnvelopeSchema);
}

function creatorListURL(profileID: string, kind: "recipes" | "cookbooks" | "courses", offset: number) {
  const query = new URLSearchParams({
    limit: String(CREATOR_PROFILE_PAGE_SIZE),
    offset: String(offset),
  });
  return `/api/creator-profiles/${encodeURIComponent(profileID)}/${kind}?${query}`;
}

export function listCreatorRecipes(profileID: string, offset = 0): Promise<CreatorProfileList<CreatorRecipeItem>> {
  return requestJSON(creatorListURL(profileID, "recipes", offset), creatorRecipeListSchema);
}

export function listCreatorCookbooks(profileID: string, offset = 0): Promise<CreatorProfileList<CreatorCookbookItem>> {
  return requestJSON(creatorListURL(profileID, "cookbooks", offset), creatorCookbookListSchema);
}

export function listCreatorCourses(profileID: string, offset = 0): Promise<CreatorCourseProfileList> {
  return requestJSON(creatorListURL(profileID, "courses", offset), creatorCourseListSchema);
}
