import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import RecipeForm from "./RecipeForm.tsx";
import type { Recipe } from "../../apiModels";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
const user = {
  id: "u1",
  email: "cook@example.test",
  display_name: "Cook",
  is_admin: false,
};
const profile = {
  id: "p1",
  public_name: "",
  bio: "",
  visibility: "private",
  created_at: "",
  updated_at: "",
};
const recipe: Recipe = {
  id: "r1",
  owner_id: "u1",
  creator_name: "Legacy author",
  title: "Soup",
  description: "",
  ingredients: [{ name: "Tomato", quantity: "1", notes: "" }],
  steps: [{ text: "Cook." }],
  servings: 1,
  prep_time_minutes: 1,
  cook_time_minutes: 1,
  tags: [],
  visibility: "private",
  can_edit: true,
  can_delete: false,
  version: 1,
  cookbook_ids: [],
  created_at: "",
  updated_at: "",
};
const response = (value: unknown, status = 200) =>
  new Response(JSON.stringify(value), { status });

function mount(
  fetchMock: ReturnType<typeof vi.fn>,
  existing: Recipe | null = null,
  actor = user,
) {
  vi.stubGlobal("fetch", fetchMock);
  return render(
    <RecipeForm
      user={actor}
      recipe={existing}
      onClose={vi.fn()}
      onCreated={vi.fn()}
      onUpdated={vi.fn()}
    />,
  );
}

async function completeRequiredFields() {
  fireEvent.change(screen.getByLabelText("Title"), {
    target: { value: "Soup" },
  });
  fireEvent.change(
    screen.getByLabelText("Ingredient 1"),
    { target: { value: "Tomato" } },
  );
  fireEvent.change(await screen.findByLabelText("Step 1"), {
    target: { value: "Cook." },
  });
}

for (const [choice, expected] of [
  ["local_profile", { kind: "local_profile" }],
  ["name_claim", { kind: "name_claim", name: "Aunt May" }],
  ["unknown", { kind: "unknown" }],
] as const) {
  it(`sends the ${choice} create attribution`, async () => {
    let payload: Record<string, unknown> | undefined;
    const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === "PUT")
        return Promise.resolve(
          response({ profile: { ...profile, public_name: "Cook", visibility: "instance" } }),
        );
      if (String(url) === "/api/account/creator-profile")
        return Promise.resolve(response({ profile: null }));
      if (String(url) === "/api/cookbooks")
        return Promise.resolve(response([]));
      if (String(url) === "/api/recipes" && init?.method === "POST") {
        payload = JSON.parse(String(init.body)) as Record<string, unknown>;
        return Promise.resolve(response(recipe, 201));
      }
      return Promise.resolve(response({}, 404));
    });
    mount(fetchMock);
    await screen.findByRole("combobox", { name: "Whose recipe is it?" });
    await completeRequiredFields();
    fireEvent.change(screen.getByLabelText("Whose recipe is it?"), {
      target: { value: choice },
    });
    if (choice === "name_claim")
      fireEvent.change(screen.getByLabelText("Their name"), {
        target: { value: "Aunt May" },
      });
    fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
    await waitFor(() => expect(payload).toBeDefined());
    expect(payload?.creator_attribution).toEqual(expected);
  });
}

