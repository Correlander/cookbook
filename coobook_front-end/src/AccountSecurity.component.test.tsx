import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import AccountSecurity from "./AccountSecurity.tsx";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

function setupImportResult(result: unknown) {
  const fetchMock = vi.fn<(input: RequestInfo | URL, init?: RequestInit) => Promise<Response>>((input) => String(input) === "/api/import"
    ? Promise.resolve(new Response(JSON.stringify(result), { status: 200 }))
    : Promise.resolve(new Response("[]", { status: 200 })));
  vi.stubGlobal("fetch", fetchMock);
  const alert = vi.fn();
  vi.stubGlobal("alert", alert);
  render(<AccountSecurity />);
  fireEvent.change(screen.getByLabelText("Import a Cookbook export (ZIP)"), { target: { files: [new File(["archive"], "export.zip", { type: "application/zip" })] } });
  return alert;
}

const emptySummary = {
  recipes: 0, cookbooks: 0, courses: 0, course_lessons: 0, omitted_course_recipe_links: 0, course_bookmarks: 0, menus: 0, omitted_menu_recipe_links: 0,
};

it("explains what an export holds and reports what was imported", async () => {
  const alert = setupImportResult({
    recipes: 2, cookbooks: 1, courses: 2, course_lessons: 5, omitted_course_recipe_links: 3, course_bookmarks: 4, menus: 3, omitted_menu_recipe_links: 1,
  });
  expect(screen.getByText(/Exports include owned recipes, cookbooks, courses, lesson text, and menus/)).toBeTruthy();
  expect(screen.getByText(/other links are omitted and can be relinked after import/)).toBeTruthy();
  expect(screen.getByText(/Saved course references remain references and are not mapped/)).toBeTruthy();
  await waitFor(() => expect(alert).toHaveBeenCalledWith("Imported 2 recipes and 1 cookbooks as private copies, 2 courses and 5 lessons; 3 course recipe links were omitted and need relinking, 3 private menus; 1 menu recipe link was omitted and needs relinking, plus 4 saved course references."));
});

it("mentions omitted links only when there are some", async () => {
  const alert = setupImportResult({ ...emptySummary, menus: 1 });
  await waitFor(() => expect(alert).toHaveBeenCalledWith("Imported 0 recipes and 0 cookbooks as private copies, 0 courses and 0 lessons, 1 private menu, plus 0 saved course references."));
});

it.each([
  ["negative menu count", { ...emptySummary, menus: -1 }],
  ["fractional omitted-link count", { ...emptySummary, omitted_menu_recipe_links: 0.5 }],
  ["unsafe menu count", { ...emptySummary, menus: Number.MAX_SAFE_INTEGER + 1 }],
  ["string menu count", { ...emptySummary, menus: "1" }],
  ["missing menu count", { ...emptySummary, menus: undefined }],
])("does not invent a summary for a %s", async (_description, summary) => {
  const alert = setupImportResult(summary);
  await waitFor(() => expect(alert).toHaveBeenCalledWith(
    "Import completed, but its summary could not be read. Check your Library before importing again.",
  ));
});

it("does not invite a duplicate import when a successful response cannot be read", async () => {
  const fetchMock = vi.fn<(input: RequestInfo | URL, init?: RequestInit) => Promise<Response>>((input) => String(input) === "/api/import"
    ? Promise.resolve(new Response("not-json", { status: 201 }))
    : Promise.resolve(new Response("[]", { status: 200 })));
  vi.stubGlobal("fetch", fetchMock);
  const alert = vi.fn();
  vi.stubGlobal("alert", alert);
  render(<AccountSecurity />);
  fireEvent.change(screen.getByLabelText("Import a Cookbook export (ZIP)"), { target: { files: [new File(["archive"], "export.zip")] } });

  await waitFor(() => expect(alert).toHaveBeenCalledWith(
    "Import completed, but its summary could not be read. Check your Library before importing again.",
  ));
  expect(fetchMock.mock.calls.filter(([input]) => String(input) === "/api/import")).toHaveLength(1);
});
