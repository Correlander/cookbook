import { privateMenuPageSchema, privateMenuSchema } from "../../apiModels.ts";
import type { MenuCreatorChoice, PrivateMenu, PrivateMenuPage } from "../../apiModels.ts";
import { parseReply, readErrorCode } from "../../shared/reply.ts";

export const MENU_PAGE_SIZE = 24;
export const MENU_MAX_PAGE_SIZE = 100;
export const MENU_MAX_OFFSET = 1_000_000;
export const MENU_MAX_ENTRIES = 64;

const MENU_LIST_PATH = "/api/library/menus";

export class MenuApiError extends Error {
  readonly status: number;
  readonly code?: string;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = "MenuApiError";
    this.status = status;
    this.code = code;
  }
}

export interface CreateMenuInput {
  title: string;
  note?: string;
  creator_attribution?: MenuCreatorChoice;
}

export interface UpdateMenuInput {
  title: string;
  note: string;
  version: number;
}

export interface MenuEntryFields {
  recipe_id: string;
  label?: string;
  note?: string;
  serving_note?: string;
}

export interface UpdateMenuEntryFields {
  recipe_id?: string;
  label?: string;
  note?: string;
  serving_note?: string;
}

export interface MenuEntryUpdateInput extends UpdateMenuEntryFields {
  version: number;
}

export interface MenuEntryAddInput extends MenuEntryFields {
  version: number;
}

export interface MenuOrderInput {
  version: number;
  entry_ids: string[];
}

export function parsePrivateMenu(value: unknown): PrivateMenu {
  try {
    return parseReply(privateMenuSchema, value, "Could not load this menu.");
  } catch {
    throw new MenuApiError("Could not load this menu.", 200);
  }
}

export function parsePrivateMenuPage(
  value: unknown,
  expectedOffset?: number,
  expectedLimit?: number,
): PrivateMenuPage {
  const page = parseReply(privateMenuPageSchema, value, "Could not load your menus Library.");
  if ((expectedOffset !== undefined && page.offset !== expectedOffset) ||
      (expectedLimit !== undefined && page.limit !== expectedLimit)) {
    throw new Error("Could not load your menus Library.");
  }
  return page;
}

export async function fetchPrivateMenuPage(
  offset = 0,
  limit = MENU_PAGE_SIZE,
): Promise<PrivateMenuPage> {
  validatePage(offset, limit);
  const params = new URLSearchParams({ limit: String(limit), offset: String(offset) });
  const response = await fetch(`${MENU_LIST_PATH}?${params}`, {
    cache: "no-store",
    credentials: "same-origin",
  });
  const value = await readJson(response, "Could not load your menus Library.");
  return parsePrivateMenuPage(value, offset, limit);
}

export async function fetchPrivateMenu(menuID: string): Promise<PrivateMenu> {
  const response = await fetch(menuPath(menuID), {
    cache: "no-store",
    credentials: "same-origin",
  });
  return parsePrivateMenu(await readJson(response, "Could not load this menu."));
}

export async function createPrivateMenu(input: CreateMenuInput): Promise<PrivateMenu> {
  validateCreateMenuInput(input);
  const response = await fetch("/api/menus", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    cache: "no-store",
    body: JSON.stringify(input),
  });
  return parsePrivateMenu(await readJson(response, "Could not create this menu.", 201));
}

export async function updatePrivateMenu(menuID: string, input: UpdateMenuInput): Promise<PrivateMenu> {
  validateMenuID(menuID);
  validateVersion(input.version);
  if (!isBoundedText(input.title.trim(), 160, 640, true) || !isBoundedText(input.note, 4000, 16000, false)) throw invalidInput();
  const response = await fetch(menuPath(menuID), jsonMutation("PUT", input));
  return parsePrivateMenu(await readJson(response, "Could not update this menu."));
}

export async function addPrivateMenuEntry(menuID: string, input: MenuEntryAddInput): Promise<PrivateMenu> {
  validateMenuID(menuID);
  validateVersion(input.version);
  validateEntryFields(input);
  validateRecipeID(input.recipe_id);
  const response = await fetch(`${menuPath(menuID)}/entries`, jsonMutation("POST", input));
  return parsePrivateMenu(await readJson(response, "Could not add this recipe to the menu.", 201));
}

export async function updatePrivateMenuEntry(
  menuID: string,
  entryID: string,
  input: MenuEntryUpdateInput,
): Promise<PrivateMenu> {
  validateMenuID(menuID);
  validateEntryID(entryID);
  validateVersion(input.version);
  validateEntryFields(input);
  if (input.recipe_id !== undefined) validateRecipeID(input.recipe_id);
  const response = await fetch(`${menuPath(menuID)}/entries/${encodeURIComponent(entryID)}`, jsonMutation("PUT", input));
  return parsePrivateMenu(await readJson(response, "Could not update this menu entry."));
}

export async function removePrivateMenuEntry(menuID: string, entryID: string, version: number): Promise<PrivateMenu> {
  validateMenuID(menuID);
  validateEntryID(entryID);
  validateVersion(version);
  const response = await fetch(versionedPath(`${menuPath(menuID)}/entries/${encodeURIComponent(entryID)}`, version), {
    method: "DELETE",
    credentials: "same-origin",
    cache: "no-store",
  });
  return parsePrivateMenu(await readJson(response, "Could not remove this menu entry."));
}

