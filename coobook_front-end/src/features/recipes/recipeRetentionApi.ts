import { z } from "zod";
import { readErrorCode, readReply } from "../../shared/reply.ts";

export class RecipeRetentionApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string) {
    super(code);
    this.name = "RecipeRetentionApiError";
    this.status = status;
    this.code = code;
  }
}

export async function queueRecipeRetention(
  recipeId: string,
  expectedRecipeVersion: number,
  signal?: AbortSignal,
): Promise<{ status: "queued" }> {
  if (!Number.isSafeInteger(expectedRecipeVersion) || expectedRecipeVersion < 1)
    throw new RecipeRetentionApiError(400, "invalid_recipe_version");

  const response = await fetch(
    `/api/recipes/${encodeURIComponent(recipeId)}/federation-retention`,
    {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ expected_recipe_version: expectedRecipeVersion }),
    },
  );

  if (response.status !== 202)
    throw new RecipeRetentionApiError(response.status, await readErrorCode(response) ?? "request_failed");

  try {
    return await readReply(response, z.object({ status: z.literal("queued") }), "invalid_response");
  } catch {
    throw new RecipeRetentionApiError(202, "invalid_response");
  }
}
