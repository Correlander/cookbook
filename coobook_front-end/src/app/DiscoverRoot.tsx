import { useEffect, useState } from "react";
import AppNavigation from "./AppNavigation.tsx";
import { AppSessionProvider, SessionCheckError, useAppSession } from "./AppSession.tsx";
import RecipeCollection from "../features/recipes/RecipeCollection.tsx";
import useRecipeFeed from "../features/recipes/useRecipeFeed.ts";
import RecipeCardContents from "../features/recipes/RecipeCardContents.tsx";
import { recipeRelationshipLabel } from "../features/recipes/recipeRelationship.ts";
import CookbookCollection from "../features/cookbooks/CookbookCollection.tsx";
import FollowedCookbooks from "../features/following/FollowedCookbooks.tsx";
import PublicCourses from "../PublicCourses.tsx";
import ViewSwitcher from "../components/ViewSwitcher.tsx";
import usePublicAuthConfig from "../features/auth/usePublicAuthConfig.ts";

type DiscoverType = "recipes" | "cookbooks" | "courses";
const discoverTypes: DiscoverType[] = ["recipes", "cookbooks", "courses"];
const discoverOptions = discoverTypes.map((type) => ({ value: type, label: type[0].toUpperCase() + type.slice(1) }));

function routeFromSearch(search: string) {
  const params = new URLSearchParams(search);
  const candidate = params.get("type");
  return {
    type: discoverTypes.includes(candidate as DiscoverType) ? candidate as DiscoverType : "recipes" as DiscoverType,
    query: params.get("q") ?? "",
  };
}

function DiscoverPage() {
  const { state, currentUser, refreshSession } = useAppSession();
  const [route, setRoute] = useState({ type: "recipes" as DiscoverType, query: "" });
  const { state: publicConfigState } = usePublicAuthConfig();
  const coursesEnabled = publicConfigState.status === "ready"
    ? publicConfigState.config.courses_enabled && publicConfigState.config.public_instance
    : publicConfigState.status === "loading" ? null : false;

  useEffect(() => {
    const syncRoute = () => setRoute(routeFromSearch(window.location.search));
    syncRoute();
    window.addEventListener("popstate", syncRoute);
    return () => window.removeEventListener("popstate", syncRoute);
  }, []);

  function updateRoute(next: Partial<typeof route>, push = true) {
    const value = { ...route, ...next };
    const params = new URLSearchParams();
    params.set("type", value.type);
    if (value.query.trim()) params.set("q", value.query.trim());
    const method = push ? "pushState" : "replaceState";
    window.history[method]({}, "", `/discover?${params}`);
    setRoute(value);
  }

  return (
    <div className="app-content">
      <AppNavigation
        currentUser={currentUser}
        pathname="/discover"
        activeArea="discover"
        sessionStatus={state.status}
        onRetrySession={() => void refreshSession()}
        publicConfigState={publicConfigState}
        query={route.type === "recipes" ? route.query : undefined}
        onQueryChange={route.type === "recipes" ? (query) => updateRoute({ query }, false) : undefined}
      />
      <main id="home" tabIndex={-1}>
        <section className="dashboard-welcome">
          <div><span className="eyebrow">Browse this Cookbook</span><h1>Browse</h1><p>Everything you can open on this Cookbook, whoever added it.</p></div>
        </section>
        <ViewSwitcher label="Browse type" hrefFor={(type) => `/discover?type=${type}`} value={route.type} options={discoverOptions.filter((option) => option.value !== "courses" || coursesEnabled === true)} onChange={(type) => updateRoute({ type, query: type === "recipes" ? route.query : "" })} />
        {state.status === "loading" ? <p className="cookbook-dashboard" role="status">Checking your session…</p> :
          state.status === "error" ? <SessionCheckError message={state.message} onRetry={() => void refreshSession()} /> :
            route.type === "recipes" ? <DiscoverRecipes signedIn={state.status === "authenticated"} currentUserID={currentUser?.id ?? null} query={route.query} /> :
              route.type === "cookbooks" ? <>
                <CookbookCollection mode={state.status === "authenticated" ? "accessible" : "public"} user={currentUser} surface="page" readOnly />
                {state.status === "authenticated" && <FollowedCookbooks />}
              </> :
                coursesEnabled === null ? <p role="status">Checking whether courses are turned on…</p> :
                  coursesEnabled ? <PublicCourses /> : <p className="cookbook-empty">Public courses are unavailable on this Cookbook.</p>}
      </main>
    </div>
  );
}

function DiscoverRecipes({ signedIn, currentUserID, query }: { signedIn: boolean; currentUserID: string | null; query: string }) {
  const feed = useRecipeFeed({ signedIn, query });
  return <RecipeCollection
    signedIn={signedIn}
    query={query}
    feed={feed}
    heading="Recipes"
    emptyMessage="No recipes here yet."
    onOpenRecipe={() => {}}
    renderRecipe={(recipe) => {
      return <a key={recipe.id} className="recipe-card block" href={`/recipe?id=${encodeURIComponent(recipe.id)}`} aria-label={`Open ${recipe.title}`}><RecipeCardContents title={recipe.title} creatorName={recipe.creator_name} creatorAttributions={currentUserID ? recipe.creator_attributions : undefined} image={recipe.image} prepMinutes={recipe.prep_time_minutes} cookMinutes={recipe.cook_time_minutes} stepCount={recipe.steps?.length ?? 0} relationshipLabel={recipeRelationshipLabel(recipe, currentUserID)} /></a>;
    }}
  />;
}

export default function DiscoverRoot() {
  return <AppSessionProvider><DiscoverPage /></AppSessionProvider>;
}
