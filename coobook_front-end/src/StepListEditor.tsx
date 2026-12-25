import { createStep, moveStep } from "./steps.ts";
import type { Step } from "./steps.ts";

interface StepListEditorProps {
  steps: Step[];
  onChange: React.Dispatch<React.SetStateAction<Step[]>>;
}

export default function StepListEditor({
  steps,
  onChange,
}: StepListEditorProps) {
  function updateStep(id: string, update: Partial<Step>) {
    onChange((current) =>
      current.map((step) => (step.id === id ? { ...step, ...update } : step)),
    );
  }

  function removeStep(id: string) {
    onChange((current) =>
      current.length === 1
        ? [createStep()]
        : current.filter((step) => step.id !== id),
    );
  }

  return (
    <fieldset className="step-editor">
      <legend>Instructions</legend>
      {steps.map((step, index) => (
        <div className="step-editor__row" key={step.id}>
          <label htmlFor={`recipe-step-${step.id}`}>Step {index + 1}</label>
          <textarea
            id={`recipe-step-${step.id}`}
            value={step.text}
            onChange={(event) => updateStep(step.id, { text: event.target.value })}
            maxLength={5000}
            required
          />
          <div className="step-editor__timing">
            <label>
              Minutes (optional)
              <input
                type="number"
                min="1"
                max="1440"
                inputMode="numeric"
                aria-label={`Minutes for step ${index + 1} (optional)`}
                value={step.minutes || ""}
                onChange={(event) =>
                  updateStep(step.id, {
                    minutes: Number(event.target.value) || undefined,
                  })
                }
              />
            </label>
            <label className="checkbox-row">
              <input
                type="checkbox"
                aria-label={`Hands-off: I can walk away during step ${index + 1}`}
                checked={step.hands_off || false}
                onChange={(event) =>
                  updateStep(step.id, { hands_off: event.target.checked })
                }
              />
              Hands-off: I can walk away
            </label>
          </div>
          <div
            className="step-editor__controls"
            aria-label={`Controls for step ${index + 1}`}
          >
            <button
              type="button"
              className="text-link"
              disabled={index === 0}
              aria-label={`Move step ${index + 1} up`}
              onClick={() =>
                onChange((current) => moveStep(current, index, -1))
              }
            >
              Move up
            </button>
            <button
              type="button"
              className="text-link"
              disabled={index === steps.length - 1}
              aria-label={`Move step ${index + 1} down`}
              onClick={() => onChange((current) => moveStep(current, index, 1))}
            >
              Move down
            </button>
            <button
              type="button"
              className="text-link"
              disabled={steps.length === 1}
              aria-label={`Remove step ${index + 1}`}
              onClick={() => removeStep(step.id)}
            >
              Remove
            </button>
          </div>
        </div>
      ))}
      <button
        type="button"
        className="text-link step-editor__add"
        onClick={() => onChange((current) => [...current, createStep()])}
      >
        Add an instruction step
      </button>
    </fieldset>
  );
}
