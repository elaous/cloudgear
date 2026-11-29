export function loops(o: Record<string, number>) {
  for (var k in o) {
    void k;
  }
  let a = 0;
  let b = 0;
  ({ a, b } = { a: 1, b: 2 });
  return k + a + b;
}
