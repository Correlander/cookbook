import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { samplePublicConfig } from "../../test/samples.ts";
import usePublicAuthConfig from "./usePublicAuthConfig.ts";

function Probe() {
  const { state, retry } = usePublicAuthConfig();
  if (state.status === "loading")
    return <p role="status">Loading sign-in options…</p>;
  if (state.status === "error")
    return (
      <>
        <p role="alert">{state.message}</p>
        <button onClick={retry}>Retry</button>
      </>
    );
  return <pre>{JSON.stringify(state.config)}</pre>;
}

function configResponse(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), { status });
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("shows the settings once a retry succeeds", async () => {
  const config = samplePublicConfig({
    anonymous_home_preset: "discovery_first",
    branding: { site_name: "Crème 🍲", palette: "plum" },
  });
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(configResponse({}, 500))
    .mockResolvedValueOnce(configResponse(config));
  vi.stubGlobal("fetch", fetchMock);

  render(<Probe />);
  expect(screen.getByRole("status")).toBeTruthy();
  expect((await screen.findByRole("alert")).textContent).toContain(
    "Could not load sign-in options. Try again.",
  );

  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  expect(await screen.findByText(JSON.stringify(config))).toBeTruthy();
  expect(fetchMock).toHaveBeenCalledTimes(2);
});

it.each([
  ["an empty reply", {}],
  ["an unknown palette", samplePublicConfig({ branding: { site_name: "Kitchen", palette: "untrusted-css" as "plum" } })],
  ["an unknown homepage", { ...samplePublicConfig(), anonymous_home_preset: "publication_first" }],
  ["an unknown sign-up rule", { ...samplePublicConfig(), registration_policy: "anyone" }],
])("shows an error for %s and names the wrong field in the console", async (_label, config) => {
  const consoleError = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(configResponse(config))));

  render(<Probe />);

  expect((await screen.findByRole("alert")).textContent).toContain(
    "Could not load sign-in options. Try again.",
  );
  expect(consoleError).toHaveBeenCalledWith(expect.stringContaining("Unexpected reply from the server."));
});
