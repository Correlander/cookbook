import { useCallback, useEffect, useState } from "react";
import { errorMessage, recipeShareLinkSchema } from "../../apiModels.ts";
import type { RecipeShareLink } from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";

const failure = "Could not change the private link. Try again.";

async function send(recipeID: string, method: "GET" | "POST" | "DELETE"): Promise<RecipeShareLink> {
  const response = await fetch(`/api/recipes/${encodeURIComponent(recipeID)}/share-link`, { method, cache: "no-store" });
  if (response.ok) return readReply(response, recipeShareLinkSchema, failure);
  throw new Error(
    (await readErrorCode(response)) === "share_links_disabled"
      ? "This site no longer allows private links."
      : failure,
  );
}

/** Lets a recipe's owner make, replace or stop the link that opens it without an account. */
export default function PrivateLink({ recipeID, isPublic }: { recipeID: string; isPublic: boolean }) {
  const [link, setLink] = useState<RecipeShareLink | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");

  const change = useCallback(async (method: "GET" | "POST" | "DELETE", done: string) => {
    setBusy(true);
    setMessage("");
    try {
      setLink(await send(recipeID, method));
      setMessage(done);
    } catch (error: unknown) {
      setMessage(errorMessage(error, failure));
    } finally {
      setBusy(false);
    }
  }, [recipeID]);

  useEffect(() => void change("GET", ""), [change]);

  if (!link) return message ? <p className="share-message" role="alert">{message}</p> : null;
  // Anyone can already open a public recipe, so only an existing link matters.
  if (isPublic && !link.created_at && !message) return null;

  // The part after "#" stays in the browser, out of logs and other sites' sight.
  const address = link.token ? `${window.location.origin}/shared#${link.token}` : "";

  async function copy() {
    try {
      await navigator.clipboard.writeText(address);
      setMessage("Private link copied.");
    } catch {
      setMessage("Select the link above and copy it.");
    }
  }

  return (
    <div className="private-link">
      <h3>Private link</h3>
      {address ? (
        <>
          <p>Anyone with this link can read this recipe, without an account. Copy it now, because it isn’t shown again.</p>
          <input aria-label="Private link" readOnly value={address} onFocus={(event) => event.target.select()} />
        </>
      ) : !link.allowed ? (
        <p>
          {link.created_at
            ? "This recipe’s private link doesn’t open now, because this site doesn’t allow private links."
            : "To share this with someone who has no account, ask whoever runs this site to allow private links in its settings."}
        </p>
      ) : link.created_at ? (
        <p>Anyone with the link you made on {new Date(link.created_at).toLocaleDateString()} can read this recipe. A new link stops that one.</p>
      ) : (
        <p>Let someone without an account read this recipe. It stays out of every list, and you can stop it at any time.</p>
      )}
      <div>
        {address && <button className="text-link" type="button" onClick={() => void copy()}>Copy private link</button>}
        {link.allowed && !address && (
          <button className="text-link" type="button" disabled={busy} onClick={() => void change("POST", "")}>
            {link.created_at ? "Make a new link" : "Make a private link"}
          </button>
        )}
        {link.created_at && (
          <button className="text-link" type="button" disabled={busy} onClick={() => void change("DELETE", "The private link no longer opens this recipe.")}>
            Stop sharing
          </button>
        )}
      </div>
      {message && <p role="status">{message}</p>}
    </div>
  );
}
