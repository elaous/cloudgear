namespace Inner {
  export function f() {
    return process.env.NS_V;
  }
}

export function usesNamespace() {
  return Inner.f();
}
