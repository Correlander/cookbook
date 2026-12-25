import test from "node:test";
import assert from "node:assert/strict";
import { createStep, moveStep, recipeSteps, stepTiming } from "./steps.ts";

test("moves a step without mutating the original list", () => {
  const steps = [{ id: "a" }, { id: "b" }, { id: "c" }];
  const reordered = moveStep(steps, 0, 1);

  assert.deepEqual(
    reordered.map((step) => step.id),
    ["b", "a", "c"],
  );
  assert.deepEqual(
    steps.map((step) => step.id),
    ["a", "b", "c"],
  );
});

test("leaves the list unchanged when a move would cross either boundary", () => {
  const steps = [{ id: "a" }, { id: "b" }];
  assert.equal(moveStep(steps, 0, -1), steps);
  assert.equal(moveStep(steps, 1, 1), steps);
});

test("keeps step times through the editor and drops empty steps", () => {
  const steps = [
    { text: "Season.", minutes: 10 },
    { text: "Roast.", minutes: 90, hands_off: true },
    { text: "Rest." },
  ];
  assert.deepEqual(recipeSteps([...steps.map((step) => createStep(step)), createStep()]), steps);
});

test("describes a step's time only when the recipe gives one", () => {
  assert.equal(stepTiming({ text: "Roast.", minutes: 90, hands_off: true }), "1 hr 30 min, hands-off");
  assert.equal(stepTiming({ text: "Chop.", minutes: 5 }), "5 min");
  assert.equal(stepTiming({ text: "Rest." }), "");
});
