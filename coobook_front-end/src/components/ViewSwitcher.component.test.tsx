import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ViewSwitcher from "./ViewSwitcher.tsx";

afterEach(cleanup);

it("exposes a labelled group with the selected view and keyboard-operable buttons", () => {
  const onChange = vi.fn();
  render(<ViewSwitcher label="Library type" value="recipes" options={[{ value: "recipes", label: "Recipes" }, { value: "cookbooks", label: "Cookbooks" }]} onChange={onChange} />);
  const recipes = screen.getByRole("button", { name: "Recipes" });
  expect(recipes.getAttribute("aria-pressed")).toBe("true");
  fireEvent.click(screen.getByRole("button", { name: "Cookbooks" }));
  expect(onChange).toHaveBeenCalledWith("cookbooks");
});

it("offers real links that switch in place, but leaves opening a new tab to the browser", () => {
  const onChange = vi.fn();
  render(<ViewSwitcher label="Browse type" value="recipes" options={[{ value: "recipes", label: "Recipes" }, { value: "cookbooks", label: "Cookbooks" }]} onChange={onChange} hrefFor={(type) => `/discover?type=${type}`} />);
  expect(screen.getByRole("link", { name: "Recipes" }).getAttribute("aria-current")).toBe("page");
  const cookbooks = screen.getByRole("link", { name: "Cookbooks" });
  expect(cookbooks.getAttribute("href")).toBe("/discover?type=cookbooks");
  expect(cookbooks.getAttribute("aria-current")).toBeNull();
  expect(fireEvent.click(cookbooks)).toBe(false);
  expect(onChange).toHaveBeenCalledExactlyOnceWith("cookbooks");
  document.addEventListener("click", (event) => event.preventDefault(), { once: true });
  fireEvent.click(cookbooks, { ctrlKey: true });
  expect(onChange).toHaveBeenCalledOnce();
});
