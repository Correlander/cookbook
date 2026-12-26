import type { MealPlanState } from "../../apiModels";

/** One tap, in the form the server takes it. */
export type MealPlanChange =
  | { action: "set_serve_at"; serve_at: number | null }
  | { action: "set_people"; people: number | null }
  | { action: "set_minutes"; entry_id: string; minutes: number }
  /** `from` is the step on screen. The server refuses if the dish has moved since. */
  | { action: "set_step"; entry_id: string; from: number | null; step: number | null }
  /** A null amount takes the tick away. */
  | { action: "set_bought"; items: { entry_id: string; key: string; amount: string | null }[] }
  | { action: "clear_steps" }
  | { action: "clear_bought" };

type DishPlan = MealPlanState["dishes"][string];

const NEW_DISH: DishPlan = { minutes: null, step: null, bought: {} };

/** Shows a tap at once, before the server has answered. */
export function applyChange(plan: MealPlanState, change: MealPlanChange): MealPlanState {
  const withDish = (state: MealPlanState, id: string, update: (dish: DishPlan) => DishPlan): MealPlanState =>
    ({ ...state, dishes: { ...state.dishes, [id]: update(state.dishes[id] ?? NEW_DISH) } });
  const everyDish = (update: Partial<DishPlan>): MealPlanState =>
    ({ ...plan, dishes: Object.fromEntries(Object.entries(plan.dishes).map(([id, dish]) => [id, { ...dish, ...update }])) });
  switch (change.action) {
    case "set_serve_at": return { ...plan, serve_at: change.serve_at };
    case "set_people": return { ...plan, people: change.people };
    case "set_minutes": return withDish(plan, change.entry_id, (dish) => ({ ...dish, minutes: change.minutes }));
    case "set_step": return withDish(plan, change.entry_id, (dish) => ({ ...dish, step: change.step }));
    case "clear_steps": return everyDish({ step: null });
    case "clear_bought": return everyDish({ bought: {} });
    case "set_bought": return change.items.reduce((state, item) => withDish(state, item.entry_id, (dish) => {
      const bought = { ...dish.bought };
      if (item.amount === null) delete bought[item.key];
      else bought[item.key] = item.amount;
      return { ...dish, bought };
    }), plan);
  }
}
