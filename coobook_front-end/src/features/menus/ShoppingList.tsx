import { useRef, useState } from "react";
import { createPortal } from "react-dom";
import useModalFocus from "../../useModalFocus.ts";
import { shoppingText } from "./shoppingItems.ts";
import type { ShoppingItem } from "./shoppingItems.ts";

interface ShoppingListProps {
  title: string;
  people: number | null;
  items: ShoppingItem[];
  /** Amount already bought, by item key. */
  bought: Record<string, string>;
  /** Dishes whose ingredients are missing from the list. */
  missing: string[];
  /** Dishes whose recipe doesn't say how many it serves. */
  unscaled: string[];
  onBought: (bought: Record<string, string>) => void;
  onClose: () => void;
}

export default function ShoppingList({ title, people, items, bought, missing, unscaled, onBought, onClose }: ShoppingListProps) {
  const dialogRef = useRef<HTMLElement>(null);
  const [notice, setNotice] = useState("");
  useModalFocus(dialogRef, onClose);
  // A tick stands for the amount bought, so it goes away when the meal needs a different amount.
  const isBought = (item: ShoppingItem) => bought[item.key] === item.amount;
  const left = items.filter((item) => !isBought(item));

  function toggle(item: ShoppingItem) {
    const next = { ...bought };
    if (isBought(item)) delete next[item.key];
    else next[item.key] = item.amount;
    onBought(next);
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
              {left.length < items.length && <button className="text-link" type="button" onClick={() => onBought({})}>Untick all</button>}
            </div>
          </>
        )}
        <p role="status">{notice}</p>
      </section>
    </div>,
    document.body,
  );
}
