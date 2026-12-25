import { useState } from "react";
import type { FormEvent } from "react";
import { errorMessage } from "../apiModels";

export default function DisplayNameForm({
  displayName,
  onSaved,
}: {
  displayName: string;
  onSaved: () => void;
}) {
  const [name, setName] = useState(displayName);
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState("");

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true);
    setSaved(false);
    setError("");
    try {
      const response = await fetch("/api/account/display-name", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ display_name: name }),
      });
      if (response.status === 400)
        throw new Error("Enter a name of up to 100 characters.");
      if (!response.ok) throw new Error("Could not save your name. Try again.");
      setSaved(true);
      onSaved();
    } catch (cause: unknown) {
      setError(errorMessage(cause, "Could not save your name. Try again."));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form className="account-name" onSubmit={(event) => void save(event)}>
      <label htmlFor="account-display-name">Your name</label>
      <div>
        <input
          id="account-display-name"
          autoComplete="name"
          value={name}
          maxLength={100}
          required
          onChange={(event) => {
            setName(event.target.value);
            setSaved(false);
          }}
        />
        <button className="button button--green" type="submit" disabled={saving}>
          {saving ? "Saving…" : "Save name"}
        </button>
      </div>
      <p>
        People you share cookbooks with see this. The name on your recipes is
        in your creator profile.
      </p>
      {saved && <p role="status">Name saved.</p>}
      {error && <p className="form-message" role="alert">{error}</p>}
    </form>
  );
}
