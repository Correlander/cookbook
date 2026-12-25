import { useEffect, useState } from "react";
import type { MenuEntry, MenuEntryView, RecipeIngredient, RecipeStep } from "../../apiModels";
import { scaleQuantity } from "../../quantity.ts";
import { formatMinutes } from "../../steps.ts";
import { fetchRecipeDetail } from "../recipes/recipeDetailApi.ts";
import type { RecipeDetailRead } from "../recipes/recipeDetailApi.ts";
import MealCooking from "./MealCooking.tsx";
import {
  busyMoments,
  clockValue,
  formatClock,
  loadMealPlan,
  MAX_DISH_MINUTES,
  mealPlanKey,
  nextClockTime,
  planDishes,
  saveMealPlan,
  stepMinutes,
} from "./mealTiming.ts";
import type { MealPlanState } from "./mealTiming.ts";
import ShoppingList from "./ShoppingList.tsx";
import { shoppingList } from "./shoppingItems.ts";

interface MealPlanProps {
  actorID: string;
  menuID: string;
  title: string;
  entries: MenuEntryView[];
  /** Open the shopping list as soon as the recipes load. */
  startShopping?: boolean;
}

export interface MealDish {
  id: string;
  name: string;
  minutes: number;
  startAt: number | null;
  ingredients: RecipeIngredient[];
  steps: RecipeStep[];
  note: string;
  servingNote: string;
  scaled: boolean;
}

type LoadedRecipe = RecipeDetailRead | "failed";

