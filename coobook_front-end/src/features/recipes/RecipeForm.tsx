import { lazy, useEffect, useRef, useState } from "react";
import FeatureIsland from "../../components/FeatureIsland.tsx";
import type {
  Cookbook,
  CreatorProfile,
  Recipe,
  RecipeCreatePayload,
  RecipeWritePayload,
  AuthenticatedUser,
} from "../../apiModels";
import { errorMessage } from "../../apiModels";
import { createStep, recipeSteps } from "../../steps.ts";
import useModalFocus from "../../useModalFocus.ts";
import Icon from "./RecipeIcon.tsx";
import type { RecipeCreatorAttribution } from "../../apiModels";
import {
  CreatorProfileRequestError,
  getMyCreatorProfile,
  saveSelfCreatorProfile,
} from "../creator/creatorProfileApi.ts";
import PublisherProfileSetupGuidance from "../creator/PublisherProfileSetupGuidance.tsx";
import usePublicAuthConfig from "../auth/usePublicAuthConfig.ts";
import IngredientListEditor from "./IngredientListEditor.tsx";
import RecipeBylineFields from "./RecipeBylineFields.tsx";
import { createIngredientRow, ingredientRowsToPayload } from "./ingredients.ts";

/** One choice in the form; the API stores it as visibility plus publication state. */
type Audience = Recipe["visibility"] | "public_unpublished";

const maxPhotoBytes = 5 * 1024 * 1024;

const photoProblems: Record<string, string> = {
  invalid_image: "This photo is damaged or larger than 5 MiB.",
  unsupported_image_type: "This photo isn’t a JPEG, PNG or WebP.",
  invalid_image_dimensions: "This photo has too many pixels. Try a smaller copy.",
  media_unavailable: "This Cookbook can’t store photos right now.",
};

async function uploadPhoto(
  recipeID: string,
  file: File,
): Promise<{ image: string; version: number }> {
  const formData = new FormData();
  formData.append("image", file);
  const response = await fetch(`/api/recipes/${recipeID}/image`, {
    method: "PUT",
    body: formData,
  });
  if (!response.ok) {
    const failure = (await response.json().catch(() => null)) as {
      error?: string;
    } | null;
    throw new Error(failure?.error);
  }
  return (await response.json()) as { image: string; version: number };
}

const StepListEditor = lazy(() => import("../../StepListEditor.tsx"));

interface RecipeFormProps {
  user: AuthenticatedUser | null;
  recipe: Recipe | null;
  /** The cookbook a new recipe is being added to, ticked to start with. */
  initialCookbookID?: string;
  onClose: () => void;
  onCreated: (recipe: Recipe) => void;
  onUpdated: (recipe: Recipe) => void;
}

function RecipeForm({
  user,
  recipe,
  initialCookbookID,
  onClose,
  onCreated,
  onUpdated,
}: RecipeFormProps) {
  return (
    <RecipeFormInstance
      key={
        recipe
          ? `edit:${user?.id ?? "anonymous"}:${recipe.id}`
          : `create:${user?.id ?? "anonymous"}`
      }
      user={user}
      recipe={recipe}
      initialCookbookID={initialCookbookID}
      onClose={onClose}
      onCreated={onCreated}
      onUpdated={onUpdated}
    />
  );
}

