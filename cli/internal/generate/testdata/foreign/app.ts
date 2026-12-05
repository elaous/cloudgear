import { FunctionRouter } from "@cloudgear/functions";

export async function hello() {
  return { ok: true };
}

const router = new FunctionRouter("aws");
router.url("GET", "/hello", hello);
router.url("POST", "/hook", { zip: "./hook.zip", architecture: "arm64" }, { public: true });
router.url("GET", "/hook/status", { zip: "./hook.zip", architecture: "arm64" });
