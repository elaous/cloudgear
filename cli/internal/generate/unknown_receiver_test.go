package generate

import "testing"

const untypedCall = `export default async function handler() {
  const load = (): any => 1;
  return load().run();
}
export const box = { run: () => 1 };
`

const wrappedByLoader = `export async function serve(load: () => Promise<{ default: () => unknown }>) {
  return await (await load()).default();
}
`

func TestUnknownReceiversWithoutResources(t *testing.T) {
	cases := []struct {
		name    string
		files   map[string]string
		refused bool
	}{
		{"handler that imports no cloudgear package", map[string]string{"handler.ts": untypedCall}, false},
		{"loaded handler that imports no cloudgear package", map[string]string{
			"serve.ts": wrappedByLoader,
			"real.ts":  `export default async function real() { return 1; }`,
			"handler.ts": `import { serve } from "./serve.ts";
export default async function handler() { return serve(() => import("./real.ts")); }
`}, false},
		{"handler that imports a store", map[string]string{"handler.ts": `import { sa } from "./stores.ts";
` + untypedCall}, true},
		{"store behind a literal import", map[string]string{
			"real.ts": `import { sa } from "./stores.ts";
export default async function real() { return sa.get("k"); }`,
			"serve.ts": wrappedByLoader,
			"handler.ts": `import { serve } from "./serve.ts";
export default async function handler() { return serve(() => import("./real.ts")); }
`}, true},
		{"store behind a required module", map[string]string{
			"real.ts":    `export { sa } from "./stores.ts";`,
			"handler.ts": `const real = require("./real.ts");` + "\n" + untypedCall,
		}, true},
		{"computed import", map[string]string{"handler.ts": `const path = "./other.ts";
export const later = () => import(path);
` + untypedCall}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := analyzeFiles(t, c.files)
			if refused := err != nil; refused != c.refused {
				t.Fatalf("refused = %v, want %v: %v", refused, c.refused, err)
			}
		})
	}
}
