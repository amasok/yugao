'use strict';
// A clock the test moves on, for the world (the worker, github.js's, a frame) it is run in
// before anything else: launch({ clock: true }) in lib.mjs. It goes as the real one does, until
// it is stopped; and ahead(ms) has the timers of that time run at once, in their order.
(() => {
  const g = globalThis, timers = new Map(), ears = new Set();
  const real = { now: Date.now.bind(Date) };
  for (const f of ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval']) real[f] = g[f].bind(g);
  let off = 0, held = null, last = 0;

  const now = () => held ?? real.now() + off;
  const to = time => {
    if (held !== null) held = Math.max(held, time);
    else off += Math.max(0, time - now());
  };

  function arm(id) {
    const t = timers.get(id);
    real.clearTimeout(t.real);
    if (held === null) t.real = real.setTimeout(() => fire(id), Math.max(0, t.at - now()));
  }
  function fire(id) {
    const t = timers.get(id);
    if (!t) return;
    if (t.every === undefined) timers.delete(id);
    else {
      t.at = Math.max(t.at + t.every, now());
      arm(id);
    }
    try {
      t.f(...t.args);
    } catch (e) {
      reportError(e);
    }
  }
  function add(f, ms, args, repeat) {
    const wait = Math.max(0, Number(ms) || 0), id = ++last;
    timers.set(id, { f, args, at: now() + wait, every: repeat ? Math.max(1, wait) : undefined });
    arm(id);
    for (const ear of [...ears]) ear();
    return id;
  }
  const clear = id => {
    real.clearTimeout(timers.get(id)?.real);
    timers.delete(id);
  };

  Date.now = now;
  g.setTimeout = (f, ms, ...args) => add(f, ms, args, false);
  g.setInterval = (f, ms, ...args) => add(f, ms, args, true);
  g.clearTimeout = g.clearInterval = clear;

  g.clock = {
    real,
    // stop has the time stand still but for ahead.
    stop() {
      held = now();
      for (const t of timers.values()) real.clearTimeout(t.real);
    },
    // ahead moves the time on by ms. What a timer begins goes on before the next one runs.
    async ahead(ms) {
      const end = now() + ms;
      for (;;) {
        const [id, t] = [...timers].reduce((a, b) => b[1].at < (a[1]?.at ?? Infinity) ? b : a, []);
        if (!t || t.at > end) break;
        to(t.at);
        fire(id);
        await new Promise(next => real.setTimeout(next));
      }
      to(end);
      for (const id of timers.keys()) arm(id);
    },
    // waiting is how long the timer that is over ms away has to go, once there is one.
    waiting(ms) {
      return new Promise(ok => {
        const look = () => {
          const left = [...timers.values()].map(t => t.at - now()).find(n => n > ms);
          if (left === undefined) return;
          ears.delete(look);
          ok(left);
        };
        ears.add(look);
        look();
      });
    },
  };
})();
