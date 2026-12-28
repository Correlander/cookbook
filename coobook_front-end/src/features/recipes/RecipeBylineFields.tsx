import type { CreatorProfile, RecipeCreatorAttribution } from "../../apiModels";

type BylineKind = RecipeCreatorAttribution["kind"];

interface RecipeBylineFieldsProps {
  profile: CreatorProfile | null;
  choice: BylineKind;
  ownName: string;
  otherName: string;
  onChoiceChange: (choice: BylineKind) => void;
  onOwnNameChange: (name: string) => void;
  onOtherNameChange: (name: string) => void;
}

export default function RecipeBylineFields({
  profile,
  choice,
  ownName,
  otherName,
  onChoiceChange,
  onOwnNameChange,
  onOtherNameChange,
}: RecipeBylineFieldsProps) {
  return (
    <>
      <label htmlFor="recipe-byline">Whose recipe is it?</label>
      <select
        id="recipe-byline"
        value={choice}
        onChange={(event) => onChoiceChange(event.target.value as BylineKind)}
      >
        <option value="local_profile">Mine</option>
        <option value="name_claim">Someone else’s</option>
        <option value="unknown">I don’t know</option>
      </select>
      {choice === "local_profile" &&
        (!profile?.public_name ? (
          <>
            <label htmlFor="recipe-byline-own-name">Your name on recipes</label>
            <input
              id="recipe-byline-own-name"
              value={ownName}
              maxLength={80}
              onChange={(event) => onOwnNameChange(event.target.value)}
            />
            <p className="field-hint">
              Signed-in people will see this name on the recipes and cookbooks
              of yours that they can open, and visitors on your public recipes.
              Leave it blank to stay unnamed.
            </p>
          </>
        ) : profile.visibility === "instance" ? (
          <p className="field-hint">
            Everyone who can open it will see “{profile.public_name}”.
          </p>
        ) : (
          <p className="field-hint">
            Your name is set to private, so only you will see it unless you
            make the recipe public.{" "}
            <a href="/account/creator-profile" target="_blank" rel="noopener">
              Change this in your profile (opens in a new tab)
            </a>
          </p>
        ))}
      {choice === "name_claim" && (
        <>
          <label htmlFor="recipe-byline-other-name">Their name</label>
          <input
            id="recipe-byline-other-name"
            value={otherName}
            maxLength={80}
            required
            placeholder="Grandma Rose"
            onChange={(event) => onOtherNameChange(event.target.value)}
          />
          <p className="field-hint">
            Anyone who can open the recipe will see this name.
          </p>
        </>
      )}
    </>
  );
}
