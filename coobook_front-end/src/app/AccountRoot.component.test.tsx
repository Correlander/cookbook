import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import AccountRoot from "./AccountRoot.tsx";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it("keeps account details guarded while session is pending, then links existing pages", async () => {
  let resolve!: (response: Response) => void;
  vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL) => String(input) === "/api/auth/me" ? new Promise<Response>((done) => { resolve = done; }) : Promise.resolve(new Response("{}", { status: 404 }))));
  render(<AccountRoot />);
  expect(screen.getByText("Checking your session…")).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Manage creator profile" })).toBeNull();
  resolve(new Response(JSON.stringify({ id: "reader", email: "reader@example.test", display_name: "Reader", is_admin: false }), { status: 200, headers: { "content-type": "application/json" } }));
  const profileLink = await screen.findByRole("link", { name: /Manage creator profile/ });
  expect(profileLink.getAttribute("href")).toBe("/account/creator-profile");
  expect(screen.getByRole("link", { name: /Manage account security/ }).getAttribute("href")).toBe("/account/security");
});

it("offers sign-in rather than account details when anonymous", async () => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response(null, { status: 401 }))));
  render(<AccountRoot />);
  expect(await screen.findByRole("heading", { name: "Sign in to continue" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Manage account security" })).toBeNull();
});

it("lets people change the name others see, and updates the menu", async () => {
  let name = "adam.b1987";
  vi.stubGlobal("fetch", vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input) === "/api/account/display-name") {
      name = (JSON.parse(String(init?.body)) as { display_name: string }).display_name;
      return Promise.resolve(new Response(JSON.stringify({ display_name: name })));
    }
    if (String(input) === "/api/auth/me")
      return Promise.resolve(new Response(JSON.stringify({ id: "adam", email: "adam@example.test", display_name: name, is_admin: false })));
    return Promise.resolve(new Response("{}", { status: 404 }));
  }));
  render(<AccountRoot />);
  fireEvent.change(await screen.findByLabelText("Your name"), { target: { value: "Adam" } });
  fireEvent.click(screen.getByRole("button", { name: "Save name" }));
  expect(await screen.findByText("Name saved.")).toBeTruthy();
  await waitFor(() => expect(screen.getByRole("button", { name: "Adam account menu" })).toBeTruthy());
});