it("keeps the explicit creator choice and form values after a create failure", async () => {
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/account/creator-profile")
      return Promise.resolve(response({ profile }));
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes" && init?.method === "POST")
      return Promise.resolve(response({ error: "invalid_recipe" }, 400));
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock);
  await screen.findByRole("combobox", { name: "Whose recipe is it?" });
  await completeRequiredFields();
  fireEvent.change(screen.getByLabelText("Whose recipe is it?"), {
    target: { value: "local_profile" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(
    (screen.getByLabelText("Whose recipe is it?") as HTMLSelectElement).value,
  ).toBe("local_profile");
  expect(
    fetchMock.mock.calls.filter(([url]) => String(url) === "/api/recipes"),
  ).toHaveLength(1);
});

it("allows a public but unpublished recipe draft without a creator profile", async () => {
  let payload: Record<string, unknown> | undefined;
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/account/creator-profile")
      return Promise.resolve(response({ profile: null }));
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes" && init?.method === "POST") {
      payload = JSON.parse(String(init.body)) as Record<string, unknown>;
      return Promise.resolve(response(recipe, 201));
    }
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock);
  await screen.findByRole("combobox", { name: "Whose recipe is it?" });
  await completeRequiredFields();
  fireEvent.change(screen.getByLabelText("Whose recipe is it?"), {
    target: { value: "unknown" },
  });
  fireEvent.change(screen.getByLabelText("Who can see it?"), {
    target: { value: "public_unpublished" },
  });
  fireEvent.click(screen.getByLabelText(/anyone can read this recipe/i));
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));

  await waitFor(() => expect(payload).toBeDefined());
  expect(payload?.visibility).toBe("public");
  expect(payload?.initial_publication).toMatchObject({
    publication_state: "unpublished",
    federation_mode: "off",
    index_eligible: false,
  });
  expect(
    fetchMock.mock.calls.filter(
      ([url, init]) => String(url) === "/api/recipes" && init?.method === "POST",
    ),
  ).toHaveLength(1);
  expect(screen.queryByRole("link", { name: /creator profile/i })).toBeNull();
});

it("retains a public published create after the exact publisher requirement until explicit resubmit", async () => {
  const payloads: Record<string, unknown>[] = [];
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/account/creator-profile")
      return Promise.resolve(response({ profile: null }));
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes" && init?.method === "POST") {
      payloads.push(JSON.parse(String(init.body)) as Record<string, unknown>);
      return Promise.resolve(
        payloads.length === 1
          ? response({ error: "publisher_profile_required" }, 409)
          : response(recipe, 201),
      );
    }
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock);
  await screen.findByRole("combobox", { name: "Whose recipe is it?" });
  await completeRequiredFields();
  fireEvent.change(screen.getByLabelText("Whose recipe is it?"), {
    target: { value: "unknown" },
  });
  fireEvent.change(screen.getByLabelText("Who can see it?"), {
    target: { value: "public" },
  });
  fireEvent.click(screen.getByLabelText(/anyone can read this recipe/i));
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));

  expect(await screen.findByRole("link", { name: /opens in a new tab/i })).toBeTruthy();
  expect(payloads).toHaveLength(1);
  expect(payloads[0]).toMatchObject({
    title: "Soup",
    visibility: "public",
    creator_attribution: { kind: "unknown" },
    initial_publication: {
      publication_state: "published",
      federation_mode: "off",
      index_eligible: false,
    },
  });
  expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("Soup");
  expect((screen.getByLabelText("Who can see it?") as HTMLSelectElement).value).toBe("public");
  expect((screen.getByLabelText("Whose recipe is it?") as HTMLSelectElement).value).toBe("unknown");

  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(payloads).toHaveLength(2));
  expect(payloads[1]).toEqual(payloads[0]);
});

it("keeps a public edit draft after the exact publisher requirement without retrying", async () => {
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes/r1" && init?.method === "PUT")
      return Promise.resolve(response({ error: "publisher_profile_required" }, 409));
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock, recipe);
  fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Revised soup" } });
  fireEvent.change(screen.getByLabelText("Description"), { target: { value: "Keep this draft" } });
  fireEvent.change(screen.getByLabelText("Who can see it?"), { target: { value: "public" } });
  fireEvent.click(screen.getByLabelText(/anyone can read/i));
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

  expect(await screen.findByRole("link", { name: /opens in a new tab/i })).toBeTruthy();
  expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("Revised soup");
  expect((screen.getByLabelText("Description") as HTMLTextAreaElement).value).toBe("Keep this draft");
  expect((screen.getByLabelText("Who can see it?") as HTMLSelectElement).value).toBe("public");
  expect(fetchMock.mock.calls.filter(([url, init]) => String(url) === "/api/recipes/r1" && init?.method === "PUT")).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(fetchMock.mock.calls.filter(([url, init]) => String(url) === "/api/recipes/r1" && init?.method === "PUT")).toHaveLength(2));
});

