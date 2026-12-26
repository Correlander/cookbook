import { z } from "zod";

// The site's content security policy forbids code built at run time, which Zod
// would otherwise use to go faster.
z.config({ jitless: true });

/**
 * Checks what the server sent against the schema for it. A reply that doesn't
 * fit throws `failure`, the sentence the person sees, and says exactly which
 * field was wrong in the browser console.
 */
export function parseReply<Schema extends z.ZodType>(
  schema: Schema,
  value: unknown,
  failure: string,
): z.infer<Schema> {
  const result = schema.safeParse(value);
  if (result.success) return result.data;
  console.error(`Unexpected reply from the server.\n${z.prettifyError(result.error)}`);
  throw new Error(failure, { cause: result.error });
}

/** Reads and checks the body of a successful reply. */
export async function readReply<Schema extends z.ZodType>(
  response: Response,
  schema: Schema,
  failure: string,
): Promise<z.infer<Schema>> {
  return parseReply(schema, await response.json(), failure);
}

/** The machine-readable reason in a refusal, such as `version_conflict`. */
export async function readErrorCode(response: Response): Promise<string | undefined> {
  const body: unknown = await response.json().catch(() => null);
  return z.object({ error: z.string() }).safeParse(body).data?.error;
}
