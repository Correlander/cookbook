import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import CreatorAttributionFields from "./CreatorAttributionFields.tsx";

afterEach(cleanup);

it("asks for a name only when it is someone else's, and says who will see it", () => {
  const onChoiceChange = vi.fn();
  const fields = (choice: "local_profile" | "name_claim", resourceKind: "course" | "menu") => (
    <CreatorAttributionFields resourceKind={resourceKind} choice={choice} name="" onChoiceChange={onChoiceChange} onNameChange={() => {}} />
  );
  const { rerender } = render(fields("local_profile", "course"));
  expect(screen.queryByLabelText("Their name")).toBeNull();
  fireEvent.change(screen.getByLabelText("Whose course is it?"), { target: { value: "name_claim" } });
  expect(onChoiceChange).toHaveBeenCalledWith("name_claim");

  rerender(fields("name_claim", "course"));
  expect((screen.getByLabelText("Their name") as HTMLInputElement).required).toBe(true);
  expect(screen.getByText(/anyone who can open the course will see this name/i)).toBeTruthy();

  rerender(fields("name_claim", "menu"));
  expect(screen.getByLabelText("Whose menu is it?")).toBeTruthy();
  expect(screen.queryByText(/will see this name/i)).toBeNull();
});
