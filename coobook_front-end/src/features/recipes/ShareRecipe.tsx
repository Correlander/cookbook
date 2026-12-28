import { useState } from "react";
import EmbedCode from "./EmbedCode.tsx";
import PrivateLink from "./PrivateLink.tsx";

/** Copies the recipe's link, then says who it will work for. */
export default function ShareRecipe({ recipeID, title, isOwner }: { recipeID: string; title: string; isOwner: boolean }) {
  const [message, setMessage] = useState("");
  const [canEmbed, setCanEmbed] = useState(false);
  const [isPublic, setIsPublic] = useState<boolean | null>(null);
  const query = encodeURIComponent(recipeID);
  const address = `${window.location.origin}/recipe?id=${query}`;

  async function share() {
    let copied = "Link copied.";
    try {
      // Copy before anything else: Safari only allows it straight after the click.
      await navigator.clipboard.writeText(address);
    } catch {
      copied = `Copy this link: ${address}`;
    }
    const status = await fetch(`/api/public/recipes/${query}`).then((response) => response.status, () => 0);
    setIsPublic(status === 200);
    setMessage(
      status === 200
        ? `${copied} Anyone can open it, and other recipe apps can import the recipe from it.`
        : status === 404
        ? `${copied} It isn’t public, so it only opens for people who can already see this recipe here.`
        : copied,
    );
    // Browsers keep embeds for an hour, so ask the server whether they are allowed now.
    setCanEmbed(status === 200 && await fetch(`/api/public/embed?id=${query}`, { cache: "no-store" }).then((response) => response.ok, () => false));
  }

  return (
    <>
      <button className="text-link" type="button" onClick={() => void share()}>Share</button>
      {message && <p className="share-message" role="status">{message}</p>}
      {canEmbed && <EmbedCode recipeID={recipeID} title={title} />}
      {isOwner && isPublic !== null && <PrivateLink recipeID={recipeID} isPublic={isPublic} />}
    </>
  );
}
