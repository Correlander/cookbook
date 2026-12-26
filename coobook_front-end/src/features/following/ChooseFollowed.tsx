import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { errorMessage } from "../../apiModels";
import type { FollowChoices, SiteOffer } from "../../apiModels";
import { formatMinutes } from "../../steps.ts";
import SiteAddressForm from "./SiteAddressForm.tsx";
import { chooseFollowed, countRecipes, followedHref, lookAtSite, siteName } from "./followingApi.ts";

type OfferedRecipe = SiteOffer["recipes"][number];

function toggled(ids: string[], id: string) {
  return ids.includes(id) ? ids.filter((other) => other !== id) : [...ids, id];
}

function describeChoice(offer: SiteOffer, choices: FollowChoices) {
  if (choices.everything) return `Everything on ${siteName(offer)}, including what it shares later.`;
  const inChosenBook = (recipe: OfferedRecipe) => recipe.cookbook_ids.some((id) => choices.cookbook_ids.includes(id));
  const single = offer.recipes.filter((recipe) => choices.recipe_ids.includes(recipe.id) && !inChosenBook(recipe));
  const parts = offer.cookbooks.filter((book) => choices.cookbook_ids.includes(book.id)).map((book) => `all of ${book.title}`);
  if (single.length === 1) parts.push(...single.map((recipe) => recipe.title));
  if (single.length > 1) parts.push(`${single.length} single recipes`);
  if (parts.length === 0) return "Nothing yet. Tick a cookbook or a recipe.";
  const sentence = new Intl.ListFormat("en").format(parts);
  return `${sentence.charAt(0).toUpperCase()}${sentence.slice(1)}.`;
}

interface GroupProps {
  title: string;
  note: string;
  recipes: OfferedRecipe[];
  open: boolean;
  /** Missing for the recipes that are in no cookbook, which can't be ticked as a whole. */
  whole?: { ticked: boolean; locked: boolean; onToggle: () => void };
  isTicked: (recipe: OfferedRecipe) => boolean;
  isLocked: (recipe: OfferedRecipe) => boolean;
  onToggleRecipe: (id: string) => void;
}

function OfferedGroup({ title, note, recipes, open, whole, isTicked, isLocked, onToggleRecipe }: GroupProps) {
  const name = <span><strong>{title}</strong><small>{note}</small></span>;
  return (
    <section className="follow-choice" aria-label={title}>
      {whole ? (
        <label>
          <input type="checkbox" checked={whole.ticked} disabled={whole.locked} onChange={whole.onToggle} />
          {name}
        </label>
      ) : <div className="follow-choice__loose">{name}</div>}
      {recipes.length > 0 && (
        <details open={open}>
          <summary>Recipes<span className="visually-hidden"> in {title}</span></summary>
          {recipes.map((recipe) => {
            const minutes = recipe.prep_time_minutes + recipe.cook_time_minutes;
            return (
              <label key={recipe.id}>
                <input type="checkbox" checked={isTicked(recipe)} disabled={isLocked(recipe)} onChange={() => onToggleRecipe(recipe.id)} />
                <span>{recipe.title}</span>
                {minutes > 0 && <small>{formatMinutes(minutes)}</small>}
              </label>
            );
          })}
        </details>
      )}
    </section>
  );
}

