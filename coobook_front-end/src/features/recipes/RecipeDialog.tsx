import { z } from "zod";
import { lazy, useEffect, useRef, useState } from "react";
import FeatureIsland from "../../components/FeatureIsland.tsx";
import {
  errorMessage,
  recipeRevisionDiffSchema,
  recipeRevisionSchema,
  recipeSchema,
} from "../../apiModels.ts";
import type {
  PublicRecipeDetail,
  Recipe,
  RecipeBookmarkView,
  RecipeRevision,
  RecipeRevisionDiff,
} from "../../apiModels.ts";
import { scaleQuantity } from "../../quantity.ts";
import { stepTiming } from "../../steps.ts";
import useModalFocus from "../../useModalFocus.ts";
import BookmarkAction from "../library/BookmarkAction.tsx";
import CreatorCredits from "../creator/CreatorCredits.tsx";
import Icon from "./RecipeIcon.tsx";
import ShareRecipe from "./ShareRecipe.tsx";
import { readErrorCode, readReply } from "../../shared/reply.ts";

type RecipeDetailPresentation = Recipe | PublicRecipeDetail;

const CookingMode = lazy(() => import("../../CookingMode.tsx"));
const RecipePublicationPanel = lazy(
  () => import("./RecipePublicationPanel.tsx"),
);

function isLocalRecipe(
  recipe: RecipeDetailPresentation,
): recipe is Recipe {
  return "can_edit" in recipe;
}

async function apiFailure(
  response: Response,
  fallback: string,
): Promise<Error> {
  if ((await readErrorCode(response)) === "reauthentication_required")
    return new Error("Sign in again before transferring recipe ownership.");
  return new Error(fallback);
}
const restoreProblems: Record<string, string> = {
  version_conflict: "This recipe changed elsewhere. Reload it before restoring.",
  visibility_owner_only: "Only the recipe’s owner can restore this version, because it changes who can see the recipe.",
  instance_private: "This version was visible to visitors, and this site no longer allows public browsing.",
  publisher_profile_required: "Add a public name to your creator profile before making this recipe public.",
};
interface RecipeHistoryProps {
  recipe: Recipe;
  onRestored: (recipe: Recipe) => void;
}

