import { publicRecipeDetailSchema } from "../../apiModels.ts";
import type { PublicRecipeDetail } from "../../apiModels.ts";
import { readReply } from "../../shared/reply.ts";

function fetchWithLink(address: string, token: string) {
  return fetch(address, { cache: "no-store", headers: { Authorization: `Bearer ${token}` } });
}

/** Reads the recipe that a private link opens, or null when it opens nothing. */
export async function fetchSharedRecipe(token: string): Promise<PublicRecipeDetail | null> {
  // Only letters and digits are ever in a link. Anything else can't be sent.
  if (!/^[A-Z0-9]+$/.test(token)) return null;
  const response = await fetchWithLink("/api/public/shared-recipe", token);
  if (response.status === 404) return null;
  if (!response.ok) throw new Error("Recipe unavailable");
  return readReply(response, publicRecipeDetailSchema, "Recipe unavailable");
}

/**
 * Reads the photo as a data: address. An <img> can't send the link along, and
 * the site's content security policy allows data: images. Without the photo the
 * recipe is still worth showing, so a failure gives nothing.
 */
export async function fetchSharedPhoto(address: string, token: string): Promise<string | undefined> {
  try {
    const response = await fetchWithLink(address, token);
    if (!response.ok) return undefined;
    const photo = await response.blob();
    return await new Promise((resolve) => {
      const reader = new FileReader();
      reader.onload = () => resolve(typeof reader.result === "string" ? reader.result : undefined);
      reader.onerror = () => resolve(undefined);
      reader.readAsDataURL(photo);
    });
  } catch {
    return undefined;
  }
}
