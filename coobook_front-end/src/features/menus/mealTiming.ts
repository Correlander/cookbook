import type { RecipeStep } from "../../apiModels";

/** A saved plan older than this belongs to a previous meal. */
const FINISHED_MEAL_AGE_MS = 6 * 60 * 60 * 1000;
export const MAX_DISH_MINUTES = 2880;

export interface MealPlanState {
  /** Exact moment to eat, so the plan does not jump to tomorrow while cooking. */
  serveAt: number | null;
  people: number | null;
  /** Minutes entered for dishes whose recipe has no times, by menu entry ID. */
  minutes: Record<string, number>;
  /** Current step by menu entry ID. The step count itself means the dish is ready. */
  steps: Record<string, number>;
  /** Amount already bought, by shopping list item. */
  bought: Record<string, string>;
}

export interface DishTiming {
  id: string;
  minutes: number;
}

export interface PlannedDish extends DishTiming {
  /** Null until the dish has a time. */
  startAt: number | null;
}

export const EMPTY_PLAN: MealPlanState = { serveAt: null, people: null, minutes: {}, steps: {}, bought: {} };

/** The next time the clock shows the given "HH:MM", or null when it is not a time. */
export function nextClockTime(value: string, now: number): number | null {
  const match = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(value);
  if (!match) return null;
  const date = new Date(now);
  date.setHours(Number(match[1]), Number(match[2]), 0, 0);
  if (date.getTime() <= now) date.setDate(date.getDate() + 1);
  return date.getTime();
}

export function clockValue(at: number | null): string {
  if (at === null) return "";
  const date = new Date(at);
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

/** Count back from the meal so every dish finishes together, earliest start first. */
export function planDishes(dishes: DishTiming[], serveAt: number): PlannedDish[] {
  return dishes
    .map((dish) => ({ ...dish, startAt: dish.minutes > 0 ? serveAt - dish.minutes * 60_000 : null }))
    .sort((a, b) => (a.startAt ?? Infinity) === (b.startAt ?? Infinity) ? 0 : (a.startAt ?? Infinity) - (b.startAt ?? Infinity));
}

/** The whole time the steps take, or 0 while any step has no minutes. */
export function stepMinutes(steps: RecipeStep[]): number {
  return steps.every((step) => step.minutes) ? steps.reduce((total, step) => total + step.minutes!, 0) : 0;
}

export interface BusyMoment {
  from: number;
  to: number;
  /** Names of the dishes that all need the cook during this time. */
  dishes: string[];
}

/** Finds when two or more dishes need the cook at once. Each dish must have minutes on every step. */
export function busyMoments(dishes: { name: string; startAt: number; steps: RecipeStep[] }[]): BusyMoment[] {
  const handsOn = dishes.flatMap(({ name, startAt, steps }, dish) => {
    let from = startAt;
    return steps.map((step) => {
      const to = from + step.minutes! * 60_000;
      const time = { dish, name, from, to, handsOff: step.hands_off };
      from = to;
      return time;
    }).filter((time) => !time.handsOff);
  });
  const edges = [...new Set(handsOn.flatMap(({ from, to }) => [from, to]))].sort((a, b) => a - b);
  const moments: (BusyMoment & { key: string })[] = [];
  edges.slice(0, -1).forEach((from, index) => {
    const to = edges[index + 1]!;
    const busy = handsOn.filter((time) => time.from <= from && time.to >= to);
    if (busy.length < 2) return;
    const key = busy.map((time) => time.dish).join();
    const last = moments.at(-1);
    if (last?.key === key && last.to === from) last.to = to;
    else moments.push({ from, to, key, dishes: busy.map((time) => time.name) });
  });
  return moments.map(({ from, to, dishes: names }) => ({ from, to, dishes: names }));
}

export function formatClock(at: number, now: number): string {
  const sameDay = new Date(at).toDateString() === new Date(now).toDateString();
  return new Intl.DateTimeFormat(undefined, {
    hour: "numeric",
    minute: "2-digit",
    ...(sameDay ? {} : { weekday: "short" }),
  }).format(at);
}

export function mealPlanKey(actorID: string, menuID: string): string {
  return `cookbook:meal-plan:${actorID}:${menuID}`;
}

function countRecord(value: unknown, minimum: number): Record<string, number> {
  if (!value || typeof value !== "object") return {};
  return Object.fromEntries(
    Object.entries(value).filter((entry): entry is [string, number] => Number.isInteger(entry[1]) && Number(entry[1]) >= minimum),
  );
}

function textRecord(value: unknown): Record<string, string> {
  if (!value || typeof value !== "object") return {};
  return Object.fromEntries(Object.entries(value).filter((entry): entry is [string, string] => typeof entry[1] === "string"));
}

export function parseMealPlan(raw: string | null, now: number): MealPlanState {
  let value: unknown;
  try {
    value = JSON.parse(raw ?? "null");
  } catch {
    return EMPTY_PLAN;
  }
  if (!value || typeof value !== "object") return EMPTY_PLAN;
  const saved = value as Partial<Record<keyof MealPlanState, unknown>>;
  const plan = {
    serveAt: typeof saved.serveAt === "number" && Number.isFinite(saved.serveAt) ? saved.serveAt : null,
    people: typeof saved.people === "number" && Number.isInteger(saved.people) && saved.people > 0 ? saved.people : null,
    minutes: countRecord(saved.minutes, 1),
    steps: countRecord(saved.steps, 0),
    bought: textRecord(saved.bought),
  };
  return plan.serveAt !== null && now - plan.serveAt > FINISHED_MEAL_AGE_MS
    ? { ...plan, serveAt: null, steps: {}, bought: {} }
    : plan;
}

// Storage can be blocked or full. The plan then lasts until the page closes.
export function loadMealPlan(key: string): MealPlanState {
  try {
    return parseMealPlan(window.localStorage.getItem(key), Date.now());
  } catch {
    return EMPTY_PLAN;
  }
}

export function saveMealPlan(key: string, plan: MealPlanState): void {
  try {
    window.localStorage.setItem(key, JSON.stringify(plan));
  } catch {
    // See loadMealPlan.
  }
}

export function forgetMealPlan(key: string): void {
  try {
    window.localStorage.removeItem(key);
  } catch {
    // See loadMealPlan.
  }
}
