import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { errorMessage } from "../../apiModels";
import Icon from "../recipes/RecipeIcon.tsx";
import {
  followCookbook,
  followedCookbookHref,
  followedSource,
  listFollowedCookbooks,
} from "./followingApi.ts";
import type { FollowedCookbook, FollowedCookbookList } from "./followingApi.ts";

function statusLine(book: FollowedCookbook) {
  if (book.state === "withdrawn") return "No longer shared";
  const count = `${book.recipe_count} ${book.recipe_count === 1 ? "recipe" : "recipes"}`;
  return book.news_count ? `${count} · ${book.news_count} new or changed` : count;
}

function FollowForm({ onFollowed }: { onFollowed: (book: FollowedCookbook) => void }) {
  const [address, setAddress] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true);
    setError("");
    try {
      onFollowed(await followCookbook(address));
      setAddress("");
    } catch (caught: unknown) {
      setError(errorMessage(caught, "Could not follow that cookbook. Try again."));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="follow-form" onSubmit={submit}>
      <label htmlFor="follow-address">Follow a cookbook on another Cookbook site</label>
      <div>
        <input
          id="follow-address"
          type="url"
          inputMode="url"
          autoComplete="off"
          placeholder="https://their-site.com/cookbook?id=…"
          value={address}
          onChange={(event) => setAddress(event.target.value)}
          aria-describedby="follow-address-help"
          required
        />
        <button className="button button--green" type="submit" disabled={saving}>
          {saving ? "Reading their cookbook…" : "Follow"}
        </button>
      </div>
      <p id="follow-address-help">
        Open the public cookbook on their site and paste its address here. Everyone signed in to this site will see it.
      </p>
      {error && <p className="form-message" role="alert">{error}</p>}
    </form>
  );
}

/** Cookbooks this site follows elsewhere, kept apart from the family's own. */
export default function FollowedCookbooks() {
  const [list, setList] = useState<FollowedCookbookList | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    listFollowedCookbooks()
      .then((result) => { if (active) setList(result); })
      .catch((caught: unknown) => {
        if (active) setError(errorMessage(caught, "Could not load the cookbooks this site follows."));
      });
    return () => { active = false; };
  }, []);

  if (!error && (!list || (!list.can_manage && list.cookbooks.length === 0))) return null;
  return (
    <section className="cookbook-dashboard" aria-labelledby="followed-cookbooks-title">
      <div className="section-heading">
        <div>
          <span className="eyebrow">From other Cookbook sites</span>
          <h2 id="followed-cookbooks-title">Following</h2>
        </div>
      </div>
      {error && <p className="form-message" role="alert">{error}</p>}
      {list && list.cookbooks.length > 0 && (
        <div className="cookbook-grid">
          {list.cookbooks.map((book) => (
            <article className="cookbook-card" key={book.id}>
              <span className="notebook-banner__icon" aria-hidden="true"><Icon name="book" size={24} /></span>
              <h3>{book.title}</h3>
              <p>From {followedSource(book)}</p>
              <span className="recipe-card__category">{statusLine(book)}</span>
              <a className="text-link" href={followedCookbookHref(book.id)} aria-label={`Open ${book.title}`}>Open cookbook</a>
            </article>
          ))}
        </div>
      )}
      {list?.can_manage && (
        <FollowForm
          onFollowed={(book) => setList((current) => current && { ...current, cookbooks: [...current.cookbooks, book] })}
        />
      )}
    </section>
  );
}
