import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { RecipePublicationView } from "../../apiModels";
import RecipePublicationPanel from "./RecipePublicationPanel.tsx";
import {
  fetchRecipePublication,
  RecipePublicationApiError,
  updateRecipePublication,
} from "./recipePublicationApi.ts";

const etag = `"sha256:${"a".repeat(64)}"`;

function makeView(
  overrides: Partial<RecipePublicationView> = {},
): RecipePublicationView {
  return {
    recipe_id: "recipe/one",
    publication_state: "unpublished",
    updated_by: "private-owner-id",
    updated_at: "2026-11-03T12:00:00.000000000Z",
    published_at: null,
    visibility: "public",
    public_instance: true,
    ...overrides,
  };
}

function jsonResponse(
  body: unknown,
  responseEtag = etag,
  status = 200,
): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ETag: responseEtag },
  });
}

function errorResponse(status: number, code: string): Response {
  return new Response(JSON.stringify({ error: code }), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function renderOwnerPanel(onClose = vi.fn()) {
  return render(
    <RecipePublicationPanel
      recipeId="recipe/one"
      isOwner
      open
      onClose={onClose}
    />,
  );
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("recipePublicationApi", () => {
  it("loads the owner publication resource without caching and preserves its strong ETag", async () => {
    const view = makeView();
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(view));
    vi.stubGlobal("fetch", fetchMock);

    const result = await fetchRecipePublication("recipe/one");

    expect(fetchMock).toHaveBeenCalledWith(
      "/api/recipes/recipe%2Fone/publication",
      expect.objectContaining({
        method: "GET",
        credentials: "same-origin",
        cache: "no-store",
      }),
    );
    expect(result).toEqual({ view, etag });
  });

  it("sends the exact If-Match value and only the publication state", async () => {
    const view = makeView({ publication_state: "published" });
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(view));
    vi.stubGlobal("fetch", fetchMock);

    await updateRecipePublication(
      "recipe-1",
      {
        publication_state: "published",
      },
      etag,
    );

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(init.method).toBe("PUT");
    expect(init.credentials).toBe("same-origin");
    expect(init.cache).toBe("no-store");
    expect(new Headers(init.headers).get("If-Match")).toBe(etag);
    expect(JSON.parse(String(init.body))).toEqual({
      publication_state: "published",
    });
  });

  it("rejects weak or malformed entity tags and exposes HTTP errors", async () => {
    await expect(
      updateRecipePublication(
        "recipe-1",
        {
          publication_state: "published",
        },
        `W/${etag}`,
      ),
    ).rejects.toMatchObject({ status: 0, code: "invalid_etag" });

    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(errorResponse(412, "stale_precondition")));
    const staleRead = fetchRecipePublication("recipe-1");
    await expect(staleRead).rejects.toBeInstanceOf(RecipePublicationApiError);
    await expect(staleRead).rejects.toMatchObject({
      status: 412,
      code: "stale_precondition",
    });

    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(jsonResponse(makeView(), `W/${etag}`)),
    );
    await expect(fetchRecipePublication("recipe-1")).rejects.toMatchObject({
      status: 200,
      code: "invalid_etag",
    });
  });
});

