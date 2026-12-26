import { useEffect, useState } from "react";
import { errorMessage } from "../../apiModels";
import type { FollowedSite, FollowedSiteList } from "../../apiModels";
import Icon from "../recipes/RecipeIcon.tsx";
import SiteAddressForm from "./SiteAddressForm.tsx";
import { chooseHref, countRecipes, followedGroups, followedHref, followedSource, listFollowedSites, siteName } from "./followingApi.ts";

function FollowedSiteCards({ site, canManage }: { site: FollowedSite; canManage: boolean }) {
  const groups = followedGroups(site);
  return (
    <section className="followed-site" aria-label={followedSource(site)}>
      <div className="followed-site__heading">
        <p><strong>{siteName(site)}</strong> {siteName(site) !== site.site_host && site.site_host}</p>
        <a className="text-link" href={followedHref(site.id)} aria-label={`See everything from ${siteName(site)}`}>See everything</a>
        {canManage && (
          <a className="text-link" href={chooseHref(site.site_host)} aria-label={`Change what we follow from ${siteName(site)}`}>
            Change what we follow
          </a>
        )}
      </div>
      {groups.length === 0 ? (
        <p className="cookbook-empty">
          {site.state === "withdrawn" ? "This site no longer shares anything with the public." : "Nothing followed here is shared right now."}
        </p>
      ) : (
        <div className="cookbook-grid">
          {groups.map((group) => (
            <article className="cookbook-card" key={group.id}>
              <span className="notebook-banner__icon" aria-hidden="true"><Icon name="book" size={24} /></span>
              <h3>{group.title}</h3>
              <p>From {followedSource(site)}</p>
              <span className="recipe-card__category">
                {countRecipes(group.recipe_count)}
                {group.news_count > 0 && ` · ${group.news_count} new or changed`}
              </span>
              <a className="text-link" href={followedHref(site.id, group.id)} aria-label={`Open ${group.title} from ${siteName(site)}`}>Open</a>
            </article>
          ))}
        </div>
      )}
    </section>
  );
}

/** What this site follows elsewhere, kept apart from the family's own cookbooks. */
export default function FollowedSites() {
  const [list, setList] = useState<FollowedSiteList | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let active = true;
    listFollowedSites()
      .then((result) => { if (active) setList(result); })
      .catch((caught: unknown) => {
        if (active) setError(errorMessage(caught, "Could not load what this site follows."));
      });
    return () => { active = false; };
  }, []);

  if (!error && (!list || (!list.can_manage && list.sites.length === 0))) return null;
  return (
    <section className="cookbook-dashboard" aria-labelledby="followed-sites-title">
      <div className="section-heading">
        <div>
          <span className="eyebrow">From other Cookbook sites</span>
          <h2 id="followed-sites-title">Following</h2>
        </div>
      </div>
      {error && <p className="form-message" role="alert">{error}</p>}
      {list?.sites.map((site) => <FollowedSiteCards key={site.id} site={site} canManage={list.can_manage} />)}
      {list?.can_manage && <SiteAddressForm />}
    </section>
  );
}
