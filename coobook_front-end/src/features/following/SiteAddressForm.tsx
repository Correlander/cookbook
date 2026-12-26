/** Asks for another site's address, then opens the page for choosing from it. */
export default function SiteAddressForm({ address = "" }: { address?: string }) {
  return (
    <form className="follow-form" action="/following">
      <label htmlFor="follow-address">Follow another Cookbook site</label>
      <div>
        <input
          id="follow-address"
          name="choose"
          inputMode="url"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          placeholder="chef-ana.com"
          defaultValue={address}
          aria-describedby="follow-address-help"
          required
        />
        <button className="button button--green" type="submit">See what they share</button>
      </div>
      <p id="follow-address-help">
        Paste the address of the site, or of one cookbook or recipe on it. You choose what to follow next.
      </p>
    </form>
  );
}
