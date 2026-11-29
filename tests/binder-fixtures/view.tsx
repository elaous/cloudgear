export function View({ name }: { name: string }) {
  return <div title={process.env.VIEW_V}>{name}</div>;
}
