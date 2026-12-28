import { z } from "zod";
import { Fragment, useEffect, useRef, useState } from "react";
import { adminUserSchema } from "./apiModels.ts";
import type { AdminUser } from "./apiModels.ts";
import type { InstanceAuthorityState } from "./features/auth/useInstanceAuthority";
import { readErrorCode, readReply } from "./shared/reply.ts";

const PAGE_SIZE = 100;

const removalProblems: Record<string, string> = {
  reauthentication_required: "Sign in again before removing someone.",
  cannot_remove_instance_owner: "The instance owner can’t be removed. Transfer ownership first.",
  invalid_recipient: "The person taking over is no longer on this site. Choose someone else.",
  not_found: "This person is no longer on this site.",
};

interface AdminUsersProps {
  currentUser?: Pick<AdminUser, "id"> | null;
  authorityState: InstanceAuthorityState;
  onRetryAuthority: () => void;
  onRoleChanged: () => void;
  onTransferTarget?: (account: AdminUser) => void;
}

export default function AdminUsers({
  currentUser,
  authorityState,
  onRetryAuthority,
  onRoleChanged,
  onTransferTarget,
}: AdminUsersProps) {
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [authorized, setAuthorized] = useState<boolean | null>(null);
  const [hasMore, setHasMore] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [savingID, setSavingID] = useState("");
  const [removing, setRemoving] = useState<{ id: string; giveTo: string } | null>(null);
  const [error, setError] = useState("");
  const [usersForUserID, setUsersForUserID] = useState("");
  const [reloadVersion, setReloadVersion] = useState(0);
  const listRequestID = useRef(0);
  const userID = currentUser?.id ?? "";
  const currentListReady = usersForUserID === userID;
  const visibleUsers = currentListReady ? users : [];
  const canManageRoles = Boolean(
    currentUser &&
      authorityState.status === "ready" &&
      authorityState.userID === currentUser.id &&
      authorityState.authority.can_manage_instance_roles,
  );
  const canTransferOwnership = Boolean(
    currentUser &&
      authorityState.status === "ready" &&
      authorityState.userID === currentUser.id &&
      authorityState.authority.is_instance_owner,
  );

  useEffect(() => {
    const requestID = ++listRequestID.current;
    setUsers([]);
    setUsersForUserID("");
    setAuthorized(null);
    setHasMore(false);
    setLoadingMore(false);
    setError("");
    let active = true;
    fetch(`/api/admin/users?limit=${PAGE_SIZE}&offset=0`)
      .then(async (response) => {
        if (response.status === 401 || response.status === 403) {
          if (active && listRequestID.current === requestID)
            setAuthorized(false);
          return null;
        }
        if (!response.ok) throw new Error("Could not load instance accounts.");
        return readReply(response, z.array(adminUserSchema), "Could not load instance accounts.");
      })
      .then((items) => {
        if (!active || listRequestID.current !== requestID || !items) return;
        setUsers(items);
        setUsersForUserID(userID);
        setHasMore(items.length === PAGE_SIZE);
        setAuthorized(true);
      })
      .catch((loadError: unknown) => {
        if (active && listRequestID.current === requestID)
          setError(
            loadError instanceof Error
              ? loadError.message
              : "Could not load instance accounts.",
          );
      });
    return () => {
      active = false;
      if (listRequestID.current === requestID)
        listRequestID.current += 1;
    };
  }, [reloadVersion, userID]);

  async function loadMore() {
    if (loadingMore || !currentListReady || !userID) return;
    const requestID = listRequestID.current;
    setLoadingMore(true);
    setError("");
    try {
      const response = await fetch(
        `/api/admin/users?limit=${PAGE_SIZE}&offset=${users.length}`,
      );
      if (!response.ok) throw new Error("Could not load more accounts.");
      const items = await readReply(response, z.array(adminUserSchema), "Could not load more accounts.");
      if (listRequestID.current !== requestID) return;
      setUsers((current) => [...current, ...items]);
      setHasMore(items.length === PAGE_SIZE);
    } catch (loadError) {
      if (listRequestID.current === requestID)
        setError(
          loadError instanceof Error
            ? loadError.message
            : "Could not load more accounts.",
        );
    } finally {
      if (listRequestID.current === requestID) setLoadingMore(false);
    }
  }

  async function setRole(account: AdminUser) {
    const isAdmin = !account.is_admin;
    const action = isAdmin
      ? "grant administrator access to"
      : "remove administrator access from";
    if (
      !window.confirm(
        `Are you sure you want to ${action} ${account.display_name} (${account.email})?`,
      )
    )
      return;
    setSavingID(account.id);
    setError("");
    try {
      const response = await fetch(`/api/admin/users/${account.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ is_admin: isAdmin }),
      });
      const errorCode = response.ok ? undefined : await readErrorCode(response);
      if (response.status === 409) {
        if (errorCode === "last_administrator_required")
          throw new Error(
            "At least one administrator must remain assigned. Ask another eligible account to make this change.",
          );
        if (errorCode === "cannot_change_own_role")
          throw new Error("You cannot change your own administrator role.");
        throw new Error(
          "This account role could not be changed because the current instance state conflicts with the request. Refresh the account list and try again.",
        );
      }
      if (!response.ok) {
        throw new Error(
          errorCode === "reauthentication_required"
            ? "Sign in again before changing administrator access."
            : "Could not update this account role.",
        );
      }
      await response.json();
      setReloadVersion((current) => current + 1);
      onRoleChanged();
    } catch (saveError) {
      setError(
        saveError instanceof Error
          ? saveError.message
          : "Could not update this account role.",
      );
    } finally {
      setSavingID("");
    }
  }

  async function removeAccount(account: AdminUser, giveTo: string) {
    setSavingID(account.id);
    setError("");
    try {
      const response = await fetch(
        `/api/admin/users/${encodeURIComponent(account.id)}?give_to=${encodeURIComponent(giveTo)}`,
        { method: "DELETE" },
      );
      if (!response.ok) {
        const code = (await readErrorCode(response)) ?? "";
        throw new Error(removalProblems[code] ?? "Could not remove this person.");
      }
      setRemoving(null);
      setReloadVersion((current) => current + 1);
    } catch (removeError) {
      setError(
        removeError instanceof Error
          ? removeError.message
          : "Could not remove this person.",
      );
    } finally {
      setSavingID("");
    }
  }

  if (
    authorized === false ||
    (!currentListReady && !error) ||
    (authorized === null && !error)
  )
    return null;
  return (
    <section
      className="cookbook-dashboard"
      aria-labelledby="admin-users-heading"
    >
      <div className="section-heading">
        <div>
          <span className="eyebrow">Instance access</span>
          <h2 id="admin-users-heading">Accounts</h2>
        </div>
      </div>
      <p className="admin-settings-note">
        {canManageRoles
          ? "You can change account roles under the current instance policy."
          : authorityState.status === "ready" &&
              authorityState.userID === userID
            ? "This account cannot change roles under the current instance authority."
            : "Role permissions are not confirmed yet; role controls are unavailable while they are checked."}
      </p>
      {authorityState.status === "loading" && (
        <p role="status">Checking role permissions…</p>
      )}
      {authorityState.status === "error" && (
        <div>
          <p className="form-message" role="alert">
            {authorityState.message}
          </p>
          <button
            className="text-link"
            type="button"
            onClick={onRetryAuthority}
          >
            Retry role permissions
          </button>
        </div>
      )}
      {error && (
        <p className="form-message" role="alert">
          {error}
        </p>
      )}
      {visibleUsers.map((account) => (
        <Fragment key={account.id}>
        <div className="passkey-row">
          <span>
            {account.display_name}
            {account.id === currentUser?.id ? " · You" : ""}
            <small>
              {account.email} · {account.is_admin ? "Administrator" : "Member"}{" "}
              · joined {new Date(account.created_at).toLocaleDateString()}
            </small>
          </span>
          <div>
            {account.id === currentUser?.id && canManageRoles ? (
              <>
                <button
                  className="text-link"
                  type="button"
                  disabled
                  aria-label="Your own administrator role cannot be changed"
                  title="The server does not allow changing your own role."
                >
                  Your role
                </button>
                <small>Self role changes are unavailable.</small>
              </>
            ) : account.id !== currentUser?.id && canManageRoles ? (
              <button
                className="text-link"
                type="button"
                disabled={Boolean(savingID)}
                onClick={() => setRole(account)}
              >
                {savingID === account.id
                  ? "Saving…"
                  : account.is_admin
                    ? "Remove administrator"
                    : "Make administrator"}
              </button>
            ) : null}
            {currentUser && account.id !== currentUser.id && canManageRoles && removing?.id !== account.id && (
              <button
                className="text-link"
                type="button"
                disabled={Boolean(savingID)}
                onClick={() => setRemoving({ id: account.id, giveTo: currentUser.id })}
              >
                Remove {account.display_name} from the site
              </button>
            )}
            {account.id !== currentUser?.id &&
              canTransferOwnership &&
              onTransferTarget && (
                <button
                  className="text-link"
                  type="button"
                  onClick={() => onTransferTarget(account)}
                >
                  Transfer ownership to {account.display_name}
                </button>
              )}
          </div>
        </div>
          {removing?.id === account.id && canManageRoles && (
            <form
              className="inline-invite"
              aria-label={`Remove ${account.display_name}`}
              onSubmit={(event) => {
                event.preventDefault();
                void removeAccount(account, removing.giveTo);
              }}
            >
              <p>
                {account.display_name} is signed out and can’t come back
                without a new invitation, unless this site lets anyone sign up.
                Their recipes, cookbooks, menus and courses go to the person you
                choose, private ones included. Public ones stop being public.
                This can’t be undone.
              </p>
              <label htmlFor={`give-to-${account.id}`}>
                Who takes over what they own?
              </label>
              <select
                id={`give-to-${account.id}`}
                value={removing.giveTo}
                onChange={(event) =>
                  setRemoving({ id: account.id, giveTo: event.target.value })
                }
              >
                {visibleUsers
                  .filter((other) => other.id !== account.id)
                  .map((other) => (
                    <option key={other.id} value={other.id}>
                      {other.display_name} ({other.email})
                      {other.id === currentUser?.id ? " · You" : ""}
                    </option>
                  ))}
              </select>
              <button className="button button--green" type="submit" disabled={Boolean(savingID)}>
                {savingID === account.id ? "Removing…" : `Remove ${account.display_name}`}
              </button>
              <button className="text-link" type="button" onClick={() => setRemoving(null)}>
                Cancel
              </button>
            </form>
          )}
        </Fragment>
      ))}
      {currentListReady && hasMore && (
        <button
          className="text-link"
          type="button"
          disabled={loadingMore}
          onClick={loadMore}
        >
          {loadingMore ? "Loading…" : "Load more accounts"}
        </button>
      )}
    </section>
  );
}
