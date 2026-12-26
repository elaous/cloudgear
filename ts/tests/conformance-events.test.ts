import { describe, expect, test } from "bun:test";
import { assertBusName, assertEventSource, assertEventType, EventBus, type EventDriver, type EventProvider, type PublishedEvent } from "../packages/events";
import cases from "../../tests/conformance/events.json";
import { expand, withEnv } from "./conformance-support";

type Case = { in?: any; out?: unknown; error?: string };

function run(table: Case[], fn: (input: any) => unknown) {
  expect(table.length).toBeGreaterThan(0);
  for (const raw of table) {
    const c = expand(raw) as Case;
    if ("error" in c) expect(() => fn(c.in), String(c.in).slice(0, 40)).toThrow(c.error as string);
    else expect(fn(c.in), String(c.in).slice(0, 40)).toEqual(c.out);
  }
}

describe("events conformance", () => {
  test("busName", () => run(cases.busName, assertBusName));
  test("eventType", () => run(cases.eventType, assertEventType));
  test("eventSource", () => run(cases.eventSource, assertEventSource));

  test("publish checks types and sources", async () => {
    const bus = new EventBus("aws", { driver: { publish: async () => "id-1" } });
    const tables: [Case[], (value: string) => Promise<string>][] = [
      [cases.eventType, (type) => bus.publish(type, {})],
      [cases.eventSource, (source) => bus.publish("t", {}, { source })],
    ];
    for (const [table, publish] of tables) {
      for (const raw of table) {
        const c = expand(raw) as Case;
        if ("error" in c) await expect(publish(c.in), String(c.in).slice(0, 40)).rejects.toThrow(c.error as string);
        else expect(await publish(c.in)).toBe("id-1");
      }
    }
  });

  test("bus", () => {
    expect(cases.bus.length).toBeGreaterThan(0);
    for (const c of cases.bus) {
      const make = () => new EventBus(c.provider as EventProvider, "name" in c ? { name: c.name as string } : {});
      if ("error" in c) expect(make).toThrow(c.error as string);
      else expect(make).not.toThrow();
    }
  });

  test("envVar", () => {
    for (const c of cases.envVar) expect(EventBus.envVarFor(c.in)).toBe(c.out);
  });

  test("location", () => {
    expect(cases.location.length).toBeGreaterThan(0);
    for (const c of cases.location) {
      const bus = new EventBus("aws", "name" in c ? { name: c.name as string } : {});
      withEnv(EventBus.envVarFor(bus.name), "env" in c ? (c.env as string) : null, () => expect(bus.location).toBe(c.out));
    }
  });

  test("publish", async () => {
    expect(cases.publish.length).toBeGreaterThan(0);
    for (const raw of cases.publish) {
      const c = expand(raw);
      const events: PublishedEvent[] = [];
      const driver: EventDriver = { publish: async (event) => (events.push(event), "id-1") };
      const bus = new EventBus("aws", { driver });
      const publish = () => bus.publish(c.type, c.detail, "source" in c ? { source: c.source } : {});
      if ("error" in c) {
        await expect(publish(), c.type).rejects.toThrow(c.error);
        expect(events).toHaveLength(0);
        continue;
      }
      expect(await publish()).toBe("id-1");
      expect(events).toHaveLength(1);
      if (c.out !== true) expect({ source: events[0]!.source, type: events[0]!.type, detail: JSON.stringify(events[0]!.detail ?? null) }).toEqual(c.out);
      expect(events[0]!.bus).toBe("default");
    }
  });
});