function RecipeHistory({ recipe, onRestored }: RecipeHistoryProps) {
  const [revisions, setRevisions] = useState<RecipeRevision[]>([]),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true),
    [restoring, setRestoring] = useState(false),
    [comparing, setComparing] = useState(false),
    [diff, setDiff] = useState<RecipeRevisionDiff | null>(null);
  useEffect(() => {
    let active = true;
    setLoading(true);
    setDiff(null);
    fetch(`/api/recipes/${recipe.id}/revisions`)
      .then(async (response) => {
        if (!response.ok) throw new Error("Could not load revision history.");
        const data = await readReply(response, z.array(recipeRevisionSchema), "Could not load revision history.");
        if (active) setRevisions(data);
      })
      .catch((err: unknown) => {
        if (active)
          setError(errorMessage(err, "Could not load revision history."));
      })
      .finally(() => {
        if (active) setLoading(false);
      });
    return () => {
      active = false;
    };
  }, [recipe.id, recipe.version]);
  async function compare(version: number) {
    setError("");
    setComparing(true);
    try {
      const response = await fetch(
        `/api/recipes/${recipe.id}/revisions/diff?from=${version}&to=${recipe.version}`,
      );
      if (!response.ok) throw new Error("Could not compare these versions.");
      setDiff(await readReply(response, recipeRevisionDiffSchema, "Could not compare these versions."));
    } catch (err: unknown) {
      setError(errorMessage(err, "Could not compare these versions."));
    } finally {
      setComparing(false);
    }
  }
  async function restore({ version, visibility }: RecipeRevision) {
    const audienceChange = visibility === recipe.visibility
      ? ""
      : visibility === "public"
        ? " That version was public, so this makes the recipe public again and anyone may be able to read it."
        : ` That version was ${visibility}, so this makes the recipe ${visibility} again.`;
    if (!window.confirm(`Restore version ${version} as a new revision?${audienceChange}`))
      return;
    setError("");
    setRestoring(true);
    try {
      const response = await fetch(
        `/api/recipes/${recipe.id}/revisions/${version}/restore`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            expected_version: recipe.version,
            // The question above said that it becomes public.
            ...(visibility === "public" && audienceChange ? { confirm_public_access: true } : {}),
          }),
        },
      );
      if (!response.ok) {
        const code = (await readErrorCode(response)) ?? "";
        throw new Error(restoreProblems[code] ?? "Could not restore this revision.");
      }
      onRestored(await readReply(response, recipeSchema, "Could not restore this revision."));
    } catch (err: unknown) {
      setError(errorMessage(err, "Could not restore this revision."));
    } finally {
      setRestoring(false);
    }
  }
  return (
    <div className="passkey-list" aria-label="Recipe version history">
      <h3>Version history</h3>
      {loading ? (
        <p>Loading history…</p>
      ) : (
        revisions.map((item) => (
          <div className="passkey-row" key={item.id}>
            <span>
              Version {item.version}: {item.title}
              <small>
                {item.editor_name} ·{" "}
                {new Date(item.created_at).toLocaleString()}
              </small>
            </span>
            {item.version < recipe.version && (
              <>
                <button
                  className="text-link"
                  type="button"
                  disabled={comparing}
                  onClick={() => compare(item.version)}
                >
                  Compare
                </button>
                <button
                  className="text-link"
                  type="button"
                  disabled={restoring}
                  onClick={() => restore(item)}
                >
                  Restore
                </button>
              </>
            )}
          </div>
        ))
      )}
      {diff && (
        <div>
          <h4>
            Changes from version {diff.from_version} to {diff.to_version}
          </h4>
          {Object.keys(diff.changes).length ? (
            Object.entries(diff.changes).map(([field, change]) => (
              <p key={field}>
                <strong>{field}:</strong> {JSON.stringify(change.before)} →{" "}
                {JSON.stringify(change.after)}
              </p>
            ))
          ) : (
            <p>No differences.</p>
          )}
        </div>
      )}
      {error && (
        <p className="form-message" role="alert">
          {error}
        </p>
      )}
    </div>
  );
}
interface RecipeDialogProps {
  recipe: RecipeDetailPresentation | null;
  currentUserID: string | null;
  onClose: () => void;
  onEdit: (recipe: Recipe) => void;
  onRestored: (recipe: Recipe) => void;
  onDelete: (recipe: Recipe) => Promise<void>;
  onTransfer: (recipeID: string) => void;
  canEdit: boolean;
  canDelete: boolean;
  canFork: boolean;
  presentation?: "dialog" | "page";
  publicRead?: boolean;
  /** Set when someone opened the recipe with its private link, which only allows reading. */
  sharedByLink?: boolean;
  /** Set when the recipe lives on another Cookbook site that this one follows. */
  followedFrom?: { source: string; host: string; url: string; onCopy: () => Promise<void> };
  bookmark?: RecipeBookmarkView;
  onBookmarkChange?: (
    bookmark: RecipeBookmarkView | null,
    created?: boolean,
    removed?: RecipeBookmarkView,
  ) => void;
  onCopied?: (recipe: Recipe) => void;
}

