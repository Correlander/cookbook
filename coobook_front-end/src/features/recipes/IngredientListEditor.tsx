import { useRef } from "react";
import { createIngredientRow, parseIngredientLine } from "./ingredients.ts";
import type { IngredientRow } from "./ingredients.ts";
import Icon from "./RecipeIcon.tsx";

interface IngredientListEditorProps {
  rows: IngredientRow[];
  onChange: React.Dispatch<React.SetStateAction<IngredientRow[]>>;
}

export default function IngredientListEditor({
  rows,
  onChange,
}: IngredientListEditorProps) {
  const nextFocusID = useRef("");

  function update(id: string, change: Partial<IngredientRow>) {
    onChange((current) =>
      current.map((row) => (row.id === id ? { ...row, ...change } : row)),
    );
  }

  function addAfter(index: number) {
    const row = createIngredientRow();
    nextFocusID.current = row.id;
    onChange((current) => [
      ...current.slice(0, index + 1),
      row,
      ...current.slice(index + 1),
    ]);
  }

  function pasteLines(
    event: React.ClipboardEvent<HTMLInputElement>,
    index: number,
  ) {
    const lines = event.clipboardData
      .getData("text")
      .split(/\r?\n/)
      .filter((line) => line.trim());
    if (lines.length < 2) return;
    event.preventDefault();
    const pasted = lines.map(parseIngredientLine);
    onChange((current) => {
      const row = current[index];
      const isBlank = row && !row.name && !row.quantity && !row.notes;
      return [
        ...current.slice(0, isBlank ? index : index + 1),
        ...pasted,
        ...current.slice(index + 1),
      ];
    });
  }

  return (
    <fieldset className="ingredient-editor">
      <legend>Ingredients</legend>
      <p className="field-hint">
        Have a list already? Paste it into an ingredient box and each line gets
        its own row.
      </p>
      <div className="ingredient-editor__head" aria-hidden="true">
        <span>Amount</span>
        <span>Ingredient</span>
        <span>Note</span>
      </div>
      {rows.map((row, index) => (
        <div className="ingredient-editor__row" key={row.id}>
          <input
            aria-label={`Amount ${index + 1}`}
            value={row.quantity}
            maxLength={100}
            placeholder="Amount"
            ref={(input) => {
              if (input && nextFocusID.current === row.id) {
                nextFocusID.current = "";
                input.focus();
              }
            }}
            onChange={(event) => update(row.id, { quantity: event.target.value })}
          />
          <input
            aria-label={`Ingredient ${index + 1}`}
            value={row.name}
            maxLength={300}
            placeholder="Ingredient"
            required={rows.length === 1 || Boolean(row.quantity.trim() || row.notes.trim())}
            onChange={(event) => update(row.id, { name: event.target.value })}
            onPaste={(event) => pasteLines(event, index)}
            onKeyDown={(event) => {
              if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
              event.preventDefault();
              if (row.name.trim()) addAfter(index);
            }}
          />
          <input
            aria-label={`Note ${index + 1}`}
            value={row.notes}
            maxLength={500}
            placeholder="Note"
            onChange={(event) => update(row.id, { notes: event.target.value })}
          />
          <button
            type="button"
            className="ingredient-editor__remove"
            aria-label={`Remove ingredient ${index + 1}`}
            disabled={rows.length === 1}
            onClick={() =>
              onChange((current) => current.filter((item) => item.id !== row.id))
            }
          >
            <Icon name="close" size={16} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="text-link step-editor__add"
        onClick={() => addAfter(rows.length - 1)}
      >
        Add an ingredient
      </button>
    </fieldset>
  );
}
