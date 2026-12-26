import { useState } from "react";

/** Copies the recipe's link, then says who it will work for. */
export default function ShareRecipe({ recipeID }: { recipeID: string }) {
  const [message, setMessage] = useState("");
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
    setMessage(
      status === 200
        ? `${copied} Anyone can open it, and other recipe apps can import the recipe from it.`
        : status === 404
        ? `${copied} It isn’t public, so it only opens for people who can already see this recipe here.`
        : copied,
    );
  }

  return (
    <>
      <button className="text-link" type="button" onClick={() => void share()}>Share</button>
      {message && <p className="share-message" role="status">{message}</p>}
    </>
  );
}
