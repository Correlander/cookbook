import { useCallback, useEffect, useRef, useState } from "react";
import type { MealPlanState } from "../../apiModels";
import { applyChange } from "./mealPlanChanges.ts";
import type { MealPlanChange } from "./mealPlanChanges.ts";
import { changeMealPlan, fetchMealPlan } from "./menuApi.ts";

const CHECK_EVERY_MS = 3000;

/** The shared plan for one menu: shows this person's taps at once and other people's within seconds. */
export default function useMealPlan(menuID: string) {
  const [plan, setPlan] = useState<MealPlanState | null>(null);
  const [saveError, setSaveError] = useState("");
  /** Why the latest plan could not be read, or empty. */
  const [readError, setReadError] = useState("");
  // Counts taps, so an answer that was asked for before the latest tap is dropped.
  const taps = useRef(0);
  const waiting = useRef(0);
  const queue = useRef(Promise.resolve());
  /** The last plan the server sent, to go back to when a tap can’t be saved. */
  const confirmed = useRef<MealPlanState | null>(null);

  const check = useCallback(async () => {
    if (document.hidden || waiting.current > 0) return;
    const asked = taps.current;
    try {
      const latest = await fetchMealPlan(menuID);
      if (asked === taps.current) {
        confirmed.current = latest;
        setPlan(latest);
      }
      setReadError("");
    } catch (error: unknown) {
      setReadError(messageFor(error, "Can’t reach the site, so this may be out of date."));
    }
  }, [menuID]);

  useEffect(() => {
    let stopped = false;
    let timer = 0;
    // Waits for each answer before the next check, so a slow connection never piles up.
    const loop = async () => {
      await check();
      if (!stopped) timer = window.setTimeout(() => void loop(), CHECK_EVERY_MS);
    };
    const checkNow = () => void check();
    void loop();
    document.addEventListener("visibilitychange", checkNow);
    return () => {
      stopped = true;
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", checkNow);
    };
  }, [check]);

  /** Taps are sent one at a time, in order. */
  function change(tap: MealPlanChange): void {
    taps.current += 1;
    waiting.current += 1;
    setSaveError("");
    setPlan((current) => current && applyChange(current, tap));
    queue.current = queue.current.then(async () => {
      try {
        confirmed.current = await changeMealPlan(menuID, tap);
        setReadError("");
      } catch (error: unknown) {
        setSaveError(messageFor(error, "That wasn’t saved. Check your connection and try again."));
      }
      waiting.current -= 1;
      if (waiting.current > 0) return;
      setPlan(confirmed.current);
      void check();
    });
  }

  return { plan, change, problem: saveError || readError };
}

/** The server’s reason, or `lostConnection`: browsers report that as a TypeError in their own words. */
function messageFor(error: unknown, lostConnection: string): string {
  return error instanceof Error && !(error instanceof TypeError) ? error.message : lostConnection;
}
