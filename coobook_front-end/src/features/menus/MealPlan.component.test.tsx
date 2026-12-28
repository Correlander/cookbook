import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { MealPlanState, MenuEntryView, Recipe } from "../../apiModels";
import MealPlan from "./MealPlan.tsx";
import { applyChange } from "./mealPlanChanges.ts";
import type { MealPlanChange } from "./mealPlanChanges.ts";
import { sampleRecipe } from "../../test/samples.ts";

const recipes: Record<string, Partial<Recipe>> = {
  chicken: { id: "chicken", title: "Roast chicken", servings: 4, prep_time_minutes: 20, cook_time_minutes: 90, ingredients: [{ name: "chicken thighs", quantity: "8" }], steps: [{ text: "Season it." }, { text: "Roast it." }] },
  salad: { id: "salad", title: "Salad", servings: 0, prep_time_minutes: 15, cook_time_minutes: 0, ingredients: [{ name: "lettuce", quantity: "1" }], steps: [{ text: "Toss it." }] },
  greens: { id: "greens", title: "Greens", servings: 2, prep_time_minutes: 5, cook_time_minutes: 5, ingredients: [], steps: [{ text: "Trim.", minutes: 10 }, { text: "Fry.", minutes: 5 }] },
  steak: { id: "steak", title: "Steak", servings: 2, prep_time_minutes: 0, cook_time_minutes: 0, ingredients: [], steps: [{ text: "Sear.", minutes: 8 }, { text: "Rest.", minutes: 7, hands_off: true }] },
  bread: { id: "bread", title: "Bread", servings: 0, prep_time_minutes: 0, cook_time_minutes: 0, ingredients: [], steps: [] },
};

function entry(id: string, position: number): MenuEntryView {
  return { id: `entry-${id}`, position, label: "", note: "", serving_note: "", available: true, recipe: { id, title: id } };
}

const menuID = "a".repeat(32);
let failing: Set<string>;
/** The plan as the server holds it, shared by every phone. */
let shared: MealPlanState;
/** What the server says to the next change instead of saving it. */
let refusal: Response | Error | null;
/** The menu was deleted on another phone. */
let gone: boolean;
const onMenuChanged = vi.fn();

beforeEach(() => {
  failing = new Set();
  shared = { serve_at: null, people: null, dishes: {}, menu_version: 1 };
  refusal = null;
  gone = false;
  onMenuChanged.mockClear();
  vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
  vi.setSystemTime(new Date(2026, 11, 25, 12, 0));
  vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input) === `/api/menus/${menuID}/plan`) {
      if (gone) return Promise.resolve(new Response(JSON.stringify({ error: "not_found" }), { status: 404 }));
      if (init?.method === "PATCH") {
        const answer = refusal;
        refusal = null;
        if (answer instanceof Error) return Promise.reject(answer);
        if (answer) return Promise.resolve(answer);
        shared = applyChange(shared, JSON.parse(init.body as string) as MealPlanChange);
      }
      return Promise.resolve(new Response(JSON.stringify(shared)));
    }
    const id = String(input).split("/").at(-1)!;
    return Promise.resolve(failing.has(id) ? new Response("{}", { status: 500 }) : new Response(JSON.stringify(sampleRecipe(recipes[id]))));
  }));
});
/** Someone comes back to the page, which asks for the latest plan at once. */
const lookAgain = () => act(async () => { document.dispatchEvent(new Event("visibilitychange")); await Promise.resolve(); });
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); });

function plan(entries: MenuEntryView[]) {
  return render(<MealPlan menuID={menuID} menuVersion={1} onMenuChanged={onMenuChanged} title="Sunday dinner" entries={entries} />);
}

/** These buttons are on screen but disabled until the recipes load, and a click before then does nothing. */
const readyButton = (name: string) => waitFor(() => {
  const button = screen.getByRole<HTMLButtonElement>("button", { name });
  expect(button.disabled).toBe(false);
  return button;
});
const startList = () => within(screen.getByRole("list", { name: "When to start each dish" })).getAllByRole("listitem").map((item) => item.textContent?.replaceAll("\u202f", " "));
const cookingStatus = () => within(screen.getByRole("dialog")).getByRole("status").textContent?.replaceAll("\u202f", " ");

