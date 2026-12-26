import type { RecipeStep } from "../../apiModels";

export const MAX_DISH_MINUTES = 2880;

export interface DishTiming {
  id: string;
  minutes: number;
}

export interface PlannedDish extends DishTiming {
  /** Null until the dish has a time. */
  startAt: number | null;
}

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
    const to = edges[index + 1];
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
