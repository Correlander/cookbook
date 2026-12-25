import type { RecipeCreatorAttribution } from "../../apiModels";

type AttributionKind = RecipeCreatorAttribution["kind"];

interface CreatorAttributionFieldsProps {
  resourceKind: "course" | "menu";
  choice: AttributionKind;
  name: string;
  onChoiceChange: (choice: AttributionKind) => void;
  onNameChange: (name: string) => void;
}

export default function CreatorAttributionFields({
  resourceKind,
  choice,
  name,
  onChoiceChange,
  onNameChange,
}: CreatorAttributionFieldsProps) {
  const id = `${resourceKind}-byline`;
  const nameID = `${resourceKind}-byline-other-name`;
  return (
    <>
      <label htmlFor={id}>Whose {resourceKind} is it?</label>
      <select
        id={id}
        value={choice}
        onChange={(event) => onChoiceChange(event.target.value as AttributionKind)}
      >
        <option value="local_profile">Mine</option>
        <option value="name_claim">Someone else’s</option>
        <option value="unknown">I don’t know</option>
      </select>
      {choice === "name_claim" && (
        <>
          <label htmlFor={nameID}>Their name</label>
          <input
            id={nameID}
            value={name}
            maxLength={80}
            required
            onChange={(event) => onNameChange(event.target.value)}
          />
          {resourceKind === "course" && (
            <p className="field-hint">
              Anyone who can open the course will see this name.
            </p>
          )}
        </>
      )}
    </>
  );
}