it("does not show setup guidance for a different 409 recipe conflict", async () => {
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes/r1" && init?.method === "PUT")
      return Promise.resolve(response({ error: "version_conflict" }, 409));
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock, recipe);
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  expect(await screen.findByRole("alert")).toBeTruthy();
  expect(screen.queryByRole("link", { name: /creator profile/i })).toBeNull();
});

it("retries transient support checks without losing recipe input", async () => {
  let supportChecks = 0;
  let payload: Record<string, unknown> | undefined;
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/account/creator-profile") {
      supportChecks += 1;
      return Promise.resolve(
        supportChecks === 1 ? response({}, 503) : response({ profile: null }),
      );
    }
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes" && init?.method === "POST") {
      payload = JSON.parse(String(init.body)) as Record<string, unknown>;
      return Promise.resolve(response(recipe, 201));
    }
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock);
  await screen.findByRole("button", { name: "Retry support check" });
  await completeRequiredFields();
  fireEvent.click(screen.getByRole("button", { name: "Retry support check" }));
  const creatorChoice = await screen.findByRole("combobox", {
    name: "Whose recipe is it?",
  });
  expect((creatorChoice as HTMLSelectElement).value).toBe("local_profile");
  fireEvent.change(creatorChoice, { target: { value: "unknown" } });
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(payload).toBeDefined());
  expect(payload?.title).toBe("Soup");
  expect(payload?.creator_attribution).toEqual({ kind: "unknown" });
  expect(supportChecks).toBe(2);
});

it("offers a deliberate legacy save on old servers without sending an attribution field", async () => {
  let payload: Record<string, unknown> | undefined;
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/account/creator-profile")
      return Promise.resolve(response({ error: "not_found" }, 404));
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes" && init?.method === "POST") {
      payload = JSON.parse(String(init.body)) as Record<string, unknown>;
      return Promise.resolve(response(recipe, 201));
    }
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock);
  expect(
    await screen.findByText(
      /older servers may use your account display name as an unverified recipe byline; that byline follows this recipe’s visibility/i,
    ),
  ).toBeTruthy();
  await completeRequiredFields();
  fireEvent.click(
    screen.getByLabelText(
      /I understand the legacy byline disclosure and want to continue/,
    ),
  );
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(payload).toBeDefined());
  expect(payload).not.toHaveProperty("creator_attribution");
  expect(
    fetchMock.mock.calls.filter(
      ([url]) => String(url) === "/api/account/creator-profile",
    ),
  ).toHaveLength(1);
});

it("clears creator choice, name claim, and recipe input when the actor changes", async () => {
  const fetchMock = vi.fn((url: RequestInfo | URL) => {
    if (String(url) === "/api/account/creator-profile")
      return Promise.resolve(response({ profile }));
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    return Promise.resolve(response({}, 404));
  });
  const { rerender } = mount(fetchMock);
  await screen.findByRole("combobox", { name: "Whose recipe is it?" });
  await completeRequiredFields();
  fireEvent.change(screen.getByLabelText("Whose recipe is it?"), {
    target: { value: "name_claim" },
  });
  fireEvent.change(screen.getByLabelText("Their name"), {
    target: { value: "A's private claim" },
  });

  rerender(
    <RecipeForm
      user={{ ...user, id: "u2", display_name: "Other cook" }}
      recipe={null}
      onClose={vi.fn()}
      onCreated={vi.fn()}
      onUpdated={vi.fn()}
    />,
  );

  const creatorChoice = await screen.findByRole("combobox", {
    name: "Whose recipe is it?",
  });
  expect((creatorChoice as HTMLSelectElement).value).toBe("local_profile");
  expect(screen.queryByLabelText("Their name")).toBeNull();
  expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("");
});

