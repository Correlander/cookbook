import { cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import useKeepScreenOn from "./useKeepScreenOn.ts";

function Cooking() {
  useKeepScreenOn();
  return null;
}

afterEach(() => {
  cleanup();
  Reflect.deleteProperty(navigator, "wakeLock");
});

it("keeps the screen on while cooking, asks again after switching apps, and lets go at the end", async () => {
  const release = vi.fn(() => Promise.resolve());
  const request = vi.fn(() => Promise.resolve({ release }));
  Object.defineProperty(navigator, "wakeLock", { configurable: true, value: { request } });
  const view = render(<Cooking />);
  await waitFor(() => expect(request).toHaveBeenCalledExactlyOnceWith("screen"));

  document.dispatchEvent(new Event("visibilitychange"));
  await waitFor(() => expect(request).toHaveBeenCalledTimes(2));

  view.unmount();
  await waitFor(() => expect(release).toHaveBeenCalled());
  document.dispatchEvent(new Event("visibilitychange"));
  expect(request).toHaveBeenCalledTimes(2);
});

it("lets go when cooking ends before the browser has answered", async () => {
  const release = vi.fn(() => Promise.resolve());
  let grant: (lock: { release: typeof release }) => void = () => {};
  Object.defineProperty(navigator, "wakeLock", {
    configurable: true,
    value: { request: () => new Promise((resolve) => { grant = resolve; }) },
  });
  render(<Cooking />).unmount();
  grant({ release });
  await waitFor(() => expect(release).toHaveBeenCalledOnce());
});

it("does nothing harmful when the browser refuses or has no support", async () => {
  render(<Cooking />);
  cleanup();
  const request = vi.fn(() => Promise.reject(new Error("low battery")));
  Object.defineProperty(navigator, "wakeLock", { configurable: true, value: { request } });
  render(<Cooking />);
  await waitFor(() => expect(request).toHaveBeenCalledOnce());
});
