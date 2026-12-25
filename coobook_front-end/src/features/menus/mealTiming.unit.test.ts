import { expect, it } from "vitest";
import { clockValue, EMPTY_PLAN, formatMinutes, nextClockTime, parseMealPlan, planDishes } from "./mealTiming.ts";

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
  const saved = { serveAt: at(25, 18, 30), people: 6, minutes: { a: 20 }, steps: { a: 1 } };
  expect(parseMealPlan(JSON.stringify(saved), at(25, 19))).toEqual(saved);
  expect(parseMealPlan(JSON.stringify(saved), at(26, 9))).toEqual({ ...saved, serveAt: null, steps: {} });
});

it("ignores damaged saved plans", () => {
  expect(parseMealPlan("{", 0)).toEqual(EMPTY_PLAN);
  expect(parseMealPlan(null, 0)).toEqual(EMPTY_PLAN);
  expect(parseMealPlan(JSON.stringify({ serveAt: "x", people: -1, minutes: { a: 0 }, steps: { a: "1" } }), 0)).toEqual(EMPTY_PLAN);
});

it("formats durations", () => {
  expect([15, 60, 110].map(formatMinutes)).toEqual(["15 min", "1 hr", "1 hr 50 min"]);
});
