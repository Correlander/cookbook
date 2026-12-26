import { useEffect, useState } from "react";
import AppNavigation from "./AppNavigation.tsx";
import { AppSessionProvider, SessionCheckError, useAppSession } from "./AppSession.tsx";
import type { FollowedSite, PublicRecipeDetail } from "../apiModels";
import RecipeDialog from "../features/recipes/RecipeDialog.tsx";
import ChooseFollowed from "../features/following/ChooseFollowed.tsx";
import FollowedSiteDetail from "../features/following/FollowedSiteDetail.tsx";
import {
  copyFollowedRecipe,
  followedGroups,
  followedHref,
  followedSource,
  getFollowedRecipe,
  getFollowedSite,
  listFollowedSites,
  siteName,
} from "../features/following/followingApi.ts";

type FollowedPage =
  | { status: "loading" }
  | { status: "unavailable" }
  | { status: "choose"; address: string }
  | { status: "ready"; site: FollowedSite; groupID: string; canManage: boolean; recipe: PublicRecipeDetail | null };

async function loadPage(): Promise<FollowedPage> {
  const params = new URLSearchParams(window.location.search);
  const address = params.get("choose") ?? "";
  if (address) return { status: "choose", address };
  const id = params.get("id") ?? "";
  const recipeID = params.get("recipe") ?? "";
  if (!id) return { status: "unavailable" };
  const [site, list, recipe] = await Promise.all([
    getFollowedSite(id),
    listFollowedSites(),
    recipeID ? getFollowedRecipe(id, recipeID) : null,
  ]);
  return { status: "ready", site, groupID: params.get("cookbook") ?? "", canManage: list.can_manage, recipe };
}

function FollowedRecipe({ site, groupID, recipe }: { site: FollowedSite; groupID: string; recipe: PublicRecipeDetail }) {
  const group = followedGroups(site).find((item) => item.id === groupID);
  return (
    <>
      <h1 className="sr-only">Recipe: {recipe.title}</h1>
      <section className="cookbook-dashboard" aria-label="Recipe detail navigation">
        <a className="text-link" href={followedHref(site.id, group?.id)}>Back to {group?.title ?? siteName(site)}</a>
      </section>
      <RecipeDialog
        recipe={recipe}
        currentUserID={null}
        presentation="page"
        followedFrom={{
          source: followedSource(site),
          host: site.site_host,
          url: `https://${site.site_host}/recipe?id=${encodeURIComponent(recipe.id)}`,
          onCopy: async () => {
            const copy = await copyFollowedRecipe(site.id, recipe.id);
            window.location.assign(`/recipe?id=${encodeURIComponent(copy.id)}`);
          },
        }}
        onClose={() => {}}
        onEdit={() => {}}
        onRestored={() => {}}
        onDelete={async () => {}}
        onTransfer={() => {}}
        canEdit={false}
        canDelete={false}
        canFork={false}
      />
    </>
  );
}

function FollowingPage() {
  const { state, currentUser, refreshSession } = useAppSession();
  const [page, setPage] = useState<FollowedPage>({ status: "loading" });

  useEffect(() => {
    if (state.status !== "authenticated") return;
    let active = true;
    setPage({ status: "loading" });
    loadPage()
      .then((result) => { if (active) setPage(result); })
      .catch(() => { if (active) setPage({ status: "unavailable" }); });
    return () => { active = false; };
  }, [state.status]);

  return (
    <div className="app-content">
      <AppNavigation
        currentUser={currentUser}
        pathname="/following"
        activeArea="library"
        sessionStatus={state.status}
        onRetrySession={() => void refreshSession()}
      />
      <main id="home" tabIndex={-1}>
        {state.status === "error" ? (
          <SessionCheckError message={state.message} onRetry={() => void refreshSession()} />
        ) : state.status === "anonymous" ? (
          <section className="cookbook-dashboard" aria-labelledby="following-signin-title">
            <h1 id="following-signin-title">Sign in to see these recipes</h1>
            <p>What this site follows on other sites is for people with an account here.</p>
            <a className="button button--green" href="/?signin=1">Sign in</a>
          </section>
        ) : state.status === "loading" || page.status === "loading" ? (
          <p className="cookbook-dashboard" role="status">Loading recipes…</p>
        ) : page.status === "unavailable" ? (
          <section className="cookbook-dashboard" aria-labelledby="following-unavailable-title">
            <h1 id="following-unavailable-title">Not available</h1>
            <p>This site doesn&apos;t follow that, or its cook has taken the recipe back.</p>
            <a className="text-link" href="/cookbooks">Back to cookbooks</a>
          </section>
        ) : page.status === "choose" ? (
          <ChooseFollowed address={page.address} />
        ) : page.recipe ? (
          <FollowedRecipe site={page.site} groupID={page.groupID} recipe={page.recipe} />
        ) : (
          <FollowedSiteDetail initialSite={page.site} groupID={page.groupID} canManage={page.canManage} />
        )}
      </main>
    </div>
  );
}

export default function FollowingRoot() {
  return <AppSessionProvider><FollowingPage /></AppSessionProvider>;
}
