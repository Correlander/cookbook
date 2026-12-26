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
  const [offline, setOffline] = useState(false);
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
      setOffline(false);
    } catch {
      setOffline(true);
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
        setOffline(false);
      } catch (error: unknown) {
        // A browser reports a lost connection as a TypeError in its own words.
        setSaveError(error instanceof Error && !(error instanceof TypeError) ? error.message : "That wasn’t saved. Check your connection and try again.");
      }
      waiting.current -= 1;
      if (waiting.current > 0) return;
      setPlan(confirmed.current);
      void check();
    });
  }

  return { plan, change, saveError, offline };
}
