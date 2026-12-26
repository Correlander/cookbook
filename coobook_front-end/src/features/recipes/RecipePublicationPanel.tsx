import { useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import type { PublicationState, RecipePublicationView } from "../../apiModels";
import {
  fetchRecipePublication,
  isPublisherProfileRequiredError,
  RecipePublicationApiError,
  updateRecipePublication,
} from "./recipePublicationApi";
import PublisherProfileSetupGuidance from "../creator/PublisherProfileSetupGuidance.tsx";

interface RecipePublicationPanelProps {
  recipeId: string;
  isOwner: boolean;
  open: boolean;
  onClose: () => void;
}

function allowedPublicationStates(
  current: PublicationState,
): PublicationState[] {
  if (current === "unpublished") return ["unpublished", "published"];
  if (current === "published") return ["published", "withdrawn"];
  return ["withdrawn", "published"];
}

function publicationStateLabel(state: PublicationState): string {
  switch (state) {
    case "published":
      return "Published for public browsing";
    case "withdrawn":
      return "Withdrawn";
    case "unpublished":
      return "Not published";
  }
}

function formatDate(value: string | null): string {
  if (!value) return "Not published yet";
  const date = new Date(value);
  return Number.isNaN(date.valueOf()) ? value : date.toLocaleString();
}

function saveErrorMessage(error: unknown): string {
  if (!(error instanceof RecipePublicationApiError)) {
    return "Could not save these settings. Your changes were not committed.";
  }

  if (error.status === 409 && error.code === "publication_unavailable") {
    return "Publishing requires a public recipe on an instance that allows public browsing.";
  }
  if (error.status === 403 && error.code === "instance_private") {
    return "This instance does not currently allow public recipes.";
  }
  if (error.status === 503 || error.code === "storage_error") {
    return "The change could not be committed. Your selected settings are still here; try again later.";
  }
  return "Could not save these settings. Your changes were not committed.";
}

export default function RecipePublicationPanel({
  recipeId,
  isOwner,
  open,
  onClose,
}: RecipePublicationPanelProps) {
  const id = useId();
  const scopeKey =
    open && isOwner ? recipeId : null;
  const headingRef = useRef<HTMLHeadingElement>(null);
  const staleMessageRef = useRef<HTMLDivElement>(null);
  const activeController = useRef<AbortController | null>(null);
  const activeScopeKey = useRef<string | null>(scopeKey);
  const [view, setView] = useState<RecipePublicationView | null>(null);
  const [etag, setEtag] = useState<string | null>(null);
  const [publicationState, setPublicationState] =
    useState<PublicationState>("unpublished");
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState("");
  const [errorMessage, setErrorMessage] = useState("");
  const [publisherProfileRequired, setPublisherProfileRequired] = useState(false);
  const [withdrawConfirmed, setWithdrawConfirmed] = useState(false);
  const [freshReviewRequired, setFreshReviewRequired] = useState(false);
  const [freshReviewConfirmed, setFreshReviewConfirmed] = useState(false);

  useLayoutEffect(() => {
    activeController.current?.abort();
    activeController.current = null;
    activeScopeKey.current = scopeKey;
    setView(null);
    setEtag(null);
    setPublicationState("unpublished");
    setLoading(false);
    setSaving(false);
    setStatus("");
    setErrorMessage("");
    setPublisherProfileRequired(false);
    setWithdrawConfirmed(false);
    setFreshReviewRequired(false);
    setFreshReviewConfirmed(false);

    return () => {
      if (activeScopeKey.current === scopeKey) {
        activeScopeKey.current = null;
        activeController.current?.abort();
        activeController.current = null;
      }
    };
  }, [scopeKey]);

  useEffect(() => {
    if (!open || !isOwner) return;

    const requestScopeKey = scopeKey;
    const controller = new AbortController();
    activeController.current = controller;
    setLoading(true);
    setErrorMessage("");
    setPublisherProfileRequired(false);
    setStatus("Loading publication settings…");
    void fetchRecipePublication(recipeId, controller.signal)
      .then((snapshot) => {
        if (
          controller.signal.aborted ||
          activeScopeKey.current !== requestScopeKey
        ) {
          return;
        }
        setView(snapshot.view);
        setEtag(snapshot.etag);
        setPublicationState(snapshot.view.publication_state);
        setWithdrawConfirmed(false);
        setFreshReviewRequired(false);
        setFreshReviewConfirmed(false);
        setStatus("Publication settings loaded.");
      })
      .catch((error: unknown) => {
        if (
          controller.signal.aborted ||
          activeScopeKey.current !== requestScopeKey ||
          (error instanceof DOMException && error.name === "AbortError")
        ) {
          return;
        }
        setErrorMessage("Could not load publication settings. Try again.");
        setStatus("");
      })
      .finally(() => {
        if (
          !controller.signal.aborted &&
          activeScopeKey.current === requestScopeKey
        ) {
          setLoading(false);
        }
      });

    return () => {
      controller.abort();
      activeController.current?.abort();
      activeController.current = null;
    };
  }, [isOwner, open, recipeId, scopeKey]);

  useEffect(() => {
    if (freshReviewRequired) staleMessageRef.current?.focus();
  }, [freshReviewRequired]);

  const changed = Boolean(
    view &&
      publicationState !== view.publication_state,
  );
  const withdrawing =
    view?.publication_state === "published" &&
    publicationState === "withdrawn";
  const canPublish =
    view?.visibility === "public" && view.public_instance;
  const saveBlocked =
    !scopeKey ||
    activeScopeKey.current !== scopeKey ||
    !changed ||
    saving ||
    loading ||
    !etag ||
    (publicationState === "published" && view?.publication_state !== "published" && !canPublish) ||
    (withdrawing && !withdrawConfirmed) ||
    (freshReviewRequired && !freshReviewConfirmed);

  function clearConfirmations() {
    setWithdrawConfirmed(false);
    setFreshReviewConfirmed(false);
  }

  function requestIsCurrent(signal: AbortSignal, requestScopeKey: string | null) {
    return (
      !signal.aborted &&
      requestScopeKey !== null &&
      activeScopeKey.current === requestScopeKey
    );
  }

  async function loadAfterConflict(
    signal: AbortSignal,
    requestScopeKey: string | null,
  ) {
    setLoading(true);
    setErrorMessage("");
    setStatus("Refreshing current publication settings…");
    try {
      const snapshot = await fetchRecipePublication(recipeId, signal);
      if (!requestIsCurrent(signal, requestScopeKey)) return;
      setView(snapshot.view);
      setEtag(snapshot.etag);
      setFreshReviewRequired(true);
      setFreshReviewConfirmed(false);
      setStatus("Current settings refreshed. Review and confirm your selected changes before saving again.");
    } catch (error) {
      if (
        error instanceof DOMException && error.name === "AbortError"
      ) return;
      if (requestIsCurrent(signal, requestScopeKey)) {
        setEtag(null);
        setFreshReviewRequired(true);
        setFreshReviewConfirmed(false);
        setErrorMessage("The settings changed elsewhere, but current values could not be loaded. Reload before trying again.");
        setStatus("");
      }
    } finally {
      if (requestIsCurrent(signal, requestScopeKey)) setLoading(false);
    }
  }

  async function reloadInitialSettings() {
    const requestScopeKey = scopeKey;
    if (requestScopeKey === null) return;
    const controller = new AbortController();
    activeController.current?.abort();
    activeController.current = controller;
    setLoading(true);
    setErrorMessage("");
    setStatus("Loading publication settings…");
    try {
      const snapshot = await fetchRecipePublication(recipeId, controller.signal);
      if (!requestIsCurrent(controller.signal, requestScopeKey)) return;
      setView(snapshot.view);
      setEtag(snapshot.etag);
      setPublicationState(snapshot.view.publication_state);
      setFreshReviewRequired(false);
      setFreshReviewConfirmed(false);
      setWithdrawConfirmed(false);
      setStatus("Publication settings loaded.");
    } catch (error) {
      if (
        error instanceof DOMException && error.name === "AbortError"
      ) return;
      if (requestIsCurrent(controller.signal, requestScopeKey)) {
        setErrorMessage("Could not load publication settings. Try again.");
        setStatus("");
      }
    } finally {
      if (requestIsCurrent(controller.signal, requestScopeKey)) setLoading(false);
    }
  }

  async function retryStaleRefresh() {
    const requestScopeKey = scopeKey;
    if (requestScopeKey === null) return;
    const controller = new AbortController();
    activeController.current?.abort();
    activeController.current = controller;
    await loadAfterConflict(controller.signal, requestScopeKey);
  }

  async function saveChanges() {
    const requestScopeKey = scopeKey;
    if (requestScopeKey === null || saveBlocked || !etag) return;

    const controller = new AbortController();
    activeController.current?.abort();
    activeController.current = controller;
    setSaving(true);
    setErrorMessage("");
    setPublisherProfileRequired(false);
    setStatus("Saving publication settings…");
    try {
      const snapshot = await updateRecipePublication(
        recipeId,
        { publication_state: publicationState },
        etag,
        controller.signal,
      );
      if (!requestIsCurrent(controller.signal, requestScopeKey)) return;
      setView(snapshot.view);
      setEtag(snapshot.etag);
      setPublicationState(snapshot.view.publication_state);
      setFreshReviewRequired(false);
      setFreshReviewConfirmed(false);
      setWithdrawConfirmed(false);
      setStatus("Publication settings saved.");
      headingRef.current?.focus();
    } catch (error) {
      if (!requestIsCurrent(controller.signal, requestScopeKey)) return;
      if (error instanceof RecipePublicationApiError && error.status === 412) {
        setStatus("Refreshing current publication settings…");
        setFreshReviewConfirmed(false);
        await loadAfterConflict(controller.signal, requestScopeKey);
      } else {
        if (isPublisherProfileRequiredError(error)) {
          setPublisherProfileRequired(true);
          setErrorMessage("");
          setStatus("");
          return;
        }
        setErrorMessage(saveErrorMessage(error));
        setStatus("");
      }
    } finally {
      if (requestIsCurrent(controller.signal, requestScopeKey)) setSaving(false);
    }
  }

  function handleClose() {
    activeController.current?.abort();
    activeController.current = null;
    activeScopeKey.current = null;
    onClose();
  }

  if (!open || !isOwner) return null;

  const publicationId = `${id}-publication-state`;
  const withdrawAckId = `${id}-withdraw-ack`;
  const freshAckId = `${id}-fresh-ack`;

  return (
    <section aria-labelledby={`${id}-heading`} className="recipe-publication-panel">
      <div className="section-heading">
        <h2 id={`${id}-heading`} ref={headingRef} tabIndex={-1}>
          Publication settings
        </h2>
        <button className="text-link" type="button" onClick={handleClose}>
          Close
        </button>
      </div>

      <p className="sr-only" aria-live="polite" aria-atomic="true" role="status">
        {status}
      </p>
      {publisherProfileRequired ? (
        <p className="form-message" role="alert">
          <PublisherProfileSetupGuidance />
        </p>
      ) : errorMessage && !(freshReviewRequired && !etag) && (
        <p className="form-message" role="alert">
          {errorMessage}
        </p>
      )}
      {freshReviewRequired && view && etag && (
        <div
          className="form-message"
          ref={staleMessageRef}
          role="alert"
          tabIndex={-1}
        >
          Settings changed elsewhere. Current values are refreshed; review your
          selected changes and confirm them before saving again.
          <label htmlFor={freshAckId}>
            <input
              id={freshAckId}
              type="checkbox"
              checked={freshReviewConfirmed}
              onChange={(event) => setFreshReviewConfirmed(event.target.checked)}
            />{" "}
            I reviewed the current settings and still want to apply my selections.
          </label>
        </div>
      )}
      {freshReviewRequired && view && !etag && (
        <div
          className="form-message"
          ref={staleMessageRef}
          role="alert"
          tabIndex={-1}
        >
          Settings changed elsewhere. The current values have not loaded yet;
          reload before trying again.
        </div>
      )}

      {loading && !view ? <p aria-hidden="true">Loading publication settings…</p> : null}
      {errorMessage && (!view || !etag) && (
        <button
          className="button button--green"
          type="button"
          onClick={() =>
            void (freshReviewRequired
              ? retryStaleRefresh()
              : reloadInitialSettings())
          }
        >
          {freshReviewRequired ? "Reload current settings" : "Reload settings"}
        </button>
      )}

      {view && (
        <>
          <dl>
            <div>
              <dt>Current status</dt>
              <dd>{publicationStateLabel(view.publication_state)}</dd>
            </div>
            <div>
              <dt>Visibility</dt>
              <dd>{view.visibility}</dd>
            </div>
            <div>
              <dt>Published</dt>
              <dd>{formatDate(view.published_at)}</dd>
            </div>
            <div>
              <dt>Public browsing on this instance</dt>
              <dd>{view.public_instance ? "Available" : "Unavailable"}</dd>
            </div>
          </dl>

          <fieldset disabled={saving || loading}>
            <legend>Local publication</legend>
            <label htmlFor={publicationId}>Public browsing status</label>
            <select
              id={publicationId}
              value={publicationState}
              onChange={(event) => {
                const nextState = event.target.value as PublicationState;
                setPublicationState(nextState);
                clearConfirmations();
              }}
            >
              {allowedPublicationStates(view.publication_state).map((state) => (
                <option
                  key={state}
                  value={state}
                  disabled={
                    state === "published" &&
                    view.publication_state !== "published" &&
                    !canPublish
                  }
                >
                  {publicationStateLabel(state)}
                </option>
              ))}
            </select>
            {!canPublish && view.publication_state !== "published" && (
              <p className="dialog-note">
                Publishing is unavailable until this recipe is public and this
                instance allows public browsing.
              </p>
            )}
            {withdrawing && (
              <label htmlFor={withdrawAckId}>
                <input
                  id={withdrawAckId}
                  type="checkbox"
                  checked={withdrawConfirmed}
                  onChange={(event) => setWithdrawConfirmed(event.target.checked)}
                />{" "}
                I understand withdrawing hides this recipe from public pages and from
                sites that follow it, but cannot remove copies people already saved.
              </label>
            )}
          </fieldset>

          <div className="section-heading">
            <button
              className="button button--green"
              type="button"
              onClick={() => void saveChanges()}
              disabled={saveBlocked}
            >
              {saving ? "Saving…" : "Save publication settings"}
            </button>
            <button className="text-link" type="button" onClick={handleClose}>
              Cancel
            </button>
          </div>
        </>
      )}
    </section>
  );
}
