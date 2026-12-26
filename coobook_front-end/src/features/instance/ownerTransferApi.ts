import { ownerTransferListSchema } from "../../apiModels.ts";
import type { OwnerTransfer, OwnerTransferCreatePayload } from "../../apiModels.ts";
import { readErrorCode, readReply } from "../../shared/reply.ts";

export type { OwnerTransfer } from "../../apiModels";

export class OwnerTransferApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
  ) {
    super(code);
    this.name = "OwnerTransferApiError";
  }
}

async function throwResponseError(response: Response): Promise<never> {
  throw new OwnerTransferApiError(response.status, await readErrorCode(response) ?? "request_failed");
}

export async function readOwnerTransfers(): Promise<OwnerTransfer[]> {
  const response = await fetch("/api/instance/owner-transfers", {
    cache: "no-store",
  });
  if (!response.ok) return throwResponseError(response);
  return (await readReply(response, ownerTransferListSchema, "Could not load instance ownership requests.")).transfers;
}

export async function createOwnerTransfer(targetUserID: string): Promise<void> {
  const response = await fetch("/api/instance/owner-transfers", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ target_user_id: targetUserID } satisfies OwnerTransferCreatePayload),
  });
  if (!response.ok) return throwResponseError(response);
}

export async function acceptOwnerTransfer(transferID: string): Promise<void> {
  const response = await fetch(
    `/api/instance/owner-transfers/${encodeURIComponent(transferID)}/accept`,
    { method: "POST" },
  );
  if (!response.ok) return throwResponseError(response);
}

export async function cancelOwnerTransfer(transferID: string): Promise<void> {
  const response = await fetch(
    `/api/instance/owner-transfers/${encodeURIComponent(transferID)}`,
    { method: "DELETE" },
  );
  if (!response.ok) return throwResponseError(response);
}
