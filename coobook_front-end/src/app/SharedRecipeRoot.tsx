import { useEffect, useState } from "react";
import AppNavigation from "./AppNavigation.tsx";
import { AppSessionProvider, useAppSession } from "./AppSession.tsx";
import RecipeDialog from "../features/recipes/RecipeDialog.tsx";
import { fetchSharedPhoto, fetchSharedRecipe } from "../features/recipes/sharedRecipeApi.ts";
import type { PublicRecipeDetail } from "../apiModels.ts";

type Shared = { status: "loading" | "unavailable" | "failed" } | { status: "ready"; recipe: PublicRecipeDetail };

/** The page that a recipe's private link opens. The link's secret is after the "#". */
function SharedRecipePage() {
  const { state, currentUser, refreshSession } = useAppSession();
  const [token, setToken] = useState<string | null>(null);
  const [shared, setShared] = useState<Shared>({ status: "loading" });

  useEffect(() => {
    const readToken = () => setToken(window.location.hash.slice(1));
    readToken();
    window.addEventListener("hashchange", readToken);
    return () => window.removeEventListener("hashchange", readToken);
  }, []);

  useEffect(() => {
    if (token === null) return;
    let active = true;
    async function open(secret: string) {
      setShared({ status: "loading" });
      try {
        const recipe = await fetchSharedRecipe(secret);
        if (!active) return;
        if (!recipe) {
          setShared({ status: "unavailable" });
          return;
        }
        setShared({ status: "ready", recipe: { ...recipe, image: undefined } });
        const image = recipe.image ? await fetchSharedPhoto(recipe.image, secret) : undefined;
        if (active && image) setShared({ status: "ready", recipe: { ...recipe, image } });
      } catch {
        if (active) setShared({ status: "failed" });
      }
    }
    void open(token);
    return () => {
      active = false;
    };
  }, [token]);

  return (
    <div className="app-content">
      <AppNavigation
        currentUser={currentUser}
        pathname="/shared"
        sessionStatus={state.status}
        onRetrySession={() => void refreshSession()}
      />
      <main id="home" tabIndex={-1}>
        {shared.status === "ready" ? (
          <>
            <h1 className="sr-only">Recipe: {shared.recipe.title}</h1>
            <RecipeDialog
              recipe={shared.recipe}
              currentUserID={null}
              presentation="page"
              sharedByLink
              onClose={() => {}}
              onEdit={() => {}}
              onRestored={() => {}}
              onDelete={() => Promise.resolve()}
              onTransfer={() => {}}
              canEdit={false}
              canDelete={false}
              canFork={false}
            />
          </>
        ) : shared.status === "loading" ? (
          <p className="cookbook-dashboard" role="status">Loading recipe…</p>
        ) : (
          <section className="cookbook-dashboard" aria-labelledby="shared-unavailable-title">
            <h1 id="shared-unavailable-title">
              {shared.status === "failed" ? "Could not load this recipe" : "This link doesn’t open a recipe"}
            </h1>
            <p>
              {shared.status === "failed"
                ? "Check your connection, then reload the page."
                : "It may be incomplete, or the person who sent it may have stopped sharing. Ask them for a new link."}
            </p>
          </section>
        )}
      </main>
    </div>
  );
}

export default function SharedRecipeRoot() {
  return (
    <AppSessionProvider>
      <SharedRecipePage />
    </AppSessionProvider>
  );
}