function RecipeDialog({
  recipe,
  currentUserID,
  onClose,
  onEdit,
  onRestored,
  onDelete,
  onTransfer,
  canEdit,
  canDelete,
  canFork,
  presentation = "dialog",
  publicRead = false,
  sharedByLink = false,
  followedFrom,
  bookmark,
  onBookmarkChange,
  onCopied,
}: RecipeDialogProps) {
  const dialogRef = useRef<HTMLElement>(null);
  useModalFocus(
    dialogRef,
    () => {
      if (!document.querySelector("[data-cooking-mode]")) onClose();
    },
    Boolean(recipe) && presentation === "dialog",
  );
  const [historyOpen, setHistoryOpen] = useState(false),
    [transferEmail, setTransferEmail] = useState(""),
    [transferring, setTransferring] = useState(false),
    [transferError, setTransferError] = useState(""),
    [cookingOpen, setCookingOpen] = useState(false),
    [deleteError, setDeleteError] = useState(""),
    [deleting, setDeleting] = useState(false),
    [copying, setCopying] = useState(false),
    [targetServings, setTargetServings] = useState(""),
    [publicationOpen, setPublicationOpen] = useState(false);
  const [savedBookmark, setSavedBookmark] = useState(bookmark);
  useEffect(() => {
    setHistoryOpen(false);
    setPublicationOpen(false);
    setDeleteError("");
    setTargetServings(recipe?.servings ? String(recipe.servings) : "");
  }, [recipe?.id, recipe?.servings]);
  useEffect(() => setSavedBookmark(bookmark), [bookmark]);
  const servingFactor =
    recipe && recipe.servings > 0 && Number(targetServings) > 0
      ? Number(targetServings) / recipe.servings
      : 1;
  const displayedIngredients =
    recipe?.ingredients?.map((item) => ({
      ...item,
      quantity: scaleQuantity(item.quantity ?? "", servingFactor),
    })) || [];
  if (!recipe) return null;
  const currentRecipe = recipe;
  const localRecipe = isLocalRecipe(currentRecipe);
  // A copy saved from a followed cookbook keeps the original's address.
  const sourceAddress = localRecipe && currentRecipe.source_recipe_id?.startsWith("https://")
    ? currentRecipe.source_recipe_id
    : null;
  const bookmarkTarget = { local_recipe_id: currentRecipe.id };
  async function moveToTrash(): Promise<void> {
    if (!isLocalRecipe(currentRecipe)) return;
    if (!window.confirm(`Move “${currentRecipe.title}” to your trash?`)) return;
    setDeleting(true);
    setDeleteError("");
    try {
      await onDelete(currentRecipe);
    } catch (error: unknown) {
      setDeleteError(
        errorMessage(error, "Could not move this recipe to trash."),
      );
    } finally {
      setDeleting(false);
    }
  }
  const content = (
      <section
        ref={dialogRef}
        tabIndex={-1}
        className={`recipe-dialog ${presentation === "page" ? "mx-auto max-h-none!" : ""}`}
        role={presentation === "dialog" ? "dialog" : undefined}
        aria-modal={presentation === "dialog" ? true : undefined}
        aria-labelledby="dialog-title"
      >
        {presentation === "dialog" && (
          <button
            className="icon-button dialog-close"
            aria-label="Close recipe"
            onClick={onClose}
          >
            <Icon name="close" />
          </button>
        )}
        {"image" in recipe && recipe.image ? (
          <img className="recipe-dialog__image" src={recipe.image} alt="" />
        ) : (
          <div className={`recipe-dialog__placeholder${presentation === "page" ? " recipe-dialog__placeholder--short" : ""}`} aria-hidden="true" />
        )}
        <div className="recipe-dialog__content">
          <span className="eyebrow">
            {recipe.creator_name ? `By ${recipe.creator_name}` : "Cookbook recipe"}
          </span>
          <h2 id="dialog-title">{recipe.title}</h2>
          <p>{recipe.description}</p>
          {currentUserID && isLocalRecipe(currentRecipe) && (
            <CreatorCredits
              attributions={currentRecipe.creator_attributions}
              resourceKind="recipe"
              currentUserID={currentUserID}
            />
          )}
          {currentUserID && localRecipe && currentRecipe.owner_id === currentUserID ? (
            <p className="dialog-note">
              {currentRecipe.source_recipe_id
                ? "Owned by you · Your copy"
                : "Owned by you"}
            </p>
          ) : followedFrom ? (
            <p className="dialog-note">From {followedFrom.source}</p>
          ) : sharedByLink ? (
            <p className="dialog-note">Shared with you by private link</p>
          ) : publicRead ? (
            <p className="dialog-note">Public on this instance</p>
          ) : (
            <p className="dialog-note">Everyone with an account on this site can see it</p>
          )}
          {"source_recipe_id" in recipe && recipe.source_recipe_id && (
            <p className="dialog-note">
              A copy of a recipe by {recipe.creator_name || "another cook"}.
              {sourceAddress && (
                <>
                  {" "}
                  <a className="underline!" href={sourceAddress} rel="noreferrer">
                    See the original on {sourceAddress.split("/")[2]}
                  </a>
                </>
              )}
            </p>
          )}
          {(recipe.prep_time_minutes > 0 || recipe.cook_time_minutes > 0) && (
            <p className="dialog-note">
              {[
                recipe.prep_time_minutes > 0 &&
                  `Prep ${recipe.prep_time_minutes} min`,
                recipe.cook_time_minutes > 0 &&
                  `Cook ${recipe.cook_time_minutes} min`,
              ]
                .filter(Boolean)
                .join(" · ")}
            </p>
          )}
          {recipe.tags?.length > 0 && (
            <p>
              {recipe.tags.map((tag) => (
                <span className="recipe-card__category" key={tag}>
                  {tag}{" "}
                </span>
              ))}
            </p>
          )}
          {recipe.steps?.length > 0 && (
            <button
              className="button button--green"
              type="button"
              onClick={() => setCookingOpen(true)}
            >
              Start cooking mode
            </button>
          )}
          {recipe.servings > 0 && (
            <div className="servings-control">
              <label htmlFor="recipe-target-servings">Servings</label>
              <input
                id="recipe-target-servings"
                type="number"
                min="1"
                max="1000"
                step="1"
                inputMode="numeric"
                value={targetServings}
                onChange={(event) => setTargetServings(event.target.value)}
              />
              <span>Amounts adjust for the serving count you enter.</span>
            </div>
          )}
          <div className="recipe-columns">
            <div>
              <h3>Ingredients</h3>
              <ul>
                {displayedIngredients.map((item, index) => (
                  <li key={`${item.name}-${index}`}>
                    {[item.quantity, item.name].filter(Boolean).join(" ")}
                    {item.notes && <small> — {item.notes}</small>}
                  </li>
                ))}
              </ul>
            </div>
            <div>
              <h3>Instructions</h3>
              <ol>
                {(recipe.steps || []).map((step, index) => (
                  <li key={index}>
                    {step.text}
                    {stepTiming(step) && <small> ({stepTiming(step)})</small>}
                  </li>
                ))}
              </ol>
            </div>
          </div>
          {!sharedByLink && <div className="recipe-actions">
            {canEdit && localRecipe && (
              <button className="text-link" onClick={() => onEdit(currentRecipe)}>
                Edit recipe
              </button>
            )}
            {canFork && !canDelete && (
              <button
                className="text-link"
                type="button"
                onClick={async () => {
                  try {
                    const response = await fetch(
                      `/api/recipes/${recipe.id}/fork`,
                      { method: "POST" },
                    );
                    if (!response.ok)
                      throw new Error("Could not save a copy of this recipe.");
                    const copied = await readReply(response, recipeSchema, "Could not save a copy of this recipe.");
                    if (onCopied) onCopied(copied);
                    else {
                      onClose();
                      window.location.hash = "my-cookbooks";
                    }
                  } catch (error: unknown) {
                    setDeleteError(
                      errorMessage(
                        error,
                        "Could not save a copy of this recipe.",
                      ),
                    );
                  }
                }}
              >
                Create a copy
              </button>
            )}
            {followedFrom ? (
              <>
                <button
                  className="text-link"
                  type="button"
                  disabled={copying}
                  onClick={async () => {
                    setCopying(true);
                    setDeleteError("");
                    try {
                      await followedFrom.onCopy();
                    } catch (error: unknown) {
                      setDeleteError(errorMessage(error, "Could not save a copy of this recipe."));
                      setCopying(false);
                    }
                  }}
                >
                  {copying ? "Saving…" : "Save a copy to my recipes"}
                </button>
                <a className="text-link" href={followedFrom.url} rel="noreferrer">
                  See it on {followedFrom.host}
                </a>
              </>
            ) : <BookmarkAction
              currentUserID={currentUserID}
              target={bookmarkTarget}
              bookmark={savedBookmark}
              onChange={(nextBookmark, created, removed) => {
                setSavedBookmark(nextBookmark ?? undefined);
                onBookmarkChange?.(nextBookmark, created, removed);
              }}
            />}
            {!followedFrom && <ShareRecipe key={recipe.id} recipeID={recipe.id} title={recipe.title} isOwner={localRecipe && currentRecipe.can_manage_sharing === true} />}
            {presentation === "dialog" && (
              <a
                className="text-link"
                href={`/recipe?id=${encodeURIComponent(recipe.id)}`}
              >
                Open recipe page
              </a>
            )}
          </div>}
          {localRecipe && (canEdit || canDelete || (currentUserID && currentRecipe.owner_id === currentUserID)) && (
            <details className="recipe-manage">
              <summary>Manage recipe</summary>
              {localRecipe &&
                Boolean(currentUserID) &&
                currentRecipe.owner_id === currentUserID && (
                  <button
                    className="text-link"
                    type="button"
                    onClick={() => setPublicationOpen(true)}
                  >
                    Manage publication
                  </button>
                )}
              {canEdit && (
                <button
                  className="text-link"
                  onClick={() => setHistoryOpen((value) => !value)}
                >
                  Version history
                </button>
              )}
              {canDelete && (
                <button
                  className="text-link"
                  type="button"
                  disabled={deleting}
                  onClick={moveToTrash}
                >
                  {deleting ? "Moving…" : "Move to trash"}
                </button>
              )}
              {canDelete && (
                <form
                  className="ownership-transfer"
                  onSubmit={async (event) => {
                    event.preventDefault();
                    setTransferError("");
                    if (
                      !window.confirm(
                        `Transfer ownership of “${recipe.title}” to ${transferEmail}? This cannot be undone from this screen.`,
                      )
                    )
                      return;
                    setTransferring(true);
                    try {
                      const response = await fetch(
                        `/api/recipes/${recipe.id}/transfer`,
                        {
                          method: "POST",
                          headers: { "Content-Type": "application/json" },
                          body: JSON.stringify({ email: transferEmail }),
                        },
                      );
                      if (!response.ok) {
                        if (response.status === 400)
                          throw new Error(
                            "Enter an email for an existing account.",
                          );
                        throw await apiFailure(
                          response,
                          "Could not transfer ownership.",
                        );
                      }
                      onTransfer(recipe.id);
                    } catch (error: unknown) {
                      setTransferError(
                        errorMessage(error, "Could not transfer ownership."),
                      );
                    } finally {
                      setTransferring(false);
                    }
                  }}
                >
                  <label htmlFor="transfer-owner-email">
                    Transfer ownership to an existing account
                  </label>
                  <input
                    id="transfer-owner-email"
                    type="email"
                    autoComplete="off"
                    value={transferEmail}
                    onChange={(event) => setTransferEmail(event.target.value)}
                    required
                  />
                  <button
                    className="text-link"
                    type="submit"
                    disabled={transferring}
                  >
                    {transferring ? "Transferring…" : "Transfer recipe"}
                  </button>
                  {transferError && (
                    <p className="form-message" role="alert">
                      {transferError}
                    </p>
                  )}
                </form>
              )}
            </details>
          )}
          {publicationOpen &&
            localRecipe &&
            Boolean(currentUserID) &&
            currentRecipe.owner_id === currentUserID && (
              <FeatureIsland name="Recipe publication" loading="publication settings">
                <RecipePublicationPanel
                  recipeId={recipe.id}
                  isOwner
                  open
                  onClose={() => setPublicationOpen(false)}
                />
              </FeatureIsland>
            )}
          {deleteError && (
            <p className="form-message" role="alert">
              {deleteError}
            </p>
          )}
          {historyOpen && localRecipe && (
            <RecipeHistory recipe={currentRecipe} onRestored={onRestored} />
          )}
        </div>
        {cookingOpen && (
          <FeatureIsland name="Cooking mode" loading="cooking mode">
            <CookingMode
              recipe={{
                ...recipe,
                servings: Number(targetServings) || recipe.servings,
                ingredients: displayedIngredients,
              }}
              onClose={() => setCookingOpen(false)}
            />
          </FeatureIsland>
        )}
      </section>
  );
  return presentation === "page" ? (
    <div className="recipe-detail-view">{content}</div>
  ) : (
    <div
      className="dialog-backdrop"
      role="presentation"
      onMouseDown={(event) => event.target === event.currentTarget && onClose()}
    >
      {content}
    </div>
  );
}

export default RecipeDialog;
