import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import type { RecipeImport } from "../../apiModels.ts";
import { samplePublicConfig } from "../../test/samples.ts";
import RecipeForm from "./RecipeForm.tsx";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const user = { id: "u1", email: "cook@example.test", display_name: "Cook", is_admin: false };
const soup: RecipeImport["recipes"][number] = {
  title: "Carrot soup", description: "Warming.", author: "Ana Reyes",
  ingredients: [{ name: "2 cups carrots, sliced" }, { name: "stock", quantity: "1 l" }],
  steps: [{ text: "Chop." }, { text: "Simmer." }],
  servings: 4, prep_time_minutes: 10, cook_time_minutes: 0, tags: ["soup"], warnings: [],
};
const source = "https://recipes.example.com/soup";
const reply = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });

function openForm(answer: () => Response) {
  const saved: Record<string, unknown>[] = [];
  vi.stubGlobal("fetch", vi.fn((url: RequestInfo | URL, init?: RequestInit) => {
    const path = String(url);
    if (path === "/api/recipes/import") return Promise.resolve(answer());
    if (path === "/api/account/creator-profile") return Promise.resolve(reply({ profile: null }));
    if (path === "/api/cookbooks") return Promise.resolve(reply([]));
    if (path === "/api/public/config") return Promise.resolve(reply(samplePublicConfig));
    if (path === "/api/recipes" && init?.method === "POST")
      saved.push(JSON.parse(String(init.body)) as Record<string, unknown>);
    return Promise.resolve(reply({}, 404));
  }));
  render(<RecipeForm user={user} recipe={null} onClose={vi.fn()} onCreated={vi.fn()} onUpdated={vi.fn()} />);
  return saved;
}

async function copyFromWebsite() {
  await screen.findByLabelText("Step 1");
  await screen.findByLabelText("Whose recipe is it?");
  fireEvent.change(screen.getByLabelText(/Copy a recipe from a website/), { target: { value: source } });
  fireEvent.click(screen.getByRole("button", { name: "Fill in" }));
}

const titleField = () => screen.getByLabelText<HTMLInputElement>("Title");

it("fills in the form, saves nothing until asked, and then keeps the credit", async () => {
  const saved = openForm(() => reply({ source_address: source, recipes: [soup] }));
  await copyFromWebsite();
  await waitFor(() => expect(titleField().value).toBe("Carrot soup"));
  expect(screen.getByRole("status").textContent).toContain("Filled in from recipes.example.com");
  expect(saved).toEqual([]);

  fireEvent.click(screen.getByRole("button", { name: "Save recipe" }));
  await waitFor(() => expect(saved).toHaveLength(1));
  expect(saved[0]).toMatchObject({
    title: "Carrot soup", servings: 4, prep_time_minutes: 10, tags: ["soup"], visibility: "private",
    ingredients: [{ quantity: "2 cups", name: "carrots", notes: "sliced" }, { quantity: "1 l", name: "stock", notes: "" }],
    steps: [{ text: "Chop." }, { text: "Simmer." }],
    creator_attribution: { kind: "name_claim", name: "Ana Reyes" },
    source_address: source,
  });
});

it("asks which recipe is meant and says what to check", async () => {
  openForm(() => reply({ source_address: source, recipes: [
    soup,
    { ...soup, title: "Cookies", author: "", warnings: [{ code: "servings_unclear", detail: "12 cookies" }, { code: "only_total_time", detail: "75" }] },
  ] }));
  await copyFromWebsite();
  fireEvent.click(await screen.findByRole("button", { name: "Cookies" }));
  expect(titleField().value).toBe("Cookies");
  expect(screen.getByText("Check the servings. The page says “12 cookies”.")).toBeTruthy();
  expect(screen.getByText(/only a total time, 1 hr 15 min/)).toBeTruthy();
  expect(screen.getByLabelText<HTMLSelectElement>("Whose recipe is it?").value).toBe("unknown");
});

it("keeps what was typed when the person says no", async () => {
  const confirm = vi.fn(() => false);
  vi.stubGlobal("confirm", confirm);
  const saved = openForm(() => reply({ source_address: source, recipes: [soup] }));
  fireEvent.change(titleField(), { target: { value: "Mine" } });
  await copyFromWebsite();
  await waitFor(() => expect(confirm).toHaveBeenCalled());
  await screen.findByRole("button", { name: "Fill in" });
  expect(titleField().value).toBe("Mine");
  expect(screen.queryByText(/Filled in from/)).toBeNull();
  expect(saved).toEqual([]);
});

it("explains a website that refuses, and leaves the form usable", async () => {
  openForm(() => reply({ error: "page_refused" }, 422));
  await copyFromWebsite();
  expect((await screen.findByRole("alert")).textContent).toContain("doesn’t let other programs read its pages");
  expect(screen.getByRole<HTMLButtonElement>("button", { name: "Fill in" }).disabled).toBe(false);
  expect(titleField().value).toBe("");
});
