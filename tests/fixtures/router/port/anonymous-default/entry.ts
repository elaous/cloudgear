import { FunctionRouter } from "@cloudgear/functions";
import h from "./h";
const router = new FunctionRouter("aws");
router.url("GET", "/h", h);
