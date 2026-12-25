import { useState } from "react";
import { errorMessage } from "../../apiModels";
import RecipeCardContents from "../recipes/RecipeCardContents.tsx";
import {
  checkFollowedCookbook,
  followedCookbookHref,
  followedSource,
  stopFollowingCookbook,
} from "./followingApi.ts";
import type { FollowedCookbook } from "./followingApi.ts";

interface FollowedCookbookDetailProps {
  initialBook: FollowedCookbook;
  canManage: boolean;
}

export default function FollowedCookbookDetail({ initialBook, canManage }: FollowedCookbookDetailProps) {
  const [book, setBook] = useState(initialBook);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const recipes = book.recipes ?? [];
  const wanted = query.trim().toLowerCase();
  const shown = recipes.filter((recipe) => recipe.title.toLowerCase().includes(wanted));
  const lastRead = new Date(book.last_read_at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });

  async function check() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const updated = await checkFollowedCookbook(book.id);
      setBook(updated);
      if (updated.state === "ok") setNotice("Up to date.");
    } catch (caught: unknown) {
      setError(errorMessage(caught, "Could not check for new recipes."));
    } finally {
      setBusy(false);
    }
  }

  async function stopFollowing() {
    if (!window.confirm(`Stop following “${book.title}”? Its recipes will leave this site for everyone here.`)) return;
    setBusy(true);
    setError("");
    try {
      await stopFollowingCookbook(book.id);
      window.location.assign("/cookbooks");
    } catch (caught: unknown) {
      setError(errorMessage(caught, "Could not stop following this cookbook."));
      setBusy(false);
    }
  }

  return (
    <section className="cookbook-dashboard" aria-labelledby="followed-cookbook-title">
      <div className="section-heading">
        <div>
          <span className="eyebrow">Following · from {followedSource(book)}</span>
          <h1 id="followed-cookbook-title">{book.title}</h1>
        </div>
        {canManage && (
          <div>
            <button className="text-link" type="button" disabled={busy} onClick={() => void check()}>
              Check for new recipes
            </button>
            <button className="text-link" type="button" disabled={busy} onClick={() => void stopFollowing()}>
              Stop following
            </button>
          </div>
        )}
      </div>
      {book.description && <p>{book.description}</p>}
      <p className="cookbook-detail__navigation">
        <a className="text-link" href="/cookbooks">Back to cookbooks</a>
        <a className="text-link" href={book.source_url} rel="noreferrer">See it on {book.site_host}</a>
      </p>
      {book.state === "withdrawn" ? (
        <p className="form-message" role="status">
          {book.site_host} no longer shares this cookbook, so its recipes have been taken down here. They come back if it is shared again.
        </p>
      ) : book.state === "unreachable" ? (
        <p className="form-message" role="status">
          {book.site_host} couldn&apos;t be read at the last check. These are its recipes from {lastRead}.
        </p>
      ) : (
        <p className="cookbook-empty">
          These recipes belong to their own site and can&apos;t be edited here. New and changed ones arrive about once an hour. Last read {lastRead}.
          {book.offered_recipe_count > recipes.length && ` Showing ${recipes.length} of ${book.offered_recipe_count} recipes.`}
        </p>
      )}
      {notice && <p role="status">{notice}</p>}
      {error && <p className="form-message" role="alert">{error}</p>}
      {recipes.length > 0 && (
        <label className="cookbook-search">
          <span className="visually-hidden">Search this cookbook</span>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search by title…" />
        </label>
      )}
      {shown.length > 0 ? (
        <div className="recipe-grid">
          {shown.map((recipe) => (
            <a className="recipe-card block" key={recipe.id} href={followedCookbookHref(book.id, recipe.id)} aria-label={`Open ${recipe.title}`}>
              <RecipeCardContents
                title={recipe.title}
                creatorName={recipe.creator_name}
                image={recipe.image}
                prepMinutes={recipe.prep_time_minutes}
                cookMinutes={recipe.cook_time_minutes}
                stepCount={recipe.step_count}
                relationshipLabel={
                  recipe.news === "new" ? "New" : recipe.news === "changed" ? "Changed" : `From ${book.site_host}`
                }
              />
            </a>
          ))}
        </div>
      ) : book.state !== "withdrawn" && (
        <p className="cookbook-empty">{recipes.length ? "No recipe here has that in its title." : "This cookbook has no recipes yet."}</p>
      )}
    </section>
  );
}
