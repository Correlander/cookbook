import { useState } from "react";

function escapeAttribute(value: string) {
  return value.replaceAll("&", "&amp;").replaceAll('"', "&quot;").replaceAll("<", "&lt;");
}

/** The code that shows a public recipe inside a page on another website. */
export default function EmbedCode({ recipeID, title }: { recipeID: string; title: string }) {
  const [full, setFull] = useState(false);
  const [message, setMessage] = useState("");
  const address = `${window.location.origin}/api/public/embed?id=${encodeURIComponent(recipeID)}${full ? "&full" : ""}`;
  const code = `<iframe src="${escapeAttribute(address)}" title="${escapeAttribute(title)}" loading="lazy" width="100%" height="${full ? 600 : 200}" style="max-width:640px;border:0"></iframe>`;

  async function copy() {
    try {
      await navigator.clipboard.writeText(code);
      setMessage("Code copied.");
    } catch {
      setMessage("Select the code above and copy it.");
    }
  }

  return (
    <details className="embed-code">
      <summary>Show it on another website</summary>
      <p>Paste this code into a blog post. Changes you make here show up there within about an hour.</p>
      <fieldset>
        <legend className="visually-hidden">What to show</legend>
        <label><input type="radio" name="embed-size" checked={!full} onChange={() => setFull(false)} /> A small card</label>
        <label><input type="radio" name="embed-size" checked={full} onChange={() => setFull(true)} /> The full recipe</label>
      </fieldset>
      <textarea aria-label="Code to paste" readOnly rows={4} value={code} onFocus={(event) => event.target.select()} />
      <button className="text-link" type="button" onClick={() => void copy()}>Copy code</button>
      {message && <p role="status">{message}</p>}
    </details>
  );
}
