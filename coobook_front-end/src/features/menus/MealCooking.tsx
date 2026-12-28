import { useRef } from "react";
import { createPortal } from "react-dom";
import useKeepScreenOn from "../../useKeepScreenOn.ts";
import useModalFocus from "../../useModalFocus.ts";
import { stepTiming } from "../../steps.ts";
import type { MealDish } from "./MealPlan.tsx";
import { formatClock } from "./mealTiming.ts";

interface MealCookingProps {
  title: string;
  /** Earliest start first. */
  dishes: MealDish[];
  serveAt: number | null;
  now: number;
  steps: Record<string, number>;
  /** Null returns the dish to "not started". */
  onStep: (dishID: string, step: number | null) => void;
  /** Something to say about saving, or empty. */
  problem: string;
  onClose: () => void;
}

export default function MealCooking({ title, dishes, serveAt, now, steps, onStep, problem, onClose }: MealCookingProps) {
  const dialogRef = useRef<HTMLElement>(null);
  useModalFocus(dialogRef, onClose);
  useKeepScreenOn();
  const waiting = dishes.filter((dish) => steps[dish.id] === undefined);
  const due = waiting.filter((dish) => dish.startAt !== null && dish.startAt <= now);
  const next = waiting.find((dish) => dish.startAt !== null && dish.startAt > now);

  return createPortal(
    <div className="cooking-backdrop" role="presentation">
      <section ref={dialogRef} tabIndex={-1} className="cooking-mode" role="dialog" aria-modal="true" aria-labelledby="meal-cooking-title">
        <header className="cooking-mode__header">
          <div>
            <span className="eyebrow">{serveAt === null ? "Cooking" : `Eat at ${formatClock(serveAt, now)}`}</span>
            <h2 id="meal-cooking-title">{title}</h2>
          </div>
          <button className="icon-button" type="button" onClick={onClose} aria-label="Close cooking screen">×</button>
        </header>
        {problem && <p className="form-message" role="alert">{problem}</p>}
        <p className="meal-cooking__next" role="status">{nextAction(dishes, waiting, due, next, steps, now)}</p>
        <ol className="meal-cooking__dishes">
          {dishes.map((dish) => (
            <DishCard key={dish.id} dish={dish} now={now} step={steps[dish.id]} onStep={(step) => onStep(dish.id, step)} />
          ))}
        </ol>
      </section>
    </div>,
    document.body,
  );
}

function nextAction(dishes: MealDish[], waiting: MealDish[], due: MealDish[], next: MealDish | undefined, steps: Record<string, number>, now: number): string {
  if (due.length > 0) return `Start now: ${due.map((dish) => dish.name).join(", ")}`;
  if (next?.startAt) return `Next: start ${next.name} at ${formatClock(next.startAt, now)}`;
  if (waiting.length > 0) return "Start each dish when you’re ready.";
  return dishes.every((dish) => steps[dish.id] >= dish.steps.length) ? "Everything is ready. Time to eat." : "Every dish is started.";
}

function DishCard({ dish, now, step, onStep }: { dish: MealDish; now: number; step: number | undefined; onStep: (step: number | null) => void }) {
  const ready = step !== undefined && step >= dish.steps.length;
  const headingID = `meal-dish-${dish.id}`;
  return (
    <li className={`meal-dish${ready ? " is-ready" : ""}`} aria-labelledby={headingID}>
      <span className="eyebrow">
        {ready ? "Ready"
          : step !== undefined ? `Step ${step + 1} of ${dish.steps.length}`
            : dish.startAt === null ? "Not started"
              : dish.startAt <= now ? "Start now" : `Start at ${formatClock(dish.startAt, now)}`}
      </span>
      <h3 id={headingID}>{dish.name}</h3>
      {dish.note && <p>{dish.note}</p>}
      {step !== undefined && !ready && <p className="meal-dish__step">{dish.steps[step].text}</p>}
      {step !== undefined && !ready && stepTiming(dish.steps[step]) && <p>{stepTiming(dish.steps[step])}</p>}
      {ready && dish.servingNote && <p>{dish.servingNote}</p>}
      {dish.ingredients.length > 0 && !ready && (
        <details>
          <summary>Ingredients</summary>
          <ul>
            {dish.ingredients.map((item, index) => (
              <li key={`${item.name}-${index}`}>
                {[item.quantity, item.name].filter(Boolean).join(" ")}
                {item.notes && <small> — {item.notes}</small>}
              </li>
            ))}
          </ul>
        </details>
      )}
      <div className="cooking-controls">
        {step !== undefined && (
          <button className="button button--light" type="button" aria-label={`Go back in ${dish.name}`} onClick={() => onStep(step === 0 ? null : Math.min(step, dish.steps.length) - 1)}>Back</button>
        )}
        {!ready && (
          <button
            className="button button--green"
            type="button"
            aria-label={`${step === undefined ? "Start" : step === dish.steps.length - 1 ? "Finish" : "Next step for"} ${dish.name}`}
            onClick={() => onStep(step === undefined ? 0 : step + 1)}
          >
            {step === undefined ? "Start" : step === dish.steps.length - 1 ? "Finish" : "Next step"}
          </button>
        )}
      </div>
    </li>
  );
}