it("clears legacy byline consent when the actor changes", async () => {
  const fetchMock = vi.fn((url: RequestInfo | URL) =>
    String(url) === "/api/account/creator-profile"
      ? Promise.resolve(response({ error: "not_found" }, 404))
      : String(url) === "/api/cookbooks"
        ? Promise.resolve(response([]))
        : Promise.resolve(response({}, 404)),
  );
  const { rerender } = mount(fetchMock);
  const consent = await screen.findByLabelText(
    /I understand the legacy byline disclosure and want to continue/,
  );
  await completeRequiredFields();
  fireEvent.click(consent);
  expect((consent as HTMLInputElement).checked).toBe(true);

  rerender(
    <RecipeForm
      user={{ ...user, id: "u2", display_name: "Other cook" }}
      recipe={null}
      onClose={vi.fn()}
      onCreated={vi.fn()}
      onUpdated={vi.fn()}
    />,
  );

  const newConsent = await screen.findByLabelText(
    /I understand the legacy byline disclosure and want to continue/,
  );
  expect((newConsent as HTMLInputElement).checked).toBe(false);
  expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("");
});

it("ignores creator support from a previous actor", async () => {
  let resolveActorA!: (value: Response) => void;
  const actorAResponse = new Promise<Response>((resolve) => {
    resolveActorA = resolve;
  });
  let supportCalls = 0;
  const fetchMock = vi.fn((url: RequestInfo | URL) => {
    if (String(url) === "/api/account/creator-profile") {
      supportCalls += 1;
      return supportCalls === 1
        ? actorAResponse
        : Promise.resolve(response({ error: "temporarily_unavailable" }, 503));
    }
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    return Promise.resolve(response({}, 404));
  });
  const { rerender } = mount(fetchMock);
  await waitFor(() => expect(supportCalls).toBe(1));

  rerender(
    <RecipeForm
      user={{ ...user, id: "u2", display_name: "Other cook" }}
      recipe={null}
      onClose={vi.fn()}
      onCreated={vi.fn()}
      onUpdated={vi.fn()}
    />,
  );
  expect(await screen.findByRole("button", { name: "Retry support check" })).toBeTruthy();
  await act(async () => {
    resolveActorA(response({ profile: null }));
    await actorAResponse;
  });
  expect(screen.queryByRole("combobox", { name: "Whose recipe is it?" })).toBeNull();
  expect(screen.getByRole("button", { name: "Retry support check" })).toBeTruthy();
});

it("omits create-only creator controls and payload on edit", async () => {
  let payload: Record<string, unknown> | undefined;
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes/r1" && init?.method === "PUT") {
      payload = JSON.parse(String(init.body)) as Record<string, unknown>;
      return Promise.resolve(response(recipe));
    }
    return Promise.resolve(response({}, 404));
  });
  mount(fetchMock, recipe);
  expect(screen.queryByLabelText("Whose recipe is it?")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(payload).toBeDefined());
  expect(payload).not.toHaveProperty("creator_attribution");
  expect(
    fetchMock.mock.calls.some(
      ([url]) => String(url) === "/api/account/creator-profile",
    ),
  ).toBe(false);
});

it("delivers a successful edit update to the same actor", async () => {
  const updatedRecipe = { ...recipe, title: "Updated soup" };
  let payload: Record<string, unknown> | undefined;
  const onUpdated = vi.fn();
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes/r1" && init?.method === "PUT") {
      payload = JSON.parse(String(init.body)) as Record<string, unknown>;
      return Promise.resolve(response(updatedRecipe));
    }
    return Promise.resolve(response({}, 404));
  });
  vi.stubGlobal("fetch", fetchMock);
  render(
    <RecipeForm
      user={user}
      recipe={recipe}
      onClose={vi.fn()}
      onCreated={vi.fn()}
      onUpdated={onUpdated}
    />,
  );
  fireEvent.change(screen.getByLabelText("Title"), {
    target: { value: "Updated soup" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));

  await waitFor(() => expect(onUpdated).toHaveBeenCalledWith(updatedRecipe));
  expect(payload).not.toHaveProperty("creator_attribution");
});

