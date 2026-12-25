import { expect, it } from "vitest";
import { busyMoments, clockValue, EMPTY_PLAN, nextClockTime, parseMealPlan, planDishes, stepMinutes } from "./mealTiming.ts";
import { formatMinutes } from "../../steps.ts";

const at = (day: number, hour: number, minute = 0) => new Date(2026, 11, day, hour, minute).getTime();

it("counts back from the meal and lists the earliest start first", () => {
  expect(planDishes([{ id: "salad", minutes: 15 }, { id: "bread", minutes: 0 }, { id: "chicken", minutes: 110 }], at(25, 18, 30))).toEqual([
    { id: "chicken", minutes: 110, startAt: at(25, 16, 40) },
    { id: "salad", minutes: 15, startAt: at(25, 18, 15) },
    { id: "bread", minutes: 0, startAt: null },
  ]);
});

it("keeps the menu order for dishes that start together", () => {
  expect(planDishes([{ id: "a", minutes: 20 }, { id: "b", minutes: 20 }], at(25, 18)).map((dish) => dish.id)).toEqual(["a", "b"]);
});

it("reads a clock time as its next occurrence", () => {
  expect(nextClockTime("18:30", at(25, 12))).toBe(at(25, 18, 30));
  expect(nextClockTime("00:15", at(25, 22))).toBe(at(26, 0, 15));
  expect(nextClockTime("", at(25, 12))).toBeNull();
  expect(nextClockTime("25:00", at(25, 12))).toBeNull();
  expect(clockValue(at(25, 8, 5))).toBe("08:05");
});

it("keeps a meal in progress past its serving time, then forgets it but not its settings", () => {
  const saved = { serveAt: at(25, 18, 30), people: 6, minutes: { a: 20 }, steps: { a: 1 }, bought: { onion: "2" } };
  expect(parseMealPlan(JSON.stringify(saved), at(25, 19))).toEqual(saved);
  expect(parseMealPlan(JSON.stringify(saved), at(26, 9))).toEqual({ ...saved, serveAt: null, steps: {}, bought: {} });
});

it("ignores damaged saved plans", () => {
  expect(parseMealPlan("{", 0)).toEqual(EMPTY_PLAN);
  expect(parseMealPlan(null, 0)).toEqual(EMPTY_PLAN);
  expect(parseMealPlan(JSON.stringify({ serveAt: "x", people: -1, minutes: { a: 0 }, steps: { a: "1" }, bought: { onion: 2 } }), 0)).toEqual(EMPTY_PLAN);
});

it("formats durations", () => {
  expect([15, 60, 110].map(formatMinutes)).toEqual(["15 min", "1 hr", "1 hr 50 min"]);
});

it("adds up step times only when every step has one", () => {
  expect(stepMinutes([{ text: "Chop.", minutes: 10 }, { text: "Bake.", minutes: 30, hands_off: true }])).toBe(40);
  expect(stepMinutes([{ text: "Chop.", minutes: 10 }, { text: "Bake." }])).toBe(0);
  expect(stepMinutes([])).toBe(0);
});

it("finds when dishes need the cook at once", () => {
  const potatoes = { name: "Potatoes", startAt: at(25, 17), steps: [{ text: "Cut.", minutes: 15 }, { text: "Roast.", minutes: 40, hands_off: true }, { text: "Drain.", minutes: 5 }] };
  const salad = { name: "Salad", startAt: at(25, 17, 45), steps: [{ text: "Wash.", minutes: 10 }, { text: "Dress.", minutes: 5 }] };
  const gravy = { name: "Gravy", startAt: at(25, 17, 58), steps: [{ text: "Whisk.", minutes: 2 }] };
  expect(busyMoments([potatoes, salad])).toEqual([{ from: at(25, 17, 55), to: at(25, 18), dishes: ["Potatoes", "Salad"] }]);
  expect(busyMoments([potatoes, salad, gravy])).toEqual([
    { from: at(25, 17, 55), to: at(25, 17, 58), dishes: ["Potatoes", "Salad"] },
    { from: at(25, 17, 58), to: at(25, 18), dishes: ["Potatoes", "Salad", "Gravy"] },
  ]);
  // One dish ending as the next begins is not a clash.
  expect(busyMoments([salad, { ...gravy, startAt: at(25, 18) }])).toEqual([]);
});

it("joins back-to-back steps into one busy moment", () => {
  const soup = { name: "Soup", startAt: at(25, 17), steps: [{ text: "Chop.", minutes: 5 }, { text: "Stir.", minutes: 5 }] };
  expect(busyMoments([soup, { ...soup, name: "Sauce" }])).toEqual([{ from: at(25, 17), to: at(25, 17, 10), dishes: ["Soup", "Sauce"] }]);
});
