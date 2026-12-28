import { useCallback, useEffect, useRef, useState } from "react";
import { adminSettingsSchema } from "./apiModels.ts";
import type { AdminSettingsModel, AnonymousHomePreset, InstancePalette, RegistrationPolicy } from "./apiModels.ts";
import { readErrorCode, readReply } from "./shared/reply.ts";

function validSiteName(value: string): boolean {
  const trimmed = value.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, "");
  return trimmed.length > 0 && Array.from(trimmed).length <= 48 && !/\p{Cc}/u.test(trimmed);
}

type SettingsAccessFailure = "session" | "recent-authentication" | "permission";

interface AdminSettingsProps {
  onSaved?: (settings: AdminSettingsModel) => void;
}

export default function AdminSettings({ onSaved }: AdminSettingsProps) {
  const [settings, setSettings] = useState<AdminSettingsModel | null>(null);
  const [publicInstance, setPublicInstance] = useState(false);
  const [coursesEnabled, setCoursesEnabled] = useState(false);
  const [embedsEnabled, setEmbedsEnabled] = useState(false);
  const [shareLinksEnabled, setShareLinksEnabled] = useState(false);
  const [registrationPolicy, setRegistrationPolicy] =
    useState<RegistrationPolicy>("invite_only");
  const [revisionRetention, setRevisionRetention] = useState(365);
  const [auditRetention, setAuditRetention] = useState(365);
  const [anonymousHomePreset, setAnonymousHomePreset] = useState<AnonymousHomePreset>("library_first");
  const [siteName, setSiteName] = useState("Cookbook");
  const [palette, setPalette] = useState<InstancePalette>("garden");
  const [confirmPublication, setConfirmPublication] = useState(false);
  const [loadingSettings, setLoadingSettings] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [accessFailure, setAccessFailure] = useState<SettingsAccessFailure | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const loadSequence = useRef(0);

  const clearSettings = useCallback(() => {
    setSettings(null);
    setPublicInstance(false);
    setCoursesEnabled(false);
    setEmbedsEnabled(false);
    setRegistrationPolicy("invite_only");
    setRevisionRetention(365);
    setAuditRetention(365);
    setAnonymousHomePreset("library_first");
    setSiteName("Cookbook");
    setPalette("garden");
    setConfirmPublication(false);
    setError("");
    setNotice("");
  }, []);

  const showSettings = useCallback((next: AdminSettingsModel) => {
    setSettings(next);
    setSiteName(next.site_name);
    setPalette(next.palette);
    setPublicInstance(next.public_instance);
    setCoursesEnabled(next.courses_enabled);
    setEmbedsEnabled(next.embeds_enabled);
    setShareLinksEnabled(next.share_links_enabled);
    setRegistrationPolicy(next.registration_policy);
    setRevisionRetention(next.revision_retention_days);
    setAuditRetention(next.audit_retention_days);
    setAnonymousHomePreset(next.anonymous_home_preset);
  }, []);

  const loadSettings = useCallback(async () => {
    const request = ++loadSequence.current;
    const isCurrent = () => loadSequence.current === request;
    clearSettings();
    setAccessFailure(null);
    setLoadError("");
    setLoadingSettings(true);
    try {
      const response = await fetch("/api/admin/settings");
      if (!isCurrent()) return;
      if (response.status === 401 || response.status === 403) {
        setAccessFailure(response.status === 401 ? "session" : "permission");
        return;
      }
      if (!response.ok) throw new Error("Could not load instance settings.");
      const data = await readReply(response, adminSettingsSchema, "Could not load instance settings.");
      if (!isCurrent()) return;
      showSettings(data);
    } catch (loadError) {
      if (isCurrent())
        setLoadError(
          loadError instanceof Error
            ? loadError.message
            : "Could not load instance settings.",
        );
    } finally {
      if (isCurrent()) setLoadingSettings(false);
    }
  }, [clearSettings, showSettings]);

  useEffect(() => {
    void loadSettings();
    return () => {
      loadSequence.current += 1;
    };
  }, [loadSettings]);

  async function save(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!settings || saving) return;
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const payload: Record<string, unknown> = {};
      if (siteName !== settings.site_name) {
        if (!validSiteName(siteName))
          throw new Error("Use a name with 1 to 48 characters and no control characters.");
        payload.site_name = siteName.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, "");
      }
      if (palette !== settings.palette)
        payload.palette = palette;
      if (anonymousHomePreset !== settings.anonymous_home_preset)
        payload.anonymous_home_preset = anonymousHomePreset;
      if (publicInstance !== settings.public_instance)
        payload.public_instance = publicInstance;
      if (coursesEnabled !== settings.courses_enabled)
        payload.courses_enabled = coursesEnabled;
      if (embedsEnabled !== settings.embeds_enabled)
        payload.embeds_enabled = embedsEnabled;
      if (shareLinksEnabled !== settings.share_links_enabled)
        payload.share_links_enabled = shareLinksEnabled;
      if (registrationPolicy !== settings.registration_policy)
        payload.registration_policy = registrationPolicy;
      if (Number(revisionRetention) !== settings.revision_retention_days)
        payload.revision_retention_days = Number(revisionRetention);
      if (Number(auditRetention) !== settings.audit_retention_days)
        payload.audit_retention_days = Number(auditRetention);
      if (confirmPublication) payload.confirm_publication = true;
      const response = await fetch("/api/admin/settings", {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          ...payload,
        }),
      });
      const reason = response.ok || response.status === 401 ? undefined : await readErrorCode(response);
      if (response.status === 401 || response.status === 403) {
        clearSettings();
        setAccessFailure(
          response.status === 401
            ? "session"
            : reason === "reauthentication_required"
              ? "recent-authentication"
              : "permission",
        );
        return;
      }
      if (!response.ok) {
        const messages = {
          reauthentication_required:
            "Sign in again before changing administrator settings.",
          publication_confirmation_required:
            "Review the existing public content, then confirm before enabling public browsing or courses.",
        };
        if (response.status === 409 && reason === "publisher_profile_required")
          throw new Error("Some owners of content affected by this change must complete a creator profile before the audience can expand. No owner details are shown here, and these settings were not changed.");
        throw new Error(
          (reason && reason in messages
            ? messages[reason as keyof typeof messages]
            : undefined) || "Could not save instance settings.",
        );
      }
      const updated = await readReply(response, adminSettingsSchema, "Could not save instance settings.");
      showSettings(updated);
      setConfirmPublication(false);
      setNotice("Instance settings saved.");
      onSaved?.(updated);
    } catch (saveError) {
      setError(
        saveError instanceof Error
          ? saveError.message
          : "Could not save instance settings.",
      );
    } finally {
      setSaving(false);
    }
  }

  if (accessFailure) {
    const copy = {
      session: {
        title: "Settings session expired",
        message: "Your session expired. Sign in again, then reload settings before continuing.",
        showSignIn: true,
      },
      "recent-authentication": {
        title: "Recent sign-in required",
        message: "Sign in again before changing instance settings. Your draft was cleared; reload settings to start a fresh edit.",
        showSignIn: true,
      },
      permission: {
        title: "Instance settings access changed",
        message: "The server denied this request. Your draft was cleared; reload settings to check current access.",
        showSignIn: false,
      },
    }[accessFailure];
    return (
      <section className="cookbook-dashboard" aria-labelledby="settings-access-failure">
        <h2 id="settings-access-failure">{copy.title}</h2>
        <p className="form-message" role="alert">{copy.message}</p>
        {copy.showSignIn && <a className="text-link" href="/?signin=1">Sign in</a>}
        <button className="button button--green" type="button" onClick={() => void loadSettings()}>
          Reload settings
        </button>
      </section>
    );
  }
  if (loadingSettings)
    return <p className="cookbook-dashboard" role="status">Loading instance settings…</p>;
  if (loadError)
    return (
      <section className="cookbook-dashboard" aria-labelledby="settings-load-error">
        <h2 id="settings-load-error">Could not load instance settings</h2>
        <p className="form-message" role="alert">{loadError}</p>
        <button className="button button--green" type="button" onClick={() => void loadSettings()}>
          Retry settings load
        </button>
      </section>
    );
  if (!settings) return null;

  const publicResourceCount =
    (settings?.public_cookbooks || 0) +
    (settings?.public_recipes || 0) +
    (settings?.public_courses || 0);
  const enablingCoursesWithPublicContent =
    coursesEnabled &&
    !settings?.courses_enabled &&
    settings?.public_instance &&
    (settings?.public_courses || 0) > 0;
  const needsPublicationReview =
    (publicInstance && !settings?.public_instance && publicResourceCount > 0) ||
    enablingCoursesWithPublicContent;

  return (
    <section
      className="cookbook-dashboard"
      aria-labelledby="instance-settings-title"
    >
      <div className="section-heading">
        <div>
          <span className="eyebrow">Instance administration</span>
          <h2 id="instance-settings-title">Settings</h2>
        </div>
      </div>
      <nav className="instance-section-nav" aria-label="Instance settings sections">
        <a href="#homepage">Homepage</a>
        <a href="#visibility">Public browsing</a>
        <a href="#courses">Courses</a>
        <a href="#accounts">Accounts</a>
        <a href="#retention">Data retention</a>
      </nav>
      {error && (
        <p className="form-message" role="alert">
          {error}
        </p>
      )}
      {settings && (
        <form className="admin-settings-form" onSubmit={save}>
          <section className="instance-settings-section" id="homepage" aria-labelledby="homepage-heading">
            <h3 id="homepage-heading">Anonymous homepage</h3>
            <div className="admin-settings-field">
              <label htmlFor="instance-site-name">Instance name in navigation</label>
              <input
                id="instance-site-name"
                type="text"
                value={siteName}
                disabled={saving}
                maxLength={96}
                onChange={(event) => setSiteName(event.currentTarget.value)}
                autoComplete="off"
              />
              <p className="admin-settings-note">This name appears in the shared application navigation. The Cookbook product footer remains unchanged.</p>
              <button type="button" className="text-link" disabled={saving || siteName === "Cookbook"} onClick={() => setSiteName("Cookbook")}>Reset site name</button>
            </div>
            <label htmlFor="anonymous-home-preset">Homepage presentation for signed-out visitors</label>
            <select
              id="anonymous-home-preset"
              value={anonymousHomePreset}
              onChange={(event) => setAnonymousHomePreset(event.target.value as AnonymousHomePreset)}
            >
              <option value="library_first">Personal kitchen first</option>
              <option value="discovery_first">Browse this instance first</option>
            </select>
            <p className="admin-settings-note">
              This changes the signed-out Home presentation only. Public browsing and each recipe, cookbook, or course’s visibility remain controlled by their existing settings.
            </p>
            <div className="admin-settings-field">
              <label htmlFor="instance-palette">Appearance</label>
              <select
                id="instance-palette"
                value={palette}
                disabled={saving}
                onChange={(event) => setPalette(event.currentTarget.value as InstancePalette)}
              >
                <option value="garden">Garden</option>
                <option value="plum">Plum</option>
              </select>
              <button
                type="button"
                className="text-link"
                disabled={saving || palette === "garden"}
                onClick={() => setPalette("garden")}
              >
                Reset appearance
              </button>
              <p className="admin-settings-note">Changes the instance accent colors. Status, security, and product colors stay fixed.</p>
            </div>
          </section>
          <section className="instance-settings-section" id="visibility" aria-labelledby="visibility-heading">
          <h3 id="visibility-heading">Public browsing</h3>
          <label className="admin-settings-option" htmlFor="public-instance">
            <input
              id="public-instance"
              type="checkbox"
              checked={publicInstance}
              onChange={(event) => setPublicInstance(event.target.checked)}
            />
            <span>
              <strong>Enable public browsing</strong>
              <small>
                Only cookbooks, recipes, and enabled courses explicitly marked
                Public can be read anonymously. Private content stays private.
              </small>
            </span>
          </label>
          <p className="admin-settings-note">
            Currently marked Public: {settings.public_cookbooks} cookbooks,{" "}
            {settings.public_recipes} active recipes, and{" "}
            {settings.public_courses} courses. Turning public browsing off hides
            them from anonymous visitors.
          </p>
          {needsPublicationReview && (
            <label
              className="admin-settings-option admin-settings-option--review"
              htmlFor="review-public-content"
            >
              <input
                id="review-public-content"
                type="checkbox"
                checked={confirmPublication}
                onChange={(event) =>
                  setConfirmPublication(event.target.checked)
                }
              />
              <span>
                <strong>I reviewed the existing public content</strong>
                <small>
                  Confirm that the {publicResourceCount} listed public resources
                  may be read anonymously under these settings.
                </small>
              </span>
            </label>
          )}
          <label className="admin-settings-option" htmlFor="share-links-enabled">
            <input
              id="share-links-enabled"
              type="checkbox"
              checked={shareLinksEnabled}
              onChange={(event) => setShareLinksEnabled(event.target.checked)}
            />
            <span>
              <strong>Let people share a recipe by private link</strong>
              <small>
                Anyone who has the link can read that one recipe without an
                account, even if this site is private. Only the recipe’s owner
                can make one. Turning this off stops every link, and turning it
                on again brings them back.
              </small>
            </span>
          </label>
          <label className="admin-settings-option" htmlFor="embeds-enabled">
            <input
              id="embeds-enabled"
              type="checkbox"
              checked={embedsEnabled}
              onChange={(event) => setEmbedsEnabled(event.target.checked)}
            />
            <span>
              <strong>Let other websites show our public recipes</strong>
              <small>
                Share then offers code that shows a public recipe inside a blog
                post, with a link back here. It needs public browsing. After you
                turn it off, readers may still see a recipe for up to an hour.
              </small>
            </span>
          </label>
          </section>
          <section className="instance-settings-section" id="accounts" aria-labelledby="accounts-heading">
          <h3 id="accounts-heading">Accounts</h3>
          <label htmlFor="registration-policy">Account registration</label>
          <select
            id="registration-policy"
            value={registrationPolicy}
            onChange={(event) =>
              setRegistrationPolicy(event.target.value as RegistrationPolicy)
            }
          >
            <option value="invite_only">Invite only</option>
            <option value="open">Open registration</option>
            <option value="disabled">Disabled</option>
          </select>
          <p className="field-hint">Everyone with an account can read every recipe, cookbook and menu here. With open registration, that is anyone who signs up.</p>
          </section>
          <section className="instance-settings-section" id="retention" aria-labelledby="retention-heading">
          <h3 id="retention-heading">Data retention</h3>
          <label htmlFor="revision-retention">
            Recipe revision history retention
          </label>
          <select
            id="revision-retention"
            value={revisionRetention}
            onChange={(event) =>
              setRevisionRetention(Number(event.target.value))
            }
          >
            <option value="0">Unlimited</option>
            <option value="7">7 days</option>
            <option value="30">30 days</option>
            <option value="90">90 days</option>
            <option value="365">365 days</option>
          </select>
          <p className="admin-settings-note">
            Expired revisions are removed in small batches. The current recipe
            snapshot is always kept.
          </p>
          <label htmlFor="audit-retention">Security audit retention</label>
          <select
            id="audit-retention"
            value={auditRetention}
            onChange={(event) => setAuditRetention(Number(event.target.value))}
          >
            <option value="0">Unlimited</option>
            <option value="7">7 days</option>
            <option value="30">30 days</option>
            <option value="90">90 days</option>
            <option value="365">365 days</option>
          </select>
          </section>
          <section className="instance-settings-section" id="courses" aria-labelledby="courses-heading">
          <h3 id="courses-heading">Courses</h3>
          <label className="admin-settings-option" htmlFor="courses-enabled">
            <input
              id="courses-enabled"
              type="checkbox"
              checked={coursesEnabled}
              onChange={(event) => setCoursesEnabled(event.target.checked)}
            />
            <span>
              <strong>Enable courses</strong>
              <small>
                Courses are separate multi-lesson learning content. When
                disabled, course pages are hidden and course API routes are
                unavailable.
              </small>
            </span>
          </label>
          </section>
          <button
            className="button button--green"
            type="submit"
            disabled={saving || (needsPublicationReview && !confirmPublication)}
          >
            {saving ? "Saving…" : "Save instance settings"}
          </button>
        </form>
      )}
      {notice && (
        <p className="form-message" role="status">
          {notice}
        </p>
      )}
    </section>
  );
}
