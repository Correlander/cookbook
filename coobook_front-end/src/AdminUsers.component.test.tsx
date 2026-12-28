import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { AdminUser } from "./apiModels";
import AdminUsers from "./AdminUsers.tsx";
import type { InstanceAuthorityState } from "./features/auth/useInstanceAuthority";

const account = {
  id: "member-1",
  email: "member@example.test",
  display_name: "Member",
  is_admin: false,
  created_at: "2026-01-01T00:00:00Z",
};

function response(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), { status });
}

function renderUsers(
  authorityState: InstanceAuthorityState,
  options: {
    currentUserID?: string;
    onRetryAuthority?: () => void;
    onRoleChanged?: () => void;
    onTransferTarget?: (account: AdminUser) => void;
  } = {},
) {
  return render(
    <AdminUsers
      currentUser={{
        id:
          options.currentUserID ??
          (authorityState.status === "idle" ? "owner-1" : authorityState.userID),
      }}
      authorityState={authorityState}
      onRetryAuthority={options.onRetryAuthority ?? vi.fn()}
      onRoleChanged={options.onRoleChanged ?? vi.fn()}
      onTransferTarget={options.onTransferTarget}
    />,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("shows role controls for a non-admin owner when the server grants the capability", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).startsWith("/api/admin/users?") && !init?.method)
        return Promise.resolve(response([account]));
      if (String(input) === "/api/admin/users/member-1")
        return Promise.resolve(response({ ...account, is_admin: true }));
      return Promise.resolve(response({}, 404));
    }),
  );
  const onRoleChanged = vi.fn();
  vi.stubGlobal(
    "confirm",
    vi.fn(() => true),
  );
  renderUsers(
    {
      status: "ready",
      userID: "owner-1",
      authority: {
        is_instance_owner: true,
        is_admin: false,
        owner_claimed: true,
        can_manage_instance_roles: true,
        can_manage_instance_settings: true,
      },
    },
    { onRoleChanged },
  );

  fireEvent.click(
    await screen.findByRole("button", { name: "Make administrator" }),
  );
  await waitFor(() => expect(onRoleChanged).toHaveBeenCalledTimes(1));
});

it.each([
  [
    "last_administrator_required",
    "At least one administrator must remain assigned. Ask another eligible account to make this change.",
  ],
  ["cannot_change_own_role", "You cannot change your own administrator role."],
  [
    "unexpected_conflict",
    "This account role could not be changed because the current instance state conflicts with the request. Refresh the account list and try again.",
  ],
])("explains role update conflict %s accurately", async (errorCode, message) => {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input).startsWith("/api/admin/users?") && !init?.method)
        return Promise.resolve(response([account]));
      return Promise.resolve(response({ error: errorCode }, 409));
    }),
  );
  vi.stubGlobal(
    "confirm",
    vi.fn(() => true),
  );
  renderUsers({
    status: "ready",
    userID: "owner-1",
    authority: {
      is_instance_owner: true,
      is_admin: false,
      owner_claimed: true,
      can_manage_instance_roles: true,
      can_manage_instance_settings: true,
    },
  });

  fireEvent.click(
    await screen.findByRole("button", { name: "Make administrator" }),
  );

  expect((await screen.findByRole("alert")).textContent).toContain(message);
});

it("hides controls for an administrator without owner role-management permission", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(response([account]))),
  );
  renderUsers({
    status: "ready",
    userID: "admin-1",
    authority: {
      is_instance_owner: false,
      is_admin: true,
      owner_claimed: true,
      can_manage_instance_roles: false,
      can_manage_instance_settings: true,
    },
  });

  expect(await screen.findByText("Member")).toBeTruthy();
  expect(
    screen.queryByRole("button", { name: "Make administrator" }),
  ).toBeNull();
  expect(
    screen.getByText(/this account cannot change roles/i),
  ).toBeTruthy();
});