for (const [before, after] of [
  ["owner_only", "cookbook_editors"],
  ["cookbook_editors", "owner_only"],
]) {
  it(`lets the recipe owner change editing from ${before} to ${after}`, async () => {
    let payload: Record<string, unknown> | undefined;
    const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
      if (String(url) === "/api/recipes/r1" && init?.method === "PUT") {
        payload = JSON.parse(String(init.body)) as Record<string, unknown>;
        return Promise.resolve(response(recipe));
      }
      return Promise.resolve(response([]));
    });
    mount(fetchMock, { ...recipe, can_manage_sharing: true, edit_policy: before });
    await screen.findByLabelText("Step 1");
    const control = screen.getByRole<HTMLInputElement>("checkbox", {
      name: "Editors of these cookbooks can edit this recipe.",
    });
    expect(control.checked).toBe(before === "cookbook_editors");
    fireEvent.click(control);
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(payload?.edit_policy).toBe(after));
  });
}

it("does not offer owner-only sharing and photo controls to a cookbook editor", async () => {
  mount(vi.fn(() => Promise.resolve(response([]))), {
    ...recipe,
    owner_id: undefined,
    can_manage_sharing: false,
    edit_policy: "cookbook_editors",
  });
  await screen.findByLabelText("Step 1");
  expect(screen.getAllByRole("checkbox")).toEqual([
    screen.getByLabelText("Hands-off: I can walk away during step 1"),
  ]);
  expect(screen.queryByLabelText(/Recipe photo/)).toBeNull();
  expect(screen.getByText("Only the recipe owner can change the photo.")).toBeTruthy();
});

function createServer(profileValue: unknown, publicInstance = true) {
  const writes: { url: string; body: Record<string, unknown> }[] = [];
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (init?.body && typeof init.body === "string")
      writes.push({ url: String(url), body: JSON.parse(init.body) as Record<string, unknown> });
    if (String(url) === "/api/account/creator-profile")
      return Promise.resolve(
        response({
          profile: init?.method === "PUT"
            ? { ...profile, ...(JSON.parse(String(init.body)) as object) }
            : profileValue,
        }),
      );
    if (String(url) === "/api/public/config")
      return Promise.resolve(
        response({
          auth_methods: { email_link: true, passkey: true },
          registration_policy: "invite_only",
          public_instance: publicInstance,
          courses_enabled: false,
        }),
      );
    if (String(url) === "/api/cookbooks") return Promise.resolve(response([]));
    if (String(url) === "/api/recipes")
      return Promise.resolve(response(recipe, 201));
    return Promise.resolve(response({}, 404));
  });
  return { fetchMock, writes };
}

it("saves the cook's name for relatives to see before the first recipe", async () => {
  const { fetchMock, writes } = createServer(null);
  mount(fetchMock);
  expect(
    (await screen.findByLabelText("Your name on recipes") as HTMLInputElement).value,
  ).toBe("Cook");
  await completeRequiredFields();
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(writes).toHaveLength(2));
  expect(writes[0]).toEqual({
    url: "/api/account/creator-profile",
    body: { public_name: "Cook", bio: "", visibility: "instance" },
  });
  expect(writes[1]!.body.creator_attribution).toEqual({ kind: "local_profile" });
});

it("leaves the profile alone when the cook clears their name", async () => {
  const { fetchMock, writes } = createServer(null);
  mount(fetchMock);
  fireEvent.change(await screen.findByLabelText("Your name on recipes"), {
    target: { value: "" },
  });
  await completeRequiredFields();
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(writes[0]!.url).toBe("/api/recipes");
});

it("never makes a deliberately private name visible", async () => {
  const { fetchMock, writes } = createServer({ ...profile, public_name: "Secret cook" });
  mount(fetchMock);
  expect(await screen.findByText(/only you will see it/i)).toBeTruthy();
  await completeRequiredFields();
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(writes[0]!.url).toBe("/api/recipes");
});

it("doesn't offer public choices on a private Cookbook", async () => {
  const { fetchMock } = createServer(null, false);
  mount(fetchMock);
  expect(await screen.findByText(/only you and people in the cookbooks/i)).toBeTruthy();
  expect(screen.queryByLabelText("Who can see it?")).toBeNull();
});

