// The provers' `main.js`: the built screen over a made-up hub, `hub.json` as a story's `given.hub` has it
// (ui/stories/FORMAT.md). No page that ships has this: web/src is its `main`.
import { open } from "./boot.js";

// The made-up data's own day, so its threads are as recent as the story has them.
const given = await (await fetch("hub.json")).json();
const CLOCK = given.clock ?? "2026-12-15T10:05:00Z";
// What the screen asked for, for a prover to read.
window.asked = [];
const beats = new Map();

open((deliver) => ({
  ask({ id, what, route, input, ms }) {
    // As the page that ships beats: at once, then every `ms`. The day stands still.
    if (what === "every") {
      const beat = () => deliver(id, 0, JSON.stringify({ now: Date.parse(CLOCK) }));
      beats.set(id, setInterval(beat, ms));
      return beat();
    }
    if (what === "stop") return clearInterval(beats.get(id));
    if (what === "do") return;
    const asked = JSON.parse(input);
    window.asked.push({ route, input: asked });
    let answer = given[route];
    if (answer?.cases) {
      const fits = (one) =>
        Object.entries(one.args).every(
          ([key, value]) => JSON.stringify(asked[key]) === JSON.stringify(value),
        );
      answer = answer.cases.find(fits)?.answer ?? answer.default ?? {};
    }
    const error = answer
      ? answer.error
      : { code: "unknown_route", message: `mock hub has no ${route}` };
    if (error)
      return deliver(
        id,
        2,
        JSON.stringify({ code: String(error.code), message: error.message, field: "" }),
      );
    if (answer.events)
      for (const { event, data } of answer.events)
        deliver(id, 1, `${event}\n${JSON.stringify(data)}`);
    else deliver(id, 0, JSON.stringify(answer.result ?? answer));
  },
}));
