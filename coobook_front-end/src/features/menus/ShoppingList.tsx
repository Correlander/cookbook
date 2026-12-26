import { useRef, useState } from "react";
import { createPortal } from "react-dom";
import type { MealPlanState } from "../../apiModels";
import useModalFocus from "../../useModalFocus.ts";
import type { MealPlanChange } from "./mealPlanChanges.ts";
import { shoppingText } from "./shoppingItems.ts";
import type { ShoppingItem } from "./shoppingItems.ts";

interface ShoppingListProps {
  title: string;
  people: number | null;
  items: ShoppingItem[];
  /** What everyone has bought so far, by dish. */
  dishes: MealPlanState["dishes"];
  /** Dishes whose ingredients are missing from the list. */
  missing: string[];
  /** Dishes whose recipe doesn't say how many it serves. */
  unscaled: string[];
  onChange: (change: MealPlanChange) => void;
  /** Something to say about saving, or empty. */
  problem: string;
  onClose: () => void;
}

export default function ShoppingList({ title, people, items, dishes, missing, unscaled, onChange, problem, onClose }: ShoppingListProps) {
  const dialogRef = useRef<HTMLElement>(null);
  const [notice, setNotice] = useState("");
  useModalFocus(dialogRef, onClose);
  // A tick stands for the amount bought, so it goes away when the meal needs a different amount.
  const isBought = (item: ShoppingItem) => item.parts.every(({ dishID, amount }) => dishes[dishID]?.bought[item.key] === amount);
  const left = items.filter((item) => !isBought(item));

  function toggle(item: ShoppingItem) {
    const untick = isBought(item);
    onChange({ action: "set_bought", items: item.parts.map(({ dishID, amount }) => ({ entry_id: dishID, key: item.key, amount: untick ? null : amount })) });
  }

  async function copy() {
    try {
      await navigator.clipboard.writeText(shoppingText(title, left));
      setNotice("Copied what’s left to buy.");
    } catch {
      setNotice("Your browser didn’t allow copying.");
    }
  }

  return createPortal(
    <div className="cooking-backdrop" role="presentation">
      <section ref={dialogRef} tabIndex={-1} className="cooking-mode" role="dialog" aria-modal="true" aria-labelledby="shopping-list-title">
        <header className="cooking-mode__header">
          <div>
            <span className="eyebrow">{people ? `Shopping list for ${people}` : "Shopping list, amounts as written"}</span>
            <h2 id="shopping-list-title">{title}</h2>
          </div>
          <button className="icon-button" type="button" onClick={onClose} aria-label="Close shopping list">×</button>
        </header>
        {problem && <p className="form-message" role="alert">{problem}</p>}
        {missing.length > 0 && <p className="meal-plan__late">Not on this list: {missing.join(", ")}.</p>}
        {unscaled.length > 0 && <p className="meal-plan__late">Amounts for {unscaled.join(", ")} stay as written, because the recipe doesn’t say how many it serves.</p>}
        {items.length === 0 ? <p>These recipes have no ingredients.</p> : (
          <>
            <p>{left.length === 0 ? "You have everything." : `${left.length} of ${items.length} left to buy`}</p>
            <ul className="cooking-ingredients shopping-list">
              {items.map((item) => (
                <li key={item.key}>
                  <label>
                    <input type="checkbox" checked={isBought(item)} onChange={() => toggle(item)} />
                    <span className={isBought(item) ? "is-checked" : ""}>
                      {[item.amount, item.name].filter(Boolean).join(" ")}
                      <small>{item.uses.join(", ")}</small>
                    </span>
                  </label>
                </li>
              ))}
            </ul>
            <div className="course-actions">
              <button className="button button--green" type="button" disabled={left.length === 0} onClick={() => void copy()}>Copy list</button>
              {left.length < items.length && <button className="text-link" type="button" onClick={() => onChange({ action: "clear_bought" })}>Untick all</button>}
            </div>
          </>
        )}
        <p role="status">{notice}</p>
      </section>
    </div>,
    document.body,
  );
}