it("offers owner transfer targets from the paginated account list and disables self-role changes", async () => {
  const owner = {
    id: "owner-1",
    email: "owner@example.test",
    display_name: "Owner",
    is_admin: false,
    created_at: "2026-01-01T00:00:00Z",
  };
  const fetchMock = vi.fn(() => Promise.resolve(response([account, owner])));
  vi.stubGlobal("fetch", fetchMock);
  const onTransferTarget = vi.fn();
  renderUsers(
    {
      status: "ready",
      userID: "owner-1",
      authority: {
        is_instance_owner: true,
        is_admin: false,
        owner_claimed: true,
        can_manage_instance_roles: true,
        can_manage_instance_settings: true,
      },
    },
    { onTransferTarget },
  );

  const selfRole = await screen.findByRole("button", {
    name: "Your own administrator role cannot be changed",
  });
  expect(selfRole.hasAttribute("disabled")).toBe(true);
  expect(screen.getByText("Self role changes are unavailable.")).toBeTruthy();
  fireEvent.click(
    screen.getByRole("button", { name: "Transfer ownership to Member" }),
  );
  expect(onTransferTarget).toHaveBeenCalledWith(account);
  expect(fetchMock).toHaveBeenCalledTimes(1);
  expect(fetchMock).toHaveBeenCalledWith("/api/admin/users?limit=100&offset=0");
  expect(
    screen.queryByRole("button", { name: "Transfer ownership to Owner" }),
  ).toBeNull();
});

it("does not offer owner-transfer targets to a non-owner administrator", async () => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(response([account]))));
  renderUsers(
    {
      status: "ready",
      userID: "admin-1",
      authority: {
        is_instance_owner: false,
        is_admin: true,
        owner_claimed: true,
        can_manage_instance_roles: false,
        can_manage_instance_settings: true,
      },
    },
    { onTransferTarget: vi.fn() },
  );

  expect(await screen.findByText("Member")).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Transfer ownership/ })).toBeNull();
});

it("does not use a ready capability state belonging to a different account", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(response([account]))),
  );
  renderUsers({
    status: "ready",
    userID: "previous-owner",
    authority: {
      is_instance_owner: true,
      is_admin: false,
      owner_claimed: true,
      can_manage_instance_roles: true,
      can_manage_instance_settings: true,
    },
  }, { currentUserID: "owner-1" });

  expect(await screen.findByText("Member")).toBeTruthy();
  expect(
    screen.queryByRole("button", { name: "Make administrator" }),
  ).toBeNull();
});

it("clears the previous account list before loading a new user's authorization", async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(response([account]))
    .mockResolvedValueOnce(response({}, 403));
  vi.stubGlobal("fetch", fetchMock);
  const view = renderUsers({
    status: "ready",
    userID: "owner-1",
    authority: {
      is_instance_owner: true,
      is_admin: false,
      owner_claimed: true,
      can_manage_instance_roles: true,
      can_manage_instance_settings: true,
    },
  });

  expect(await screen.findByText(/member@example\.test/)).toBeTruthy();
  view.rerender(
    <AdminUsers
      currentUser={{ id: "regular-user" }}
      authorityState={{
        status: "ready",
        userID: "regular-user",
        authority: {
          is_instance_owner: false,
          is_admin: false,
          owner_claimed: true,
          can_manage_instance_roles: false,
          can_manage_instance_settings: false,
        },
      }}
      onRetryAuthority={vi.fn()}
      onRoleChanged={vi.fn()}
    />,
  );

  expect(screen.queryByText("member@example.test")).toBeNull();
  await waitFor(() =>
    expect(screen.queryByRole("heading", { name: "Accounts" })).toBeNull(),
  );
  expect(fetchMock).toHaveBeenCalledTimes(2);
});