function RecipeFormInstance({
  user,
  recipe: initialRecipe,
  initialCookbookID,
  onClose,
  onCreated,
  onUpdated,
}: RecipeFormProps) {
  const dialogRef = useRef(null);
  const hasUnsavedChanges = useRef(false);
  // Set when the recipe saved but its photo didn't, so trying again edits that
  // recipe instead of adding a second one.
  const [savedRecipe, setSavedRecipe] = useState<Recipe | null>(null);
  const recipe = savedRecipe ?? initialRecipe;
  function finish(saved: Recipe) {
    if (initialRecipe) onUpdated(saved);
    else onCreated(saved);
  }
  function closeForm() {
    if (
      hasUnsavedChanges.current &&
      !window.confirm(savedRecipe
          ? "Close without saving your latest changes?"
          : "Close without saving this recipe? Your changes will be lost.",
      )
    )
      return;
    if (savedRecipe) finish(savedRecipe);
    else onClose();
  }
  useModalFocus(dialogRef, closeForm);
  const [title, setTitle] = useState(recipe?.title || ""),
    [description, setDescription] = useState(recipe?.description || ""),
    [ingredients, setIngredients] = useState(() =>
      recipe?.ingredients?.length
        ? recipe.ingredients.map(createIngredientRow)
        : [createIngredientRow()],
    ),
    [steps, setSteps] = useState<ReturnType<typeof createStep>[]>(() =>
      recipe?.steps?.length
        ? recipe.steps.map(createStep)
        : [createStep()],
    ),
    [servings, setServings] = useState(String(recipe?.servings || "")),
    [prepTime, setPrepTime] = useState(String(recipe?.prep_time_minutes || "")),
    [cookTime, setCookTime] = useState(String(recipe?.cook_time_minutes || "")),
    [tags, setTags] = useState((recipe?.tags || []).join(", ")),
    [audience, setAudience] = useState<Audience>(
      recipe?.visibility || "private",
    ),
    [publicAccessConfirmed, setPublicAccessConfirmed] = useState(false),
    [cookbooks, setCookbooks] = useState<Cookbook[]>([]),
    [cookbookIDs, setCookbookIDs] = useState<string[]>(
      recipe?.cookbook_ids || (initialCookbookID ? [initialCookbookID] : []),
    ),
    [editorsCanEdit, setEditorsCanEdit] = useState(
      recipe?.edit_policy === "cookbook_editors",
    ),
    [imageFile, setImageFile] = useState<File | null>(null),
    [photoTooLarge, setPhotoTooLarge] = useState(false),
    [error, setError] = useState(""),
    [publisherProfileRequired, setPublisherProfileRequired] = useState(false),
    [saving, setSaving] = useState(false);
  const [creatorSupport, setCreatorSupport] = useState<"checking" | "ready" | "unsupported" | "error">(recipe ? "ready" : "checking");
  const [creatorChoice, setCreatorChoice] = useState<RecipeCreatorAttribution["kind"]>("local_profile");
  const [creatorProfile, setCreatorProfile] = useState<CreatorProfile | null>(null);
  const [ownName, setOwnName] = useState(user?.display_name ?? "");
  const [creatorName, setCreatorName] = useState("");
  const [legacyCreationConfirmed, setLegacyCreationConfirmed] = useState(false);
  const { state: publicConfigState } = usePublicAuthConfig();
  const instanceIsPrivate =
    publicConfigState.status === "ready" &&
    !publicConfigState.config.public_instance;
  const visibility: Recipe["visibility"] =
    audience === "public_unpublished" ? "public" : audience;
  const operationGeneration = useRef(0);
  const supportCheckGeneration = useRef(0);
  const sharingCapabilityKnown =
    !recipe || "can_manage_sharing" in recipe;
  const canManageCookbookSharing =
    !recipe ||
    recipe.can_manage_sharing === true ||
    (!sharingCapabilityKnown && recipe.owner_id === user?.id);
  const legacySharingSafetyBlocked =
    Boolean(recipe && !sharingCapabilityKnown && !canManageCookbookSharing);
  // A recipe already in a cookbook stays listed there, so its owner can always
  // take it out again.
  const availableCookbooks = cookbooks.filter(
    (book) =>
      book.can_add_recipes || recipe?.cookbook_ids?.includes(book.id),
  );
  useEffect(
    () => () => {
      operationGeneration.current += 1;
      supportCheckGeneration.current += 1;
    },
    [],
  );
  useEffect(() => {
    if (!canManageCookbookSharing) return;
    fetch("/api/cookbooks")
      .then((response) => (response.ok ? response.json() : []))
      .then(setCookbooks)
      .catch(() => setCookbooks([]));
  }, [canManageCookbookSharing]);
  useEffect(() => {
    if (recipe) return;
    let active = true;
    const generation = ++supportCheckGeneration.current;
    setCreatorSupport("checking");
    void getMyCreatorProfile().then(({ profile }) => {
      if (!active || generation !== supportCheckGeneration.current) return;
      setCreatorProfile(profile);
      setCreatorSupport("ready");
    }).catch((cause: unknown) => {
      if (!active || generation !== supportCheckGeneration.current) return;
      if (cause instanceof CreatorProfileRequestError && cause.status === 404) setCreatorSupport("unsupported");
      else setCreatorSupport("error");
    });
    return () => {
      active = false;
      if (generation === supportCheckGeneration.current)
        supportCheckGeneration.current += 1;
    };
  }, [recipe, user?.id]);

  async function retryCreatorSupport() {
    const generation = ++supportCheckGeneration.current;
    setCreatorSupport("checking");
    try {
      const { profile } = await getMyCreatorProfile();
      if (generation !== supportCheckGeneration.current) return;
      setCreatorProfile(profile);
      setCreatorSupport("ready");
    } catch (cause) {
      if (generation !== supportCheckGeneration.current) return;
      setCreatorSupport(cause instanceof CreatorProfileRequestError && cause.status === 404 ? "unsupported" : "error");
    }
  }
  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError("");
    setPublisherProfileRequired(false);
    if (legacySharingSafetyBlocked) {
      setError(
        "This server does not confirm safe cookbook sharing permissions. Update it before editing this recipe.",
      );
      return;
    }
    if (!recipe && creatorSupport === "checking") {
      setError("Checking whether this server supports typed recipe credit. Please wait or retry.");
      return;
    }
    if (!recipe && creatorSupport === "error") {
      setError("Could not check creator-profile support. Retry the check before saving.");
      return;
    }
    if (!recipe && creatorSupport === "unsupported" && !legacyCreationConfirmed) {
      setError("Confirm that you understand the legacy byline disclosure before saving.");
      return;
    }
    const trimmedCreatorName = creatorName.trim();
    if (!recipe && creatorChoice === "name_claim" && (Array.from(trimmedCreatorName).length < 1 || Array.from(trimmedCreatorName).length > 80 || new TextEncoder().encode(trimmedCreatorName).length > 320)) {
      setError("Enter their name, up to 80 characters.");
      return;
    }
    const confirmsPublicAccess =
      (!recipe && visibility === "public") ||
      Boolean(
        recipe && recipe.visibility !== "public" && visibility === "public",
      );
    if (confirmsPublicAccess && !publicAccessConfirmed) {
      setError("Tick the box to confirm that anyone can read this recipe.");
      return;
    }
    const ingredientPayload = ingredientRowsToPayload(ingredients);
    if (!ingredientPayload.length) {
      setError("Add at least one ingredient.");
      return;
    }
    setSaving(true);
    const generation = operationGeneration.current;
    try {
      const nameToShare = ownName.trim();
      if (
        !recipe &&
        creatorSupport === "ready" &&
        creatorChoice === "local_profile" &&
        !creatorProfile?.public_name &&
        nameToShare
      ) {
        const { profile } = await saveSelfCreatorProfile({
          public_name: nameToShare,
          bio: creatorProfile?.bio ?? "",
          visibility: "instance",
        }).catch(() => {
          throw new Error("Could not save your name, so the recipe wasn’t saved. Try again.");
        });
        if (generation !== operationGeneration.current) return;
        setCreatorProfile(profile);
      }
      const payload: Omit<RecipeWritePayload, "cookbook_ids"> &
        Partial<Pick<RecipeWritePayload, "cookbook_ids">> = {
        title,
        description,
        servings: Number(servings) || 0,
        prep_time_minutes: Number(prepTime) || 0,
        cook_time_minutes: Number(cookTime) || 0,
        tags: tags
          .split(",")
          .map((tag) => tag.trim())
          .filter(Boolean),
        visibility,
        edit_policy: editorsCanEdit ? "cookbook_editors" : "owner_only",
        ...(canManageCookbookSharing ? { cookbook_ids: cookbookIDs } : {}),
        ingredients: ingredientPayload,
        steps: recipeSteps(steps),
        ...(confirmsPublicAccess && publicAccessConfirmed
          ? { confirm_public_access: true }
          : {}),
      };
      let requestPayload: RecipeWritePayload | RecipeCreatePayload = payload;
      if (recipe) payload.version = recipe.version;
      else {
        requestPayload = {
          ...payload,
          initial_publication: {
            publication_state: audience === "public" ? "published" : "unpublished",
            federation_mode: "off",
            index_eligible: false,
          },
          ...(creatorSupport === "ready"
            ? { creator_attribution: creatorChoice === "name_claim" ? { kind: "name_claim", name: trimmedCreatorName } : { kind: creatorChoice } }
            : {}),
        };
      }
      const response = await fetch(
        recipe ? `/api/recipes/${recipe.id}` : "/api/recipes",
        {
          method: recipe ? "PUT" : "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(requestPayload),
        },
      );
      if (generation !== operationGeneration.current) return;
      if (!response.ok) {
        const failure: unknown = await response.json().catch(() => null);
        if (generation !== operationGeneration.current) return;
        const failureCode =
          failure && typeof failure === "object" && "error" in failure &&
          typeof failure.error === "string" ? failure.error : "";
        if (response.status === 409 && failureCode === "publisher_profile_required") {
          setPublisherProfileRequired(true);
          return;
        }
        if (failureCode === "version_conflict")
          throw new Error(
            "This recipe changed elsewhere. Reload it before saving.",
          );
        if (failureCode === "publication_confirmation_required")
          throw new Error(
            "Confirm that anyone can read this recipe on a public instance before saving.",
          );
        if (failureCode === "publication_unavailable")
          throw new Error(
            "Publishing requires public visibility and an instance that allows public browsing.",
          );
        if (failureCode === "instance_private")
          throw new Error(
            "Public visibility is disabled for this instance. Ask an administrator to enable public browsing.",
          );
        if (failureCode === "visibility_owner_only")
          throw new Error("Only the recipe owner can change its visibility.");
        throw new Error(
          "Could not save this recipe. Check the details and try again.",
        );
      }
      let saved = (await response.json()) as Recipe;
      if (generation !== operationGeneration.current) return;
      if (imageFile) {
        const uploadedTo = saved;
        const imageResult = await uploadPhoto(saved.id, imageFile).catch(
          (cause: unknown) => {
            if (generation === operationGeneration.current) {
              setSavedRecipe(uploadedTo);
              setAudience(uploadedTo.visibility);
              setPublicAccessConfirmed(false);
              hasUnsavedChanges.current = false;
            }
            const problem = photoProblems[errorMessage(cause, "")];
            throw new Error(
              `Your recipe is saved, but the photo couldn’t be added. ${problem ? `${problem} ` : ""}Try again, choose another photo, or close this form to keep the recipe as it is.`,
            );
          },
        );
        if (generation !== operationGeneration.current) return;
        saved = {
          ...saved,
          image: imageResult.image,
          version: imageResult.version,
        };
      }
      if (generation !== operationGeneration.current) return;
      finish(saved);
    } catch (err: unknown) {
      if (generation === operationGeneration.current)
        setError(errorMessage(err, "Could not save this recipe."));
    } finally {
      if (generation === operationGeneration.current) setSaving(false);
    }
  }
  return (
    <div
      className="dialog-backdrop"
      role="presentation"
      onMouseDown={(event) => event.target === event.currentTarget && closeForm()}
    >
      <section
        className="signin-dialog recipe-form"
        role="dialog"
        aria-modal="true"
        aria-labelledby="recipe-form-title"
        ref={dialogRef}
        tabIndex={-1}
      >
        <button
          className="icon-button dialog-close"
          aria-label="Close"
          onClick={closeForm}
        >
          <Icon name="close" />
        </button>
        <span className="eyebrow">Your kitchen</span>
        <h2 id="recipe-form-title">
          {recipe ? "Edit recipe" : "Add a recipe"}
        </h2>
        <form onSubmit={submit} onChange={() => { hasUnsavedChanges.current = true; }}>
          <label htmlFor="recipe-title">Title</label>
          <input
            id="recipe-title"
            value={title}
            onChange={(event) => setTitle(event.target.value)}
            maxLength={200}
            required
          />
          <label htmlFor="recipe-description">Description</label>
          <textarea
            id="recipe-description"
            value={description}
            onChange={(event) => setDescription(event.target.value)}
            maxLength={5000}
          />
          <IngredientListEditor rows={ingredients} onChange={(rows) => { hasUnsavedChanges.current = true; setIngredients(rows); }} />
          <FeatureIsland name="Recipe steps" loading="recipe step editor">
            <StepListEditor steps={steps} onChange={setSteps} />
          </FeatureIsland>
          <div className="recipe-form__numbers">
            <div>
              <label htmlFor="recipe-servings">Servings</label>
              <input
                id="recipe-servings"
                type="number"
                min="0"
                max="1000"
                value={servings}
                onChange={(event) => setServings(event.target.value)}
              />
            </div>
            <div>
              <label htmlFor="recipe-prep-time">Prep (minutes)</label>
              <input
                id="recipe-prep-time"
                type="number"
                min="0"
                max="1440"
                value={prepTime}
                onChange={(event) => setPrepTime(event.target.value)}
              />
            </div>
            <div>
              <label htmlFor="recipe-cook-time">Cook (minutes)</label>
              <input
                id="recipe-cook-time"
                type="number"
                min="0"
                max="1440"
                value={cookTime}
                onChange={(event) => setCookTime(event.target.value)}
              />
            </div>
          </div>
          {canManageCookbookSharing ? (
            <>
              <label htmlFor="recipe-image">
                Photo (optional)
              </label>
              <input
                id="recipe-image"
                type="file"
                accept="image/jpeg,image/png,image/webp"
                onChange={(event) => {
                  const file = event.target.files?.[0] ?? null;
                  const tooLarge = Boolean(file && file.size > maxPhotoBytes);
                  setPhotoTooLarge(tooLarge);
                  setImageFile(tooLarge ? null : file);
                  if (tooLarge) event.target.value = "";
                }}
              />
              {photoTooLarge ? (
                <p className="form-message" role="alert">
                  That photo is larger than 5 MiB. Choose a smaller one.
                </p>
              ) : (
                <p className="field-hint">JPEG, PNG or WebP, up to 5 MiB.</p>
              )}
            </>
          ) : (
            <p className="dialog-note">
              Only the recipe owner can change the photo.
            </p>
          )}
          {recipe?.image && (
            <img
              className="recipe-dialog__image"
              src={recipe.image}
              alt="Current recipe"
            />
          )}
          <label htmlFor="recipe-tags">Tags (comma separated)</label>
          <input
            id="recipe-tags"
            value={tags}
            onChange={(event) => setTags(event.target.value)}
            placeholder="weeknight, vegetarian"
          />
          {!recipe && (
            <fieldset className="form-choice-group">
              {creatorSupport === "checking" && <p role="status">Checking creator-credit support…</p>}
              {creatorSupport === "error" && <div role="alert"><p>Could not check creator-credit support. No recipe has been sent.</p><button type="button" onClick={() => void retryCreatorSupport()}>Retry support check</button></div>}
              {creatorSupport === "unsupported" && <>
                <legend>Creator credit unavailable</legend>
                <p>This server does not support typed creator credit. Older servers may use your account display name as an unverified recipe byline; that byline follows this recipe’s visibility.</p>
                <label><input type="checkbox" checked={legacyCreationConfirmed} onChange={(event) => setLegacyCreationConfirmed(event.target.checked)} /> I understand the legacy byline disclosure and want to continue</label>
              </>}
              {creatorSupport === "ready" && <RecipeBylineFields
                profile={creatorProfile}
                choice={creatorChoice}
                ownName={ownName}
                otherName={creatorName}
                onChoiceChange={(choice) => { setCreatorChoice(choice); setError(""); }}
                onOwnNameChange={setOwnName}
                onOtherNameChange={setCreatorName}
              />}
            </fieldset>
          )}
          {visibility === "public" && (!recipe || recipe.visibility !== "public") && (
            <div className="form-choice-group">
              <label>
                <input
                  type="checkbox"
                  checked={publicAccessConfirmed}
                  onChange={(event) => setPublicAccessConfirmed(event.target.checked)}
                />
                I understand anyone can read this recipe{audience === "public_unpublished" ? " once I publish it" : ""}.
              </label>
              {recipe && (
                <p className="dialog-note">
                  If follower distribution is enabled, making this recipe public can resume delivery.
                </p>
              )}
            </div>
          )}
          {canManageCookbookSharing && (
            <fieldset className="form-choice-group">
              <legend>Add to cookbooks</legend>
              {availableCookbooks.map((book) => (
                <label className="checkbox-row" key={book.id}>
                  <input
                    type="checkbox"
                    checked={cookbookIDs.includes(book.id)}
                    onChange={(event) => {
                      const { checked } = event.target;
                      setCookbookIDs((current) =>
                        checked
                          ? [...current, book.id]
                          : current.filter((id) => id !== book.id),
                      );
                    }}
                  />
                  {book.title}
                </label>
              ))}
              <label className="checkbox-row form-choice-group__extra">
                <input
                  type="checkbox"
                  checked={editorsCanEdit}
                  onChange={(event) => setEditorsCanEdit(event.target.checked)}
                />
                Editors of these cookbooks can edit this recipe.
              </label>
            </fieldset>
          )}
          {recipe && recipe.owner_id !== user?.id ? (
            <p className="dialog-note">
              Only the recipe owner can change who sees it.
            </p>
          ) : instanceIsPrivate && audience === "private" ? (
            <p className="field-hint">
              Only you and people in the cookbooks you add it to can see this
              recipe.
            </p>
          ) : (
            <>
              <label htmlFor="recipe-visibility">Who can see it?</label>
              <select
                id="recipe-visibility"
                value={audience}
                onChange={(event) => {
                  setAudience(event.target.value as Audience);
                  setPublicAccessConfirmed(false);
                }}
              >
                <option value="private">Only me and people in its cookbooks</option>
                <option value="unlisted">Unlisted</option>
                {!recipe && (
                  <option value="public_unpublished">Public, but hidden until I publish it</option>
                )}
                <option value="public">{recipe ? "Public" : "Anyone who visits this Cookbook"}</option>
              </select>
              {audience === "unlisted" && (
                <p className="field-hint">
                  Unlisted recipes open only for you and people in its
                  cookbooks. A link alone doesn’t open them.
                </p>
              )}
            </>
          )}
          {legacySharingSafetyBlocked && (
            <p className="dialog-note" role="status">
              This server does not confirm safe cookbook sharing permissions.
              Update it before editing this recipe so existing cookbook links
              stay intact.
            </p>
          )}
          <button
            className="button button--green"
            type="submit"
            disabled={saving || legacySharingSafetyBlocked}
          >
            {saving
              ? "Saving…"
              : recipe
                ? "Save changes"
                : "Save recipe"}
          </button>
        </form>
        {publisherProfileRequired ? (
          <p className="form-message" role="alert">
            <PublisherProfileSetupGuidance />
          </p>
        ) : error && (
          <p className="form-message" role="alert">
            {error}
          </p>
        )}
      </section>
    </div>
  );
}

export default RecipeForm;