it("turns a pasted list into ingredient rows and sends every one", async () => {
  const { fetchMock, writes } = createServer(null);
  mount(fetchMock);
  await screen.findByLabelText("Your name on recipes");
  await completeRequiredFields();
  fireEvent.change(screen.getByLabelText("Ingredient 1"), { target: { value: "" } });
  fireEvent.paste(screen.getByLabelText("Ingredient 1"), {
    clipboardData: { getData: () => "2 cups flour, sifted\n\n3 eggs" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(writes).toHaveLength(2));
  expect(writes[1]!.body.ingredients).toEqual([
    { quantity: "2 cups", name: "flour", notes: "sifted" },
    { quantity: "3", name: "eggs", notes: "" },
  ]);
});

it("asks before closing a form with unsaved changes", async () => {
  const { fetchMock } = createServer(null);
  vi.stubGlobal("fetch", fetchMock);
  const confirm = vi.fn(() => false);
  vi.stubGlobal("confirm", confirm);
  const onClose = vi.fn();
  render(
    <RecipeForm user={user} recipe={null} onClose={onClose} onCreated={vi.fn()} onUpdated={vi.fn()} />,
  );
  fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Soup" } });
  fireEvent.keyDown(document, { key: "Escape" });
  expect(confirm).toHaveBeenCalledOnce();
  expect(onClose).not.toHaveBeenCalled();
  confirm.mockReturnValue(true);
  fireEvent.click(screen.getByRole("button", { name: "Close" }));
  expect(onClose).toHaveBeenCalledOnce();
});

it("keeps a new recipe open when its photo fails, then retries on the same recipe", async () => {
  const requests: string[] = [];
  let retryPayload: Record<string, unknown> | undefined;
  let photoAttempts = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url === "/api/account/creator-profile")
        return Promise.resolve(response({ profile: { ...profile, public_name: "Cook" } }));
      if (url === "/api/cookbooks") return Promise.resolve(response([]));
      if (url.startsWith("/api/recipes")) requests.push(`${init?.method} ${url}`);
      if (url === "/api/recipes") return Promise.resolve(response(recipe, 201));
      if (url === "/api/recipes/r1") {
        retryPayload = JSON.parse(String(init?.body)) as Record<string, unknown>;
        return Promise.resolve(response({ ...recipe, version: 2 }));
      }
      if (url === "/api/recipes/r1/image") {
        photoAttempts += 1;
        return photoAttempts === 1
          ? Promise.resolve(response({ error: "unsupported_image_type" }, 400))
          : Promise.resolve(response({ image: "/api/recipes/r1/image", version: 3 }));
      }
      return Promise.resolve(response({}, 404));
    }),
  );
  const onCreated = vi.fn();
  const onUpdated = vi.fn();
  render(
    <RecipeForm user={user} recipe={null} onClose={vi.fn()} onCreated={onCreated} onUpdated={onUpdated} />,
  );
  await screen.findByRole("combobox", { name: "Whose recipe is it?" });
  await completeRequiredFields();
  fireEvent.change(screen.getByLabelText(/^Photo/), {
    target: { files: [new File(["x"], "soup.png", { type: "image/png" })] },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));

  const alert = await screen.findByRole("alert");
  expect(alert.textContent).toContain("Your recipe is saved, but the photo couldn’t be added.");
  expect(alert.textContent).toContain("isn’t a JPEG, PNG or WebP");
  expect(onCreated).not.toHaveBeenCalled();

  fireEvent.click(await screen.findByRole("button", { name: "Save changes" }));
  await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1));
  expect(onCreated.mock.calls[0][0]).toMatchObject({ id: "r1", version: 3 });
  expect(onUpdated).not.toHaveBeenCalled();
  expect(retryPayload).toMatchObject({ version: 1 });
  expect(retryPayload).not.toHaveProperty("creator_attribution");
  expect(requests).toEqual([
    "POST /api/recipes",
    "PUT /api/recipes/r1/image",
    "PUT /api/recipes/r1",
    "PUT /api/recipes/r1/image",
  ]);
});