function ChoiceForm({ offer }: { offer: SiteOffer }) {
  const [choices, setChoices] = useState(offer.choices);
  const [query, setQuery] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const name = siteName(offer);
  const wanted = query.trim().toLowerCase();

  const inChosenBook = (recipe: OfferedRecipe) =>
    choices.everything || recipe.cookbook_ids.some((id) => choices.cookbook_ids.includes(id));
  const isTicked = (recipe: OfferedRecipe) => inChosenBook(recipe) || choices.recipe_ids.includes(recipe.id);
  // What was chosen earlier and isn't shared now stays chosen, in case it returns.
  const missing =
    offer.choices.cookbook_ids.filter((id) => !offer.cookbooks.some((book) => book.id === id)).length +
    offer.choices.recipe_ids.filter((id) => !offer.recipes.some((recipe) => recipe.id === id)).length;

  const groups = [
    ...offer.cookbooks.map((book) => ({ ...book, loose: false, recipes: offer.recipes.filter((recipe) => recipe.cookbook_ids.includes(book.id)) })),
    { id: "~others", title: "Not in a cookbook", loose: true, recipes: offer.recipes.filter((recipe) => recipe.cookbook_ids.length === 0) },
  ].map((group) => ({
    ...group,
    shown: group.recipes.filter((recipe) => !wanted || `${recipe.title} ${group.title}`.toLowerCase().includes(wanted)),
  })).filter((group) => wanted || group.loose ? group.shown.length > 0 : true);

  function note(group: (typeof groups)[number]) {
    const total = countRecipes(group.recipes.length);
    if (choices.everything) return total;
    if (choices.cookbook_ids.includes(group.id)) return `${total}, and new ones as they are added`;
    const picked = group.recipes.filter(isTicked).length;
    return picked ? `${picked} of ${total} ticked` : total;
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!choices.everything && choices.cookbook_ids.length + choices.recipe_ids.length === 0) {
      setError(offer.follow_id ? "Tick something, or use “Stop following” on this site's page." : "Tick something first.");
      return;
    }
    setSaving(true);
    setError("");
    try {
      const site = await chooseFollowed(offer.site_host, choices);
      window.location.assign(followedHref(site.id));
    } catch (caught: unknown) {
      setError(errorMessage(caught, "Could not save your choice. Try again."));
      setSaving(false);
    }
  }

  return (
    <form className="follow-choices" onSubmit={(event) => void save(event)}>
      <div>
        <section className="follow-choice" aria-label="Everything">
          <label>
            <input type="checkbox" checked={choices.everything} onChange={() => setChoices({ ...choices, everything: !choices.everything })} />
            <span>
              <strong>Everything on this site</strong>
              <small>{countRecipes(offer.recipe_count)} now, and anything {name} shares later</small>
            </span>
          </label>
        </section>
        <label className="cookbook-search">
          <span>Find a recipe</span>
          <input type="search" value={query} onChange={(event) => setQuery(event.target.value)} />
        </label>
        {groups.map((group) => (
          <OfferedGroup
            // Remounting opens every list while searching, and closes it again after.
            key={`${group.id} ${wanted !== ""}`}
            title={group.title}
            note={note(group)}
            recipes={group.shown}
            open={wanted !== "" || (!offer.choices.cookbook_ids.includes(group.id) && group.recipes.some((recipe) => offer.choices.recipe_ids.includes(recipe.id)))}
            whole={group.loose ? undefined : {
              ticked: choices.everything || choices.cookbook_ids.includes(group.id),
              locked: choices.everything,
              onToggle: () => setChoices({ ...choices, cookbook_ids: toggled(choices.cookbook_ids, group.id) }),
            }}
            isTicked={isTicked}
            isLocked={inChosenBook}
            onToggleRecipe={(id) => setChoices({ ...choices, recipe_ids: toggled(choices.recipe_ids, id) })}
          />
        ))}
        {groups.length === 0 && (
          <p className="cookbook-empty">{wanted ? `Nothing ${name} shares has that in its name.` : `${name} doesn't share any recipes yet.`}</p>
        )}
        {offer.recipe_count > offer.recipes.length && (
          <p className="cookbook-empty">
            This site shares {countRecipes(offer.recipe_count)}. Only the {offer.recipes.length} changed most recently can be followed.
          </p>
        )}
      </div>
      <aside aria-label="Your choice">
        <h2>Your choice</h2>
        <p role="status">{describeChoice(offer, choices)}</p>
        {missing > 0 && !choices.everything && (
          <p>
            {missing === 1 ? "One thing you chose earlier isn't" : `${missing} things you chose earlier aren't`} shared right now. If {name} shares {missing === 1 ? "it" : "them"} again, {missing === 1 ? "it comes" : "they come"} back here.
          </p>
        )}
        <p>
          Everyone signed in here can read what you follow, and changes arrive on their own. If {name} takes a recipe down, it goes from here too, unless someone saved a copy.
        </p>
        {error && <p className="form-message" role="alert">{error}</p>}
        <button className="button button--green" type="submit" disabled={saving}>
          {saving ? "Saving…" : offer.follow_id ? "Save changes" : "Follow"}
        </button>
      </aside>
    </form>
  );
}

/** Shows everything another site shares, to tick what this site should follow. */
export default function ChooseFollowed({ address }: { address: string }) {
  const [offer, setOffer] = useState<SiteOffer | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    lookAtSite(address)
      .then((result) => { if (active) setOffer(result); })
      .catch((caught: unknown) => { if (active) setError(errorMessage(caught, "Could not read that site. Try again.")); });
    return () => { active = false; };
  }, [address]);

  return (
    <section className="cookbook-dashboard" aria-labelledby="choose-title">
      <p className="cookbook-detail__navigation"><a className="text-link" href="/cookbooks">Back to cookbooks</a></p>
      <div className="section-heading">
        <div>
          <span className="eyebrow">{offer ? offer.site_host : "Follow another Cookbook site"}</span>
          <h1 id="choose-title">{offer ? `What do you want from ${siteName(offer)}?` : "Choose what to follow"}</h1>
        </div>
      </div>
      {offer ? (
        <>
          <p className="follow-intro">This is everything the site shares with the public. Tick a whole cookbook to get its new recipes too, or open one and tick single recipes.</p>
          <ChoiceForm offer={offer} />
        </>
      ) : error ? (
        <>
          <p className="form-message" role="alert">{error}</p>
          <SiteAddressForm address={address} />
        </>
      ) : <p role="status">Reading what they share…</p>}
    </section>
  );
}
