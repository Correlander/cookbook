import type { RecipeStep } from "./apiModels";

export interface Step extends RecipeStep {
  id: string;
}

export function createStep(step: RecipeStep = { text: "" }): Step {
  return {
    id: globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random()}`,
    ...step,
  };
}

/** Drops empty steps and the IDs that only the editor uses. */
export function recipeSteps(steps: Step[]): RecipeStep[] {
  return steps
    .map(({ text, minutes, hands_off }) => ({
      text: text.trim(),
      ...(minutes ? { minutes } : {}),
      ...(hands_off ? { hands_off } : {}),
    }))
    .filter((step) => step.text);
}

export function formatMinutes(minutes: number): string {
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return [hours && `${hours} hr`, (rest || !hours) && `${rest} min`].filter(Boolean).join(" ");
}

/** "1 hr 30 min, hands-off", or empty when the recipe says neither. */
export function stepTiming(step: RecipeStep): string {
  return [step.minutes ? formatMinutes(step.minutes) : "", step.hands_off ? "hands-off" : ""].filter(Boolean).join(", ");
}

export function moveStep<T>(steps: T[], index: number, offset: number): T[] {
  const target = index + offset;
  if (
    index < 0 ||
    target < 0 ||
    index >= steps.length ||
    target >= steps.length
  )
    return steps;

  const ordered = [...steps];
  [ordered[index], ordered[target]] = [ordered[target], ordered[index]];
  return ordered;
}