it("never renders prior-account rows during a user switch when the old list has an error", async () => {
  const firstPage = Array.from({ length: 100 }, (_, index) => ({
    ...account,
    id: `member-${index}`,
    email: `member${index}@example.test`,
  }));
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(response(firstPage))
    .mockResolvedValueOnce(response({}, 500))
    .mockResolvedValueOnce(response({}, 403));
  vi.stubGlobal("fetch", fetchMock);
  const view = renderUsers({
    status: "ready",
    userID: "owner-1",
    authority: {
      is_instance_owner: true,
      is_admin: false,
      owner_claimed: true,
      can_manage_instance_roles: true,
      can_manage_instance_settings: true,
    },
  });

  fireEvent.click(
    await screen.findByRole("button", { name: "Load more accounts" }),
  );
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(screen.getByText(/member0@example\.test/)).toBeTruthy();

  view.rerender(
    <AdminUsers
      currentUser={{ id: "regular-user" }}
      authorityState={{
        status: "ready",
        userID: "regular-user",
        authority: {
          is_instance_owner: false,
          is_admin: false,
          owner_claimed: true,
          can_manage_instance_roles: false,
          can_manage_instance_settings: false,
        },
      }}
      onRetryAuthority={vi.fn()}
      onRoleChanged={vi.fn()}
    />,
  );

  expect(screen.queryByText(/member0@example\.test/)).toBeNull();
  await waitFor(() =>
    expect(screen.queryByRole("heading", { name: "Accounts" })).toBeNull(),
  );
  expect(fetchMock).toHaveBeenCalledTimes(3);
});

it("keeps role controls hidden while authority is unresolved or failed and offers retry", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(response([account]))),
  );
  const onRetryAuthority = vi.fn();
  const view = renderUsers(
    { status: "loading", userID: "owner-1" },
    { onRetryAuthority },
  );
  expect(await screen.findByText("Member")).toBeTruthy();
  expect(screen.getByRole("status").textContent).toContain(
    "Checking role permissions",
  );
  expect(
    screen.queryByRole("button", { name: "Make administrator" }),
  ).toBeNull();

  view.rerender(
    <AdminUsers
      currentUser={{ id: "owner-1" }}
      authorityState={{
        status: "error",
        userID: "owner-1",
        message: "Could not load role permissions. Try again.",
      }}
      onRetryAuthority={onRetryAuthority}
      onRoleChanged={vi.fn()}
    />,
  );
  fireEvent.click(
    screen.getByRole("button", { name: "Retry role permissions" }),
  );
  expect(onRetryAuthority).toHaveBeenCalledTimes(1);
  expect(
    screen.queryByRole("button", { name: "Make administrator" }),
  ).toBeNull();
});

it("keeps controls hidden when the admin-user listing denies access", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(response({}, 403))),
  );
  renderUsers({
    status: "ready",
    userID: "member-1",
    authority: {
      is_instance_owner: false,
      is_admin: false,
      owner_claimed: true,
      can_manage_instance_roles: false,
      can_manage_instance_settings: false,
    },
  });
  await waitFor(() =>
    expect(screen.queryByRole("heading", { name: "Accounts" })).toBeNull(),
  );
  expect(
    screen.queryByRole("button", { name: "Make administrator" }),
  ).toBeNull();
});

it("removes a person only after someone is chosen to take over what they own", async () => {
  const admin = { ...account, id: "owner-1", display_name: "Ana", email: "ana@example.test", is_admin: true };
  const cousin = { ...account, id: "cousin-1", display_name: "Cousin", email: "cousin@example.test" };
  let people = [admin, account, cousin];
  const removals: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "DELETE") {
        removals.push(String(input));
        if (removals.length === 1) return Promise.resolve(response({ error: "reauthentication_required" }, 403));
        people = [admin, cousin];
        return Promise.resolve(response({ status: "account_removed" }));
      }
      return Promise.resolve(response(people));
    }),
  );
  renderUsers({
    status: "ready",
    userID: "owner-1",
    authority: {
      is_instance_owner: false,
      is_admin: true,
      owner_claimed: false,
      can_manage_instance_roles: true,
      can_manage_instance_settings: true,
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Remove Member from the site" }));
  expect(screen.queryByRole("button", { name: "Remove Ana from the site" })).toBeNull();
  const takesOver = screen.getByLabelText<HTMLSelectElement>("Who takes over what they own?");
  expect([...takesOver.options].map((option) => option.value)).toEqual(["owner-1", "cousin-1"]);
  expect(removals).toEqual([]);

  fireEvent.change(takesOver, { target: { value: "cousin-1" } });
  fireEvent.click(screen.getByRole("button", { name: "Remove Member" }));
  expect(await screen.findByText("Sign in again before removing someone.")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Remove Member" }));
  await waitFor(() => expect(screen.queryByText(/member@example.test/)).toBeNull());
  expect(removals[1]).toBe("/api/admin/users/member-1?give_to=cousin-1");
});