export async function reorderPrivateMenuEntries(menuID: string, input: MenuOrderInput): Promise<PrivateMenu> {
  validateMenuID(menuID);
  validateVersion(input.version);
  if (!Array.isArray(input.entry_ids) || input.entry_ids.length > MENU_MAX_ENTRIES || input.entry_ids.some((id) => !isOpaqueID(id)) || new Set(input.entry_ids).size !== input.entry_ids.length) throw invalidInput();
  const response = await fetch(`${menuPath(menuID)}/entries/order`, jsonMutation("PUT", input));
  return parsePrivateMenu(await readJson(response, "Could not reorder this menu."));
}

export async function deletePrivateMenu(menuID: string, version: number): Promise<void> {
  validateMenuID(menuID);
  validateVersion(version);
  const response = await fetch(versionedPath(menuPath(menuID), version), {
    method: "DELETE",
    credentials: "same-origin",
    cache: "no-store",
  });
  const value = await readJson(response, "Could not delete this menu.");
  if (!isRecord(value) || value.status !== "menu_deleted") throw invalidResponse("Could not delete this menu.", response.status);
}

function validateCreateMenuInput(input: CreateMenuInput): void {
  if (!isRecord(input) || !isBoundedText(input.title.trim(), 160, 640, true) ||
      (input.note !== undefined && !isBoundedText(input.note, 4000, 16000, false))) throw invalidInput();
  const choice = input.creator_attribution;
  if (choice === undefined) return;
  if (!isRecord(choice)) throw invalidInput();
  if (choice.kind === "local_profile" || choice.kind === "unknown") return;
  if (choice.kind === "name_claim" && isBoundedText(choice.name.trim(), 80, 320, true)) return;
  throw invalidInput();
}

function validateEntryFields(input: UpdateMenuEntryFields): void {
  if ((input.label !== undefined && !isBoundedText(input.label, 80, 320, false)) ||
      (input.note !== undefined && !isBoundedText(input.note, 2000, 8000, false)) ||
      (input.serving_note !== undefined && !isBoundedText(input.serving_note, 160, 640, false))) throw invalidInput();
}

function validatePage(offset: number, limit: number): void {
  if (!isBoundedOffset(offset) || !isPositiveSafeInteger(limit) || limit > MENU_MAX_PAGE_SIZE) {
    throw new MenuApiError("The menu page request was invalid.", 400, "invalid_pagination");
  }
}

function validateVersion(version: number): void {
  if (!isPositiveSafeInteger(version)) throw invalidInput();
}

function validateRecipeID(id: string): void {
  if (!isOpaqueID(id)) throw invalidInput();
}

function validateMenuID(id: string): void {
  if (!isOpaqueID(id)) throw invalidInput();
}

function validateEntryID(id: string): void {
  if (!isOpaqueID(id)) throw invalidInput();
}

function menuPath(id: string): string {
  validateMenuID(id);
  return `/api/menus/${encodeURIComponent(id)}`;
}

function versionedPath(path: string, version: number): string {
  const params = new URLSearchParams({ version: String(version) });
  return `${path}?${params}`;
}

function jsonMutation(method: "POST" | "PUT", body: unknown): RequestInit {
  return {
    method,
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    cache: "no-store",
    body: JSON.stringify(body),
  };
}

async function readJson(response: Response, fallback: string, expectedStatus = 200): Promise<unknown> {
  if (response.status !== expectedStatus) {
    throw menuError(response.status, await readErrorCode(response), fallback);
  }
  try {
    return await response.json() as unknown;
  } catch {
    throw invalidResponse(fallback, response.status);
  }
}

function menuError(status: number, code: string | undefined, fallback: string): MenuApiError {
  const messages: Record<string, string> = {
    unauthorized: "Sign in to manage your private menus.",
    invalid_json: "The menu request was invalid.",
    invalid_menu: "The menu request was invalid.",
    invalid_pagination: "The menu page request was invalid.",
    not_found: "This menu is unavailable.",
    version_conflict: "This menu changed elsewhere. Reload it before saving.",
    menu_limit_reached: "The menu or entry limit has been reached.",
    recipe_unavailable: "This recipe is no longer available to add.",
    method_not_allowed: "This menu action is unavailable.",
    storage_error: "The menu service is unavailable. Try again later.",
  };
  return new MenuApiError(code ? (messages[code] ?? fallback) : fallback, status, code);
}

function invalidResponse(message: string, status = 200): MenuApiError {
  return new MenuApiError(message, status);
}

function invalidInput(): MenuApiError {
  return new MenuApiError("The menu request was invalid.", 400, "invalid_menu");
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isOpaqueID(value: unknown): value is string {
  return typeof value === "string" && /^[a-f0-9]{32}$/.test(value);
}

function isPositiveSafeInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0;
}

function isNonnegativeSafeInteger(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

function isBoundedOffset(value: unknown): value is number {
  return isNonnegativeSafeInteger(value) && value <= MENU_MAX_OFFSET;
}

function isBoundedText(value: unknown, maxRunes: number, maxBytes: number, required: boolean): value is string {
  if (typeof value !== "string" || value.includes("\0") || Array.from(value).length > maxRunes || new TextEncoder().encode(value).length > maxBytes) return false;
  return !required || (value.length > 0 && value.trim().length > 0);
}
