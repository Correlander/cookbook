import { useEffect } from "react";

/**
 * Keeps the phone or tablet from going dark while the calling component is on
 * screen. The browser drops the lock whenever the page is hidden, so it is
 * asked for again when the cook comes back. Browsers without support, and
 * devices saving power, just behave as usual.
 */
export default function useKeepScreenOn() {
  useEffect(() => {
    let active = true;
    let lock: WakeLockSentinel | undefined;
    async function request() {
      if (!("wakeLock" in navigator) || document.visibilityState !== "visible")
        return;
      try {
        const next = await navigator.wakeLock.request("screen");
        if (active) lock = next;
        else await next.release();
      } catch {
        // Refused, for example on low battery. Cooking still works.
      }
    }
    const requestAgain = () => void request();
    void request();
    document.addEventListener("visibilitychange", requestAgain);
    return () => {
      active = false;
      document.removeEventListener("visibilitychange", requestAgain);
      void lock?.release();
    };
  }, []);
}
