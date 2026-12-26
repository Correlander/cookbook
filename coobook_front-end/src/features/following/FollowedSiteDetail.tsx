import { useState } from "react";
import { errorMessage } from "../../apiModels";
import type { FollowedSite } from "../../apiModels";
import RecipeCardContents from "../recipes/RecipeCardContents.tsx";
import {
  checkFollowedSite,
  chooseHref,
  followedGroups,
  followedHref,
  followedSource,
  recipesInGroup,
  siteName,
  stopFollowingSite,
} from "./followingApi.ts";

interface FollowedSiteDetailProps {
  initialSite: FollowedSite;
  /** The one cookbook to show, or nothing for everything followed there. */
  groupID: string;
  canManage: boolean;
}

export default function FollowedSiteDetail({ initialSite, groupID, canManage }: FollowedSiteDetailProps) {
  const [site, setSite] = useState(initialSite);
  const [query, setQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const group = followedGroups(site).find((item) => item.id === groupID);
  const title = group?.title ?? siteName(site);
  const recipes = recipesInGroup(site, group);
  const wanted = query.trim().toLowerCase();
  const shown = recipes.filter((recipe) => recipe.title.toLowerCase().includes(wanted));
  const lastRead = new Date(site.last_read_at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });

  async function check() {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const updated = await checkFollowedSite(site.id);
      setSite(updated);
      if (updated.state === "ok") setNotice("Up to date.");
    } catch (caught: unknown) {
      setError(errorMessage(caught, "Could not check for new recipes."));
    } finally {
      setBusy(false);
    }
  }

  async function stopFollowing() {
    if (!window.confirm(`Stop following ${followedSource(site)}? All its recipes will leave this site for everyone here. Copies people saved stay.`)) return;
    setBusy(true);
    setError("");
    try {
      await stopFollowingSite(site.id);
      window.location.assign("/cookbooks");
    } catch (caught: unknown) {
      setError(errorMessage(caught, "Could not stop following this site."));
      setBusy(false);
    }
  }

  return (
    <section className="cookbook-dashboard" aria-labelledby="followed-site-title">
      <div className="section-heading">
        <div>
          <span className="eyebrow">Following · from {followedSource(site)}</span>
          <h1 id="followed-site-title">{title}</h1>
        </div>
        {canManage && (
          <div>
            <a className="text-link" href={chooseHref(site.site_host)}>Change what we follow</a>
            <button className="text-link" type="button" disabled={busy} onClick={() => void check()}>
              Check for new recipes
            </button>
            <button className="text-link" type="button" disabled={busy} onClick={() => void stopFollowing()}>
              Stop following this site
            </button>
          </div>
        )}
      </div>
      {group?.description && <p>{group.description}</p>}
      <p className="cookbook-detail__navigation">
        <a className="text-link" href="/cookbooks">Back to cookbooks</a>
        {group && <a className="text-link" href={followedHref(site.id)}>See everything from {siteName(site)}</a>}
        <a
          className="text-link"
          href={`https://${site.site_host}${site.cookbooks.some((book) => book.id === groupID) ? `/cookbook?id=${encodeURIComponent(groupID)}` : ""}`}
          rel="noreferrer"
        >
          See it on {site.site_host}
        </a>
      </p>
      {site.state === "withdrawn" ? (
        <p className="form-message" role="status">
          {site.site_host} no longer shares anything with the public, so its recipes have been taken down here. They come back if it shares them again.
        </p>
      ) : site.state === "unreachable" ? (
        <p className="form-message" role="status">
          {site.site_host} couldn&apos;t be read at the last check. These are its recipes from {lastRead}.
        </p>
      ) : (
        <p className="cookbook-empty">
          These recipes belong to their own site and can&apos;t be edited here. New and changed ones arrive about once an hour. Last read {lastRead}.
        </p>
      )}
      {notice && <p role="status">{notice}</p>}
      {error && <p className="form-message" role="alert">{error}</p>}
      {recipes.length > 0 && (
        <label className="cookbook-search">
          <span className="visually-hidden">Search these recipes</span>
          <input value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search by title…" />
        </label>
      )}
      {shown.length > 0 ? (
        <div className="recipe-grid">
          {shown.map((recipe) => (
            <a className="recipe-card block" key={recipe.id} href={followedHref(site.id, group?.id, recipe.id)} aria-label={`Open ${recipe.title}`}>
              <RecipeCardContents
                title={recipe.title}
                creatorName={recipe.creator_name}
                image={recipe.image}
                prepMinutes={recipe.prep_time_minutes}
                cookMinutes={recipe.cook_time_minutes}
                stepCount={recipe.step_count}
                relationshipLabel={
                  recipe.news === "new" ? "New" : recipe.news === "changed" ? "Changed" : `From ${site.site_host}`
                }
              />
            </a>
          ))}
        </div>
      ) : site.state !== "withdrawn" && (
        <p className="cookbook-empty">{recipes.length ? "No recipe here has that in its title." : "Nothing you follow here is shared right now."}</p>
      )}
    </section>
  );
}
