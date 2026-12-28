import Icon from "./RecipeIcon.tsx";
import type { CreatorAttribution } from "../../apiModels";
import CreatorCredits from "../creator/CreatorCredits.tsx";

export interface RecipeCardContentsProps {
  title: string;
  creatorName: string;
  creatorAttributions?: CreatorAttribution[];
  image?: string;
  prepMinutes?: number;
  cookMinutes?: number;
  stepCount: number;
  relationshipLabel: string;
}

function formatMinutes(minutes: number): string {
  if (minutes < 60) return `${minutes} min`;
  const rest = minutes % 60;
  return `${Math.floor(minutes / 60)} hr${rest ? ` ${rest} min` : ""}`;
}

export default function RecipeCardContents({
  title,
  creatorName,
  creatorAttributions,
  image,
  prepMinutes = 0,
  cookMinutes = 0,
  stepCount,
  relationshipLabel,
}: RecipeCardContentsProps) {
  const minutes = prepMinutes + cookMinutes;
  const creditRepeatsName = creatorAttributions?.some(
    (credit) => credit.subject_kind === "local" &&
      credit.role === "creator" &&
      credit.profile.public_name === creatorName,
  );
  const facts = [
    minutes > 0 && formatMinutes(minutes),
    stepCount > 0 && `${stepCount} ${stepCount === 1 ? "step" : "steps"}`,
  ].filter(Boolean);
  return (
    <>
      {image ? (
        <img src={image} alt="" loading="lazy" />
      ) : (
        <span className="recipe-card__placeholder" aria-hidden="true">
          <Icon name="leaf" size={34} />
        </span>
      )}
      <span className="recipe-card__body">
        <strong>{title}</strong>
        {creatorName && !creditRepeatsName && (
          <span className="recipe-card__byline">By {creatorName}</span>
        )}
        <CreatorCredits
          attributions={creatorAttributions}
          resourceKind="recipe"
          variant="compact"
        />
        {facts.length > 0 && (
          <span className="recipe-card__meta">
            <Icon name="clock" size={15} />
            {facts.join(" · ")}
          </span>
        )}
        <span className="recipe-card__category">{relationshipLabel}</span>
      </span>
    </>
  );
}