describe("RecipePublicationPanel", () => {
  it("clears recipe A values and the draft before recipe B fails to load", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(makeView({ recipe_id: "recipe-a" })))
      .mockResolvedValueOnce(errorResponse(500, "storage_error"));
    vi.stubGlobal("fetch", fetchMock);
    const onClose = vi.fn();
    const { rerender } = render(
      <RecipePublicationPanel
        recipeId="recipe-a"
        isOwner
        open
        onClose={onClose}
      />,
    );

    await screen.findByText("Not published yet");
    fireEvent.change(screen.getByLabelText("Public browsing status"), {
      target: { value: "published" },
    });
    rerender(
      <RecipePublicationPanel
        recipeId="recipe-b"
        isOwner
        open
        onClose={onClose}
      />,
    );

    await screen.findByRole("button", { name: "Reload settings" });
    expect(screen.queryByLabelText("Public browsing status")).toBeNull();
    expect(screen.queryByText("Not published yet")).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Save publication settings" }),
    ).toBeNull();
    expect(fetchMock.mock.calls.map(([url]) => String(url))).toEqual([
      "/api/recipes/recipe-a/publication",
      "/api/recipes/recipe-b/publication",
    ]);
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === "PUT")).toHaveLength(0);
  });

  it("ignores an old recipe response that resolves after the panel switches resources", async () => {
    let resolveOld!: (response: Response) => void;
    const oldResponse = new Promise<Response>((resolve) => {
      resolveOld = resolve;
    });
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      void init;
      const url = String(input);
      if (url.includes("recipe-a")) return oldResponse;
      return Promise.resolve(
        jsonResponse(
          makeView({ recipe_id: "recipe-b", publication_state: "published", published_at: "B-only-date" }),
          `"sha256:${"b".repeat(64)}"`,
        ),
      );
    });
    vi.stubGlobal("fetch", fetchMock);
    const onClose = vi.fn();
    const { rerender } = render(
      <RecipePublicationPanel
        recipeId="recipe-a"
        isOwner
        open
        onClose={onClose}
      />,
    );
    const [, oldRequest] = fetchMock.mock.calls[0];

    rerender(
      <RecipePublicationPanel
        recipeId="recipe-b"
        isOwner
        open
        onClose={onClose}
      />,
    );
    expect(oldRequest?.signal?.aborted).toBe(true);
    expect(await screen.findByText("B-only-date")).toBeTruthy();

    await act(async () => {
      resolveOld(
        jsonResponse(
          makeView({ recipe_id: "recipe-a", publication_state: "published", published_at: "A-only-date" }),
        ),
      );
      await oldResponse;
      await Promise.resolve();
    });

    expect(screen.getByText("B-only-date")).toBeTruthy();
    expect(screen.queryByText("A-only-date")).toBeNull();
    expect(screen.getByRole("status").textContent).toBe("Publication settings loaded.");
  });

  it("does not render or request policy for non-owners", () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    const { container } = render(
      <RecipePublicationPanel
        recipeId="recipe-1"
        isOwner={false}
        open
        onClose={() => {}}
      />,
    );
    expect(container.innerHTML).toBe("");
    expect(fetchMock).not.toHaveBeenCalled();

  });

  it("shows the current policy without exposing who changed it", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse(makeView())));
    renderOwnerPanel();

    expect(await screen.findByText("Not published yet")).toBeTruthy();
    expect(document.body.textContent).not.toContain("private-owner-id");
    expect(screen.getByRole("status").textContent).toBe("Publication settings loaded.");
  });

  it("publishes with the ETag it loaded", async () => {
    const initial = makeView();
    const saved = makeView({
      publication_state: "published",
      published_at: "2026-11-03T12:01:00.000000000Z",
    });
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(initial))
      .mockResolvedValueOnce(jsonResponse(saved, `"sha256:${"b".repeat(64)}"`));
    vi.stubGlobal("fetch", fetchMock);
    renderOwnerPanel();

    await screen.findByText("Not published yet");
    fireEvent.change(screen.getByLabelText("Public browsing status"), {
      target: { value: "published" },
    });
    expect(
      (screen.getByRole("button", {
        name: "Save publication settings",
      }) as HTMLButtonElement).disabled,
    ).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "Save publication settings" }));
    await screen.findByText("Publication settings saved.");

    const [, request] = fetchMock.mock.calls[1] as [string, RequestInit];
    expect(new Headers(request.headers).get("If-Match")).toBe(etag);
    expect(JSON.parse(String(request.body))).toEqual({
      publication_state: "published",
    });
    expect(document.activeElement).toBe(
      screen.getByRole("heading", { name: "Publication settings" }),
    );
  });

  it("requires explicit confirmation to withdraw", async () => {
    const initial = makeView({
      publication_state: "published",
      published_at: "2026-11-03T12:00:00.000000000Z",
    });
    const withdrawn = makeView({
      publication_state: "withdrawn",
      published_at: initial.published_at,
    });
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(initial))
      .mockResolvedValueOnce(jsonResponse(withdrawn));
    vi.stubGlobal("fetch", fetchMock);
    renderOwnerPanel();

    await waitFor(() =>
      expect(screen.getByRole("status").textContent).toBe(
        "Publication settings loaded.",
      ),
    );
    fireEvent.change(screen.getByLabelText("Public browsing status"), {
      target: { value: "withdrawn" },
    });
    const save = screen.getByRole("button", { name: "Save publication settings" });
    expect((save as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(
      screen.getByLabelText(/understand withdrawing hides this recipe/i),
    );
    expect((save as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(save);
    await screen.findByText("Publication settings saved.");
    expect(JSON.parse(String((fetchMock.mock.calls[1]?.[1] as RequestInit).body))).toEqual({
      publication_state: "withdrawn",
    });
    expect(screen.getByText("Published", { exact: true }).nextElementSibling?.textContent).toContain("2026");
  });

  it("refreshes after 412 without retrying until the owner reviews and confirms again", async () => {
    const initial = makeView();
    const current = makeView({ publication_state: "withdrawn" });
    const saved = makeView({ publication_state: "published" });
    const freshEtag = `"sha256:${"c".repeat(64)}"`;
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(initial))
      .mockResolvedValueOnce(errorResponse(412, "stale_precondition"))
      .mockResolvedValueOnce(jsonResponse(current, freshEtag))
      .mockResolvedValueOnce(jsonResponse(saved, `"sha256:${"d".repeat(64)}"`));
    vi.stubGlobal("fetch", fetchMock);
    renderOwnerPanel();

    await screen.findByText("Not published yet");
    fireEvent.change(screen.getByLabelText("Public browsing status"), {
      target: { value: "published" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save publication settings" }));

    const staleNotice = await screen.findByRole("alert");
    expect(staleNotice.textContent).toMatch(/settings changed elsewhere/i);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
    expect(
      (screen.getByRole("button", {
        name: "Save publication settings",
      }) as HTMLButtonElement).disabled,
    ).toBe(true);
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === "PUT")).toHaveLength(1);

    fireEvent.click(
      screen.getByLabelText(/reviewed the current settings and still want/i),
    );
    fireEvent.click(screen.getByRole("button", { name: "Save publication settings" }));
    await screen.findByText("Publication settings saved.");
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === "PUT")).toHaveLength(2);
    const [, retry] = fetchMock.mock.calls[3] as [string, RequestInit];
    expect(new Headers(retry.headers).get("If-Match")).toBe(freshEtag);
  });

  it("keeps the proposed settings and offers a refresh retry if the 412 reload fails", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(makeView()))
      .mockResolvedValueOnce(errorResponse(412, "stale_precondition"))
      .mockResolvedValueOnce(errorResponse(503, "storage_error"))
      .mockResolvedValueOnce(
        jsonResponse(
          makeView({
            publication_state: "published",
          }),
          `"sha256:${"e".repeat(64)}"`,
        ),
      );
    vi.stubGlobal("fetch", fetchMock);
    renderOwnerPanel();

    await screen.findByText("Not published yet");
    fireEvent.change(screen.getByLabelText("Public browsing status"), {
      target: { value: "published" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save publication settings" }));

    await screen.findByRole("button", { name: "Reload current settings" });
    expect((screen.getByLabelText("Public browsing status") as HTMLSelectElement).value).toBe(
      "published",
    );
    fireEvent.click(screen.getByRole("button", { name: "Reload current settings" }));

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(4));
    expect(screen.getByRole("alert").textContent).toMatch(/settings changed elsewhere/i);
    expect((screen.getByLabelText("Public browsing status") as HTMLSelectElement).value).toBe(
      "published",
    );
    expect(
      (screen.getByRole("button", {
        name: "Save publication settings",
      }) as HTMLButtonElement).disabled,
    ).toBe(true);
  });

  it("aborts an in-flight load on cancel", async () => {
    const pending = new Promise<Response>(() => {});
    const fetchMock = vi.fn().mockReturnValue(pending);
    vi.stubGlobal("fetch", fetchMock);
    const onClose = vi.fn();
    renderOwnerPanel(onClose);
    const [, request] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(request.signal?.aborted).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalledOnce();
    expect(request.signal?.aborted).toBe(true);
  });

  it("aborts an in-flight publication read when the panel unmounts", () => {
    const pending = new Promise<Response>(() => {});
    const fetchMock = vi.fn().mockReturnValue(pending);
    vi.stubGlobal("fetch", fetchMock);
    const { unmount } = renderOwnerPanel();
    const [, request] = fetchMock.mock.calls[0] as [string, RequestInit];

    unmount();

    expect(request.signal?.aborted).toBe(true);
  });

  it("aborts an in-flight publication update when the panel unmounts", async () => {
    const pending = new Promise<Response>(() => {});
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(jsonResponse(makeView()))
      .mockReturnValueOnce(pending);
    vi.stubGlobal("fetch", fetchMock);
    const { unmount } = renderOwnerPanel();
    await screen.findByText("Not published yet");
    fireEvent.change(screen.getByLabelText("Public browsing status"), {
      target: { value: "published" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Save publication settings" }));
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
    const [, request] = fetchMock.mock.calls[1] as [string, RequestInit];

    unmount();

    expect(request.signal?.aborted).toBe(true);
  });

  it("retries an initial load without treating it as a stale-write confirmation", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(errorResponse(500, "storage_error"))
      .mockResolvedValueOnce(jsonResponse(makeView()));
    vi.stubGlobal("fetch", fetchMock);
    renderOwnerPanel();

    fireEvent.click(await screen.findByRole("button", { name: "Reload settings" }));

    await screen.findByText("Not published yet");
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByLabelText(/reviewed the current settings/i)).toBeNull();
  });

  it("keeps publication state and ETag after an exact publisher-profile denial", async () => {
    const fetchMock = vi.fn<typeof fetch>()
      .mockResolvedValueOnce(jsonResponse(makeView()))
      .mockResolvedValueOnce(errorResponse(409, "publisher_profile_required"));
    vi.stubGlobal("fetch", fetchMock);
    renderOwnerPanel();
    await screen.findByText("Not published yet");
    fireEvent.change(screen.getByLabelText("Public browsing status"), { target: { value: "published" } });
    fireEvent.click(screen.getByRole("button", { name: "Save publication settings" }));

    expect(await screen.findByRole("link", { name: /opens in a new tab/i })).toBeTruthy();
    expect((screen.getByLabelText("Public browsing status") as HTMLSelectElement).value).toBe("published");
    expect(fetchMock).toHaveBeenCalledTimes(2);
    const [, init] = fetchMock.mock.calls[1] ?? [];
    expect(new Headers(init?.headers).get("If-Match")).toBe(etag);
  });
});