it("keeps the saved edit when the photo can't be sent and the form is closed", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const url = String(input);
      if (url === "/api/cookbooks") return Promise.resolve(response([]));
      if (url === "/api/recipes/r1")
        return Promise.resolve(response({ ...recipe, title: "Better soup", version: 2 }));
      if (url === "/api/recipes/r1/image")
        return Promise.reject(new TypeError("Failed to fetch"));
      return Promise.resolve(response({}, 404));
    }),
  );
  const onClose = vi.fn();
  const onUpdated = vi.fn();
  render(
    <RecipeForm user={user} recipe={recipe} onClose={onClose} onCreated={vi.fn()} onUpdated={onUpdated} />,
  );
  await screen.findByLabelText("Step 1");
  fireEvent.change(screen.getByLabelText(/^Photo/), {
    target: { files: [new File(["x"], "soup.png", { type: "image/png" })] },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
  expect((await screen.findByRole("alert")).textContent).toContain("Your recipe is saved");

  fireEvent.click(screen.getByRole("button", { name: "Close" }));
  expect(onUpdated).toHaveBeenCalledWith(
    expect.objectContaining({ title: "Better soup", version: 2 }),
  );
  expect(onClose).not.toHaveBeenCalled();
});

it("says straight away that a photo is too large", async () => {
  mount(vi.fn(() => Promise.resolve(response([]))), recipe);
  const file = new File(["x"], "huge.jpg", { type: "image/jpeg" });
  Object.defineProperty(file, "size", { value: 5 * 1024 * 1024 + 1 });
  fireEvent.change(await screen.findByLabelText(/^Photo/), {
    target: { files: [file] },
  });
  expect(screen.getByRole("alert").textContent).toContain("larger than 5 MiB");
});

it("keeps step times when editing and saves changed ones", async () => {
  let payload: { steps?: unknown } | undefined;
  const fetchMock = vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    if (init?.body) {
      payload = JSON.parse(String(init.body)) as { steps?: unknown };
      return Promise.resolve(response(recipe));
    }
    return Promise.resolve(response(String(url) === "/api/cookbooks" ? [] : { profile }));
  });
  mount(fetchMock, {
    ...recipe,
    steps: [{ text: "Season.", minutes: 10 }, { text: "Roast.", minutes: 80, hands_off: true }, { text: "Rest." }],
  });
  fireEvent.change(await screen.findByLabelText("Minutes for step 2 (optional)"), { target: { value: "90" } });
  fireEvent.change(screen.getByLabelText("Minutes for step 1 (optional)"), { target: { value: "" } });
  fireEvent.click(screen.getByLabelText("Hands-off: I can walk away during step 3"));
  fireEvent.submit(document.querySelector("form")!);
  await waitFor(() => expect(payload?.steps).toEqual([
    { text: "Season." },
    { text: "Roast.", minutes: 90, hands_off: true },
    { text: "Rest.", hands_off: true },
  ]));
});

it("lists the cookbooks this cook can add to, with the one they came from ticked", async () => {
  const { fetchMock, writes } = createServer({ ...profile, public_name: "Cook", visibility: "instance" });
  const book = { title: "", description: "", visibility: "private", owner_id: "rose" };
  vi.stubGlobal("fetch", (url: RequestInfo | URL, init?: RequestInit) =>
    String(url) === "/api/cookbooks"
      ? Promise.resolve(response([
          { ...book, id: "family", title: "Family favourites", can_add_recipes: true },
          { ...book, id: "read-only", title: "Look but don't touch", can_add_recipes: false },
        ]))
      : fetchMock(url, init));
  render(
    <RecipeForm
      user={user}
      recipe={null}
      initialCookbookID="family"
      onClose={vi.fn()}
      onCreated={vi.fn()}
      onUpdated={vi.fn()}
    />,
  );
  const family = await screen.findByRole<HTMLInputElement>("checkbox", { name: "Family favourites" });
  expect(family.checked).toBe(true);
  expect(screen.queryByRole("checkbox", { name: "Look but don't touch" })).toBeNull();
  await completeRequiredFields();
  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(writes[0]!.body.cookbook_ids).toEqual(["family"]);
});