export default function MealPlan({ actorID, menuID, title, entries, startShopping = false }: MealPlanProps) {
  const key = mealPlanKey(actorID, menuID);
  const [plan, setPlan] = useState<MealPlanState>(() => loadMealPlan(key));
  const [recipes, setRecipes] = useState<Record<string, LoadedRecipe>>({});
  const [attempt, setAttempt] = useState(0);
  const [now, setNow] = useState(() => Date.now());
  const [cooking, setCooking] = useState(false);
  const [shopping, setShopping] = useState(startShopping);

  const available = entries.filter((entry): entry is MenuEntry => entry.available);
  const recipeIDs = [...new Set(available.map((entry) => entry.recipe.id))].sort().join(",");

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 10_000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    let active = true;
    const ids = recipeIDs ? recipeIDs.split(",") : [];
    void Promise.all(
      ids.map((id) =>
        fetchRecipeDetail(id, true).then(
          (recipe): [string, LoadedRecipe] => [id, recipe],
          (): [string, LoadedRecipe] => [id, "failed"],
        ),
      ),
    ).then((loaded) => {
      if (active) setRecipes(Object.fromEntries(loaded));
    });
    return () => {
      active = false;
    };
  }, [recipeIDs, attempt]);

  function change(update: Partial<MealPlanState>) {
    const next = { ...plan, ...update };
    setPlan(next);
    saveMealPlan(key, next);
  }

  const loading = available.some((entry) => !recipes[entry.recipe.id]);
  const failed = available.filter((entry) => recipes[entry.recipe.id] === "failed");
  const unavailableCount = entries.length - available.length;

  const dishes = available.flatMap((entry) => {
    const recipe = recipes[entry.recipe.id];
    if (!recipe || recipe === "failed") return [];
    const timedSteps = stepMinutes(recipe.steps || []);
    const recipeMinutes = timedSteps || (recipe.prep_time_minutes || 0) + (recipe.cook_time_minutes || 0);
    const factor = plan.people && recipe.servings > 0 ? plan.people / recipe.servings : 1;
    return [{
      id: entry.id,
      name: entry.label || recipe.title,
      recipe,
      stepsTimed: timedSteps > 0,
      needsMinutes: recipeMinutes === 0,
      minutes: recipeMinutes || plan.minutes[entry.id] || 0,
      ingredients: (recipe.ingredients || []).map((item) => ({ ...item, quantity: scaleQuantity(item.quantity ?? "", factor) })),
      steps: recipe.steps?.length ? recipe.steps : [{ text: "This recipe has no written steps." }],
      note: entry.note,
      servingNote: entry.serving_note,
      scaled: !plan.people || recipe.servings > 0,
    }];
  });
  const starts = planDishes(dishes, plan.serveAt ?? 0);
  const planned = starts.map(({ id, startAt }) => ({
    ...dishes.find((dish) => dish.id === id)!,
    startAt: plan.serveAt === null ? null : startAt,
  }));
  const busy = busyMoments(planned.flatMap(({ name, startAt, steps, stepsTimed }) => startAt !== null && stepsTimed ? [{ name, startAt, steps }] : []));
  const unchecked = dishes.filter((dish) => !dish.stepsTimed);
  const untimed = dishes.filter((dish) => dish.needsMinutes);
  const unscaled = dishes.filter((dish) => !dish.scaled);
  const longest = Math.max(0, ...dishes.map((dish) => dish.minutes));
  const started = Object.keys(plan.steps).length > 0;
  const earliest = Math.ceil((now + longest * 60_000) / 60_000) * 60_000;
  const tooLate = plan.serveAt !== null && !started && now > plan.serveAt - longest * 60_000;

  return (
    <section className="meal-plan" aria-labelledby="meal-plan-heading">
      <h2 id="meal-plan-heading">Cook this meal</h2>
      <div className="meal-plan__inputs">
        <label>
          Eat at
          <input
            type="time"
            value={clockValue(plan.serveAt)}
            onChange={(event) => change({ serveAt: nextClockTime(event.target.value, Date.now()) })}
          />
        </label>
        <label>
          People
          <input
            type="number"
            min="1"
            max="1000"
            inputMode="numeric"
            placeholder="As written"
            value={plan.people ?? ""}
            onChange={(event) => change({ people: wholeNumber(event.target.value, 1000) })}
          />
        </label>
      </div>
      {loading && <p role="status">Loading recipe times…</p>}
      {failed.length > 0 && (
        <p className="form-message" role="alert">
          Could not load {failed.map((entry) => entry.label || entry.recipe.title).join(", ")}.{" "}
          <button className="text-link" type="button" onClick={() => setAttempt((value) => value + 1)}>Try again</button>
        </p>
      )}
      {unavailableCount > 0 && (
        <p>{unavailableCount === 1 ? "One recipe is" : `${unavailableCount} recipes are`} no longer available to you, so the plan leaves {unavailableCount === 1 ? "it" : "them"} out.</p>
      )}
      {untimed.length > 0 && (
        <fieldset className="meal-plan__missing">
          <legend>How long do these take?</legend>
          <p>Their recipes have no prep or cook time. What you enter here is only for this meal plan.</p>
          {untimed.map((dish) => (
            <MinutesField
              key={dish.id}
              name={dish.name}
              value={plan.minutes[dish.id]}
              onSave={(minutes) => change({ minutes: { ...plan.minutes, [dish.id]: minutes } })}
            />
          ))}
        </fieldset>
      )}
      {plan.serveAt === null ? (
        <p>Choose when you want to eat to see when to start each dish.</p>
      ) : (
        <>
          {tooLate && (
            <p className="meal-plan__late">
              There isn’t enough time to eat at {formatClock(plan.serveAt, now)}.{" "}
              <button className="text-link" type="button" onClick={() => change({ serveAt: earliest })}>Eat at {formatClock(earliest, now)} instead</button>
            </p>
          )}
          <ol className="meal-plan__starts" aria-label="When to start each dish">
            {planned.map((dish) => (
              <li key={dish.id}>
                <strong>{dish.startAt === null ? "Needs a time" : formatClock(dish.startAt, now)}</strong>
                <span>{dish.name}</span>
                {dish.minutes > 0 && <small>{formatMinutes(dish.minutes)}</small>}
              </li>
            ))}
            {dishes.length > 0 && <li className="meal-plan__serve"><strong>{formatClock(plan.serveAt, now)}</strong><span>Eat</span></li>}
          </ol>
          {busy.length > 0 && (
            <div className="meal-plan__late">
              <p>You’ll be needed in more than one place:</p>
              <ul>
                {busy.map((moment) => (
                  <li key={moment.from}>{formatClock(moment.from, now)} to {formatClock(moment.to, now)}: {moment.dishes.join(" and ")}</li>
                ))}
              </ul>
              <p>Get a helper, or start one of them early.</p>
            </div>
          )}
          {dishes.length > 1 && unchecked.length > 0 && (
            <p>To see when two dishes need you at once, add minutes to every step of {unchecked.map((dish) => dish.name).join(", ")}.</p>
          )}
        </>
      )}
      {unscaled.length > 0 && (
        <p>{unscaled.map((dish) => dish.name).join(", ")}: amounts stay as written, because the recipe doesn’t say how many it serves.</p>
      )}
      <div className="course-actions">
        <button className="button button--green" type="button" disabled={loading || dishes.length === 0} onClick={() => { setNow(Date.now()); setCooking(true); }}>
          {started ? "Continue cooking" : "Start cooking"}
        </button>
        <button className="button button--light" type="button" disabled={loading || dishes.length === 0} onClick={() => setShopping(true)}>Shopping list</button>
        {started && <button className="text-link" type="button" onClick={() => change({ steps: {} })}>Start over</button>}
      </div>
      {shopping && !loading && (
        <ShoppingList
          title={title}
          people={plan.people}
          items={shoppingList(dishes)}
          bought={plan.bought}
          missing={[
            ...failed.map((entry) => entry.label || entry.recipe.title),
            ...entries.filter((entry) => !entry.available).map((entry) => entry.label || "a recipe you can’t open"),
          ]}
          unscaled={unscaled.map((dish) => dish.name)}
          onBought={(bought) => change({ bought })}
          onClose={() => setShopping(false)}
        />
      )}
      {cooking && (
        <MealCooking
          title={title}
          dishes={planned}
          serveAt={plan.serveAt}
          now={now}
          steps={plan.steps}
          onStep={(id, step) => {
            const steps = { ...plan.steps };
            if (step === null) delete steps[id];
            else steps[id] = step;
            change({ steps });
          }}
          onClose={() => setCooking(false)}
        />
      )}
    </section>
  );
}

function wholeNumber(value: string, maximum: number): number | null {
  const number = Number(value);
  return Number.isInteger(number) && number > 0 && number <= maximum ? number : null;
}

/** Saves when the person leaves the field, so the field stays put while they type. */
function MinutesField({ name, value, onSave }: { name: string; value: number | undefined; onSave: (minutes: number) => void }) {
  const [draft, setDraft] = useState(value ? String(value) : "");
  return (
    <label>
      {name} (minutes)
      <input
        type="number"
        min="1"
        max={MAX_DISH_MINUTES}
        inputMode="numeric"
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={() => {
          const minutes = wholeNumber(draft, MAX_DISH_MINUTES);
          if (minutes) onSave(minutes);
        }}
      />
    </label>
  );
}
