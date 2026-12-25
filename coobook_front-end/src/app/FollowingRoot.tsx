import { useEffect, useState } from "react";
import AppNavigation from "./AppNavigation.tsx";
import { AppSessionProvider, SessionCheckError, useAppSession } from "./AppSession.tsx";
import type { PublicRecipeDetail } from "../apiModels";
import RecipeDialog from "../features/recipes/RecipeDialog.tsx";
import FollowedCookbookDetail from "../features/following/FollowedCookbookDetail.tsx";
import {
  copyFollowedRecipe,
  followedCookbookHref,
  followedSource,
  getFollowedCookbook,
  getFollowedRecipe,
  listFollowedCookbooks,
} from "../features/following/followingApi.ts";
import type { FollowedCookbook } from "../features/following/followingApi.ts";

type FollowedPage =
  | { status: "loading" | "unavailable" }
  | { status: "ready"; book: FollowedCookbook; canManage: boolean; recipe: PublicRecipeDetail | null };

async function loadPage(): Promise<FollowedPage> {
  const params = new URLSearchParams(window.location.search);
  const id = params.get("id") ?? "";
  const recipeID = params.get("recipe") ?? "";
  if (!id) return { status: "unavailable" };
  const [book, list, recipe] = await Promise.all([
    getFollowedCookbook(id),
    listFollowedCookbooks(),
    recipeID ? getFollowedRecipe(id, recipeID) : null,
  ]);
  return { status: "ready", book, canManage: list.can_manage, recipe };
}

function FollowedRecipe({ book, recipe }: { book: FollowedCookbook; recipe: PublicRecipeDetail }) {
  return (
    <>
      <h1 className="sr-only">Recipe: {recipe.title}</h1>
      <section className="cookbook-dashboard" aria-label="Recipe detail navigation">
        <a className="text-link" href={followedCookbookHref(book.id)}>Back to {book.title}</a>
      </section>
      <RecipeDialog
        recipe={recipe}
        currentUserID={null}
        presentation="page"
        followedFrom={{
          source: followedSource(book),
          host: book.site_host,
          url: `${new URL(book.source_url).origin}/recipe?id=${encodeURIComponent(recipe.id)}`,
          onCopy: async () => {
            const copy = await copyFollowedRecipe(book.id, recipe.id);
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
            <h1 id="following-signin-title">Sign in to see this cookbook</h1>
            <p>Cookbooks followed from other sites are for people with an account here.</p>
            <a className="button button--green" href="/?signin=1">Sign in</a>
          </section>
        ) : state.status === "loading" || page.status === "loading" ? (
          <p className="cookbook-dashboard" role="status">Loading cookbook…</p>
        ) : page.status === "unavailable" ? (
          <section className="cookbook-dashboard" aria-labelledby="following-unavailable-title">
            <h1 id="following-unavailable-title">Not available</h1>
            <p>This site doesn&apos;t follow that cookbook, or its cook has taken the recipe back.</p>
            <a className="text-link" href="/cookbooks">Back to cookbooks</a>
          </section>
        ) : page.status === "ready" && page.recipe ? (
          <FollowedRecipe book={page.book} recipe={page.recipe} />
        ) : page.status === "ready" ? (
          <FollowedCookbookDetail initialBook={page.book} canManage={page.canManage} />
        ) : null}
      </main>
    </div>
  );
}

export default function FollowingRoot() {
  return <AppSessionProvider><FollowingPage /></AppSessionProvider>;
}
