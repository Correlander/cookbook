import { z } from "zod";
import { courseSchema } from "../../apiModels.ts";
import type { Course } from "../../apiModels.ts";
import { parseReply } from "../../shared/reply.ts";

export function parseCourse(value: unknown): Course {
  return parseReply(courseSchema, value, "Could not load this course.");
}

export function parseCourseList(value: unknown): Course[] {
  return parseReply(z.array(courseSchema), value, "Could not load courses.");
}
