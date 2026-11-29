import { FunctionRouter } from "@cloudgear/functions";
const router = new FunctionRouter("aws");
export function over(input: { id: string }): object;
export function over(input: any): object;
export function over(input: any) {
  return input;
}
router.url("GET", "/a/{id}", over);
