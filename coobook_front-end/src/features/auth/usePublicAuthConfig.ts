import { useCallback, useEffect, useRef, useState } from "react";
import { publicAuthConfigSchema } from "../../apiModels.ts";
import type { PublicAuthConfig } from "../../apiModels.ts";
import { readReply } from "../../shared/reply.ts";

export type PublicAuthConfigState =
  | { status: "loading" }
  | { status: "ready"; config: PublicAuthConfig }
  | { status: "error"; message: string };

export default function usePublicAuthConfig({ enabled = true }: { enabled?: boolean } = {}): {
  state: PublicAuthConfigState;
  retry: () => void;
} {
  const requestID = useRef(0);
  const [state, setState] = useState<PublicAuthConfigState>({
    status: "loading",
  });

  const load = useCallback(async () => {
    if (!enabled) return;
    const currentRequest = ++requestID.current;
    setState({ status: "loading" });
    try {
      const response = await fetch("/api/public/config", { cache: "no-store" });
      if (!response.ok) throw new Error("Could not load sign-in options.");
      const config = await readReply(response, publicAuthConfigSchema, "Could not load sign-in options.");
      if (requestID.current === currentRequest)
        setState({ status: "ready", config });
    } catch {
      if (requestID.current === currentRequest)
        setState({
          status: "error",
          message: "Could not load sign-in options. Try again.",
        });
    }
  }, [enabled]);

  useEffect(() => {
    if (!enabled) {
      requestID.current += 1;
      return undefined;
    }
    void load();
    return () => {
      requestID.current += 1;
    };
  }, [enabled, load]);

  return { state, retry: () => void load() };
}