it("shows other people’s taps and keeps this person’s", async () => {
  plan([entry("chicken", 0), entry("salad", 1)]);
  fireEvent.click(await readyButton("Start cooking"));
  fireEvent.click(screen.getByRole("button", { name: "Start Salad" }));
  await vi.waitFor(() => expect(shared.dishes["entry-salad"]?.step).toBe(0));

  shared = applyChange(shared, { action: "set_step", entry_id: "entry-chicken", from: null, step: 1 });
  await lookAgain();
  expect(await screen.findByText("Roast it.")).toBeTruthy();
  expect(screen.getByText("Toss it.")).toBeTruthy();
});

it("goes back to what the server has when a tap can’t be saved, and says so", async () => {
  plan([entry("chicken", 0)]);
  fireEvent.click(await readyButton("Start cooking"));
  refusal = new TypeError("Failed to fetch");
  fireEvent.click(screen.getByRole("button", { name: "Start Roast chicken" }));
  expect((await screen.findByRole("alert")).textContent).toBe("That wasn’t saved. Check your connection and try again.");
  expect(screen.getByRole("button", { name: "Start Roast chicken" })).toBeTruthy();

  // Someone else has already moved it.
  shared = applyChange(shared, { action: "set_step", entry_id: "entry-chicken", from: null, step: 1 });
  refusal = new Response(JSON.stringify({ error: "meal_plan_changed" }), { status: 409 });
  fireEvent.click(screen.getByRole("button", { name: "Start Roast chicken" }));
  expect(await screen.findByText("Roast it.")).toBeTruthy();
  expect(screen.getByRole("alert").textContent).toContain("Someone else just moved this dish.");
});

it("asks for the menu again when its dishes changed", async () => {
  shared.menu_version = 2;
  plan([entry("chicken", 0)]);
  await vi.waitFor(() => expect(onMenuChanged).toHaveBeenCalledTimes(1));
  // The page still has the old dishes, so the next answer asks again.
  await lookAgain();
  await vi.waitFor(() => expect(onMenuChanged).toHaveBeenCalledTimes(2));
});

it("says when the menu is gone, rather than blaming the connection", async () => {
  plan([entry("chicken", 0)]);
  await readyButton("Start cooking");
  gone = true;
  await lookAgain();
  expect((await screen.findByRole("alert")).textContent).toBe("This menu is unavailable.");
});

it("orders dishes by start time and asks for a time the recipe lacks", async () => {
  plan([entry("salad", 0), entry("chicken", 1), entry("bread", 2)]);
  const minutes = await screen.findByLabelText("Bread (minutes)");
  fireEvent.change(screen.getByLabelText("Eat at"), { target: { value: "18:30" } });
  expect(startList()).toEqual(["4:40 PMRoast chicken1 hr 50 min", "6:15 PMSalad15 min", "Needs a timeBread", "6:30 PMEat"]);
  fireEvent.change(minutes, { target: { value: "45" } });
  fireEvent.blur(minutes);
  expect(startList()[1]).toBe("5:45 PMBread45 min");
  expect(screen.getByLabelText("Bread (minutes)")).toBe(minutes);
});

