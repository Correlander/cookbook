import { useState } from "react";

/** Tells a visitor with their own Cookbook site how to follow this cookbook. */
export default function FollowThisCookbook({ cookbookID, isOwner }: { cookbookID: string; isOwner: boolean }) {
  const [copied, setCopied] = useState<"no" | "yes" | "failed">("no");
  const address = `${window.location.origin}/cookbook?id=${encodeURIComponent(cookbookID)}`;

  async function copy() {
    try {
      await navigator.clipboard.writeText(address);
      setCopied("yes");
    } catch {
      setCopied("failed");
    }
  }

  return (
    <div className="follow-this">
      <p>
        {isOwner
          ? "While this site allows public browsing, other Cookbook sites can follow this cookbook’s published recipes. Give them its address."
          : "Have your own Cookbook site? Paste this cookbook’s address there to follow it, or anything else shared here."}
      </p>
      <button className="text-link" type="button" onClick={() => void copy()}>Copy address</button>
      {copied !== "no" && <p role="status">{copied === "yes" ? "Address copied." : address}</p>}
    </div>
  );
}