it("cooks every dish on one screen, scales amounts, and resumes after a reload", async () => {
  const entries = [entry("salad", 0), entry("chicken", 1)];
  const view = plan(entries);
  await readyButton("Start cooking");
  fireEvent.change(screen.getByLabelText("Eat at"), { target: { value: "18:30" } });
  fireEvent.change(screen.getByLabelText("People"), { target: { value: "6" } });
  expect(await screen.findByText(/^Salad: amounts stay as written/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Start cooking" }));
  expect(cookingStatus()).toBe("Next: start Roast chicken at 4:40 PM");
  expect(screen.getByText("12 chicken thighs")).toBeTruthy();

  vi.setSystemTime(new Date(2026, 11, 25, 16, 40));
  act(() => { vi.advanceTimersByTime(10_000); });
  expect(cookingStatus()).toBe("Start now: Roast chicken");
  fireEvent.click(screen.getByRole("button", { name: "Start Roast chicken" }));
  expect(screen.getByText("Season it.")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Next step for Roast chicken" }));
  await vi.waitFor(() => expect(shared.dishes["entry-chicken"]?.step).toBe(1));

  view.unmount();
  vi.setSystemTime(new Date(2026, 11, 25, 18, 35));
  plan(entries);
  fireEvent.click(await readyButton("Continue cooking"));
  expect(screen.getByText("Roast it.")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Finish Roast chicken" }));
  fireEvent.click(screen.getByRole("button", { name: "Start Salad" }));
  fireEvent.click(screen.getByRole("button", { name: "Finish Salad" }));
  expect(cookingStatus()).toBe("Everything is ready. Time to eat.");
  fireEvent.click(screen.getByRole("button", { name: "Go back in Salad" }));
  expect(screen.getByText("Toss it.")).toBeTruthy();
});

it("offers the earliest possible meal when it is already too late", async () => {
  plan([entry("chicken", 0)]);
  await readyButton("Start cooking");
  fireEvent.change(screen.getByLabelText("Eat at"), { target: { value: "13:00" } });
  expect(screen.getByText(/There isn’t enough time to eat at 1:00/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /Eat at 1:50/ }));
  expect(screen.queryByText(/There isn’t enough time/)).toBeNull();
});

it("says which recipes are left out and retries a failed load", async () => {
  failing.add("salad");
  plan([entry("chicken", 0), entry("salad", 1), { id: "gone", position: 2, label: "", note: "", serving_note: "", available: false }]);
  expect((await screen.findByRole("alert")).textContent).toContain("Could not load salad.");
  expect(screen.getByText(/One recipe is not available to you/)).toBeTruthy();
  failing.clear();
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  await vi.waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
});

it("warns when two dishes need the cook at once, using step times", async () => {
  plan([entry("greens", 0), entry("steak", 1), entry("salad", 2)]);
  await readyButton("Start cooking");
  fireEvent.change(screen.getByLabelText("Eat at"), { target: { value: "18:30" } });
  expect(startList().slice(0, 2)).toEqual(["6:15 PMGreens15 min", "6:15 PMSteak15 min"]);
  expect(screen.getByText(/ to .*: Greens and Steak$/).textContent?.replaceAll("\u202f", " ")).toBe("6:15 PM to 6:23 PM: Greens and Steak");
  expect(screen.getByText("To see when two dishes need you at once, add minutes to every step of Salad.")).toBeTruthy();
});

it("keeps shopping ticks after a reload until the amount changes, and copies what is left", async () => {
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const view = plan([entry("chicken", 0), entry("salad", 1)]);
  fireEvent.click(await readyButton("Shopping list"));
  await vi.waitFor(() => expect(screen.getByRole("dialog")).toBeTruthy());
  fireEvent.click(screen.getByRole("checkbox", { name: /8 chicken thighs/ }));
  expect(screen.getByText("1 of 2 left to buy")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Copy list" }));
  expect(await screen.findByText("Copied what’s left to buy.")).toBeTruthy();
  expect(writeText).toHaveBeenCalledWith("Sunday dinner\n- 1 lettuce");

  view.unmount();
  plan([entry("chicken", 0), entry("salad", 1)]);
  await vi.waitFor(() => expect(screen.getByRole<HTMLButtonElement>("button", { name: "Shopping list" }).disabled).toBe(false));
  fireEvent.click(screen.getByRole("button", { name: "Shopping list" }));
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: /8 chicken thighs/ }).checked).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Close shopping list" }));
  fireEvent.change(screen.getByLabelText("People"), { target: { value: "6" } });
  fireEvent.click(screen.getByRole("button", { name: "Shopping list" }));
  expect(screen.getByRole<HTMLInputElement>("checkbox", { name: /12 chicken thighs/ }).checked).toBe(false);
  expect(within(screen.getByRole("dialog")).getByText(/^Amounts for Salad stay as written/)).toBeTruthy();
});

it("says which dishes the shopping list leaves out", async () => {
  failing.add("salad");
  render(<MealPlan menuID={menuID} menuVersion={1} onMenuChanged={onMenuChanged} title="Sunday dinner" entries={[entry("chicken", 0), entry("salad", 1)]} startShopping />);
  expect((await screen.findByText(/^Not on this list/)).textContent).toBe("Not on this list: salad.");
});
