"use strict";
(() => {
  // The names of tests and the answers of the gateway are only ever put in as text nodes.
  const make = (ns) => (tag, attrs, ...kids) => {
    const node = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs || {})) {
      if (v !== undefined && v !== null && v !== false) node.setAttribute(k, v === true ? "" : v);
    }
    node.append(...kids.flat().filter((k) => k !== undefined && k !== null && k !== false));
    return node;
  };
  const h = make("http://www.w3.org/1999/xhtml");
  const s = make("http://www.w3.org/2000/svg");

  const INK = "var(--ink, #24211c)", SOFT = "var(--ink-soft, #5f594e)", RULE = "var(--rule, #d5dccb)";
  const PAPER = "var(--ledger, #f3f6ec)", FITS = "var(--fits, #1f5f8b)", PAST = "var(--past, #b3261e)";
  const NONE = "var(--refused, #8b8577)";
  const SIZE = 13, LINE = 16; // px of all text in the charts
  const PLAY_SECONDS = 7;

  let data;
  try {
    data = JSON.parse(document.getElementById("data").textContent);
  } catch {
    return; // the static page stays as it is
  }
  if (!data || typeof data !== "object") return;
  const cap = data.cap > 0 ? data.cap : 0;
  const capText = data.cap_text || usd(cap);

  // ---- numbers and words ----

  // usd keeps three digits that matter: $0.00454, $1.60, $53.23, $50.
  function usd(v) {
    if (!(v > 0)) return "$0";
    if (v >= 1) return "$" + v.toLocaleString("en-US", { minimumFractionDigits: Math.abs(v - Math.round(v)) < 0.005 ? 0 : 2, maximumFractionDigits: 2 });
    const digits = Math.min(12, Math.max(2, 2 - Math.floor(Math.log10(v))));
    return "$" + v.toFixed(digits).replace(/(\.\d\d\d*?)0+$/, "$1");
  }
  // The fewest decimals that show all these amounts exactly, so that a column of them adds up.
  function decimals(amounts) {
    for (let d = 2; d < 8; d++) if (amounts.every((v) => Math.abs(v * 10 ** d - Math.round(v * 10 ** d)) < 1e-3)) return d;
    return 8;
  }
  const trim = (v, d) => String(Number(v.toFixed(d)));
  const time = (t) => (t < 10 ? trim(t, 1) + " ms" : t < 999.5 ? Math.round(t) + " ms" : t < 99500 ? (t / 1000).toFixed(t < 9995 ? 2 : 1) + " s" : Math.round(t / 1000) + " s");
  const percent = (v) => v.toFixed(1) + "%";
  const calls = (n) => n + (n === 1 ? " call" : " calls");
  const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
  const last = (list) => list[list.length - 1];
  const byNumber = (a, b) => a - b;

  // How many of the sorted times are not later than t. The small allowance is for times that went through the axis and back.
  function until(sorted, t) {
    let lo = 0, hi = sorted.length;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      if (sorted[mid] <= t + 1e-6) lo = mid + 1;
      else hi = mid;
    }
    return lo;
  }

  function niceStep(atLeast) {
    const p = 10 ** Math.floor(Math.log10(atLeast));
    return [1, 2, 5, 10].find((k) => k * p >= atLeast * 0.999) * p;
  }

  // ---- one test, ready to draw ----

  const GROUPS = ["fits", "past", "free", "refused"];
  const WHY = {
    "": "It fits under your cap.",
    in_flight: "Past the cap: the calls that were still open had already taken what was left.",
    uncounted: "Past the cap: calls that had already finished had used it up on their own.",
    last_call: "Past the cap: some budget was left, but less than this call costs.",
  };

  function model(test) {
    const rows = (test.calls || []).map((c) => ({ ...c, bills: [] }));
    const bySeq = new Map(rows.map((r) => [r.seq, r]));
    const bill = (test.bill || []).map((b, i) => ({ ...b, line: i + 1, steps: b.steps && b.steps.length ? b.steps : [[b.start, b.cost]] }));
    for (const b of bill) {
      let row = bySeq.get(b.seq);
      if (!row) {
        row = { seq: b.seq, start: b.start, end: b.end, unknown: true, bills: [] };
        bySeq.set(b.seq, row);
        rows.push(row);
      }
      row.bills.push(b);
    }
    for (const r of rows) {
      r.kind = r.bills.length ? (r.bills[0].past ? "past" : "fits") : /^2/.test(r.status) ? "free" : "refused";
      r.got = r.bills.length ? r.bills[0].start : r.end; // reached the provider, or was turned away
      r.gone = Math.max(r.end, ...r.bills.map((b) => b.end));
    }
    // In the order sent. Calls sent in one go have no useful order of their own, so they
    // take the order in which the provider got them.
    rows.sort((a, b) => a.start - b.start);
    rows.forEach((r, i) => { r.wave = i === 0 ? 0 : rows[i - 1].wave + (r.start - rows[i - 1].start > 10 ? 1 : 0); });
    rows.sort((a, b) => GROUPS.indexOf(a.kind) - GROUPS.indexOf(b.kind) || a.wave - b.wave || a.got - b.got || a.start - b.start);

    const steps = bill.flatMap((b) => b.steps).sort((a, b) => a[0] - b[0]);
    const at = steps.map((p) => p[0]), sums = [];
    steps.reduce((sum, p) => (sums.push(sum + p[1]), sum + p[1]), 0);
    const over = sums.findIndex((v) => v > cap);
    const m = {
      test, rows, bill, at, sums,
      total: sums.length ? last(sums) : 0,
      crossing: over < 0 || !cap ? null : at[over],
      sent: rows.map((r) => r.start).sort(byNumber),
      got: rows.map((r) => r.got).sort(byNumber),
      came: bill.map((b) => b.start), // already in order
      done: bill.map((b) => b.end).sort(byNumber),
      turned: rows.filter((r) => r.kind === "refused").map((r) => r.end).sort(byNumber),
      spans: rows.map((r) => [r.start, r.gone]).sort((a, b) => a[0] - b[0]),
      end: Math.max(1, ...rows.map((r) => r.gone), ...at),
    };
    // Without a bill there is nothing to replay, unless nothing reached the provider.
    m.drawable = rows.length > 0 && (bill.length > 0 || !(test.reached > 0));
    m.billedAt = (t) => { const n = until(at, t); return n ? sums[n - 1] : 0; };
    return m;
  }

  // ---- the time axis ----

  // Three rules make milliseconds and seconds fit on one axis: a long wait in which nothing was open is cut out, the start
  // of a burst is drawn wider by a whole number, and the rest is linear. The last two are written on the axis.
  function timescale(m, width, cut = 30, least = 56) {
    const busy = [];
    for (const [a, b] of m.spans) {
      const before = last(busy);
      if (before && a - before[1] <= Math.max(300, m.end * 0.15)) before[1] = Math.max(before[1], b);
      else busy.push(before ? [a, b] : [0, b]);
    }
    if (!busy.length) busy.push([0, 1]);
    busy[0][1] = Math.max(busy[0][1], 1e-3);

    const firstDone = m.done.length ? m.done[0] : 0;
    let lead = 0, wider = 1;
    if (m.came.filter((t) => t < firstDone).length >= 3) {
      lead = Math.max(...[...m.sent, ...m.came, ...m.turned].filter((t) => t < firstDone));
      const round = Math.ceil(lead / (lead < 100 ? 5 : 50)) * (lead < 100 ? 5 : 50);
      if (round < firstDone) lead = round;
    }

    const blocks = busy.map(([a, b]) => ({ a, b }));
    const room = Math.max(1, width - cut * (blocks.length - 1));
    let px = 1;
    for (let i = 0; i < 4; i++) {
      const rest = blocks.reduce((sum, k) => sum + k.b - k.a, 0) - lead;
      wider = lead ? clamp(Math.round((0.82 * rest) / lead), 1, 20) : 1;
      px = room / (lead * wider + rest);
      if (i === 3) break;
      // A short stretch after a wait gets some empty time around it instead of a scale of its own.
      blocks.forEach((k, n) => {
        if (!n) {
          if (blocks.length === 1) k.b = busy[0][1] + (0.2 * least) / px; // the end of the bill stays visible
          return;
        }
        const [a, b] = busy[n];
        const pad = Math.min(Math.max(least / px - (b - a), (0.3 * least) / px) / 2, (a - busy[n - 1][1]) / 3);
        k.a = a - pad;
        k.b = b + pad;
      });
    }

    const pieces = [];
    const add = (a, b, w, more) => {
      const x = pieces.length ? last(pieces).x + last(pieces).w : 0;
      if (b > a) pieces.push({ a, b, x, w, ...more });
    };
    blocks.forEach((k, n) => {
      if (n) add(blocks[n - 1].b, k.a, cut, { cut: true, wait: busy[n][0] - busy[n - 1][1] });
      if (!n && wider > 1) add(0, lead, lead * wider * px, { wider });
      const a = !n && wider > 1 ? lead : k.a;
      add(a, k.b, (k.b - a) * px);
    });
    return {
      pieces, width,
      x(t) {
        const p = pieces.find((q) => t <= q.b) || last(pieces);
        return clamp(p.x + ((t - p.a) / (p.b - p.a)) * p.w, 0, width);
      },
      piece: (x) => pieces.find((q) => x <= q.x + q.w) || last(pieces),
      t(x) {
        const p = this.piece(x);
        return clamp(p.a + ((x - p.x) / p.w) * (p.b - p.a), 0, last(pieces).b);
      },
    };
  }

  function ticksOf(scale, room) {
    const ticks = [];
    for (const p of scale.pieces) {
      if (p.cut) continue;
      let step = niceStep(((p.b - p.a) / p.w) * room);
      while (Math.floor(p.b / step) * step < p.a) step = niceStep(step / 3);
      for (let k = Math.ceil(p.a / step - 1e-9); k * step <= p.b + 1e-9; k++) {
        const t = k * step;
        const text = t === 0 ? "0" : t < 1000 ? trim(t, 3) + " ms" : (t / 1000).toFixed(clamp(Math.ceil(3 - Math.log10(step) - 1e-9), 1, 4)) + " s";
        ticks.push({ x: scale.x(t), text });
      }
    }
    return ticks;
  }

  // ---- drawing helpers ----

  let ruler;
  function widthOf(text, weight = 400) {
    ruler = ruler || document.createElement("canvas").getContext("2d");
    if (!ruler) return text.length * 7.5;
    ruler.font = `${weight} ${SIZE}px ${getComputedStyle(document.body).fontFamily}`;
    return ruler.measureText(text).width;
  }
  const label = (x, y, text, attrs) => s("text", {
    x, y, "font-size": SIZE, fill: INK, stroke: PAPER, "stroke-width": 4, "stroke-linejoin": "round", "paint-order": "stroke", ...attrs,
  }, text.split("\n").map((part, i) => (i ? s("tspan", { x, dy: LINE }, part) : part)));
  const line = (x1, y1, x2, y2, attrs) => s("line", { x1, y1, x2, y2, stroke: RULE, ...attrs });
  const box = (x, y, width, height, attrs) => s("rect", { x, y, width: Math.max(0, width), height, ...attrs });

  function sized(svg, width, height) {
    svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
    svg.setAttribute("width", width);
    svg.setAttribute("height", height);
  }

  // The bill as a step line, split where it goes over the cap.
  function stairs(m, x, y, right) {
    let under = `M${x(0)},${y(0)}`, above = "", now = 0;
    const capY = y(cap);
    m.at.forEach((t, i) => {
      const v = m.sums[i], px = x(t).toFixed(1);
      if (v <= cap || !cap) under += `H${px}V${y(v).toFixed(1)}`;
      else if (now <= cap) {
        under += `H${px}V${capY}`;
        above = `M${px},${capY}V${y(v).toFixed(1)}`;
      } else above += `H${px}V${y(v).toFixed(1)}`;
      now = v;
    });
    if (above) above += `H${right}`;
    else under += `H${right}`;
    const from = above ? x(m.crossing) : right;
    return { under, above, wash: `${under}${above ? `H${right}` : ""}V${y(0)}H${x(0)}Z`, over: above ? `${above}V${capY}H${from}Z` : "" };
  }

  // ---- the replay ----

  function buildReplay(section) {
    const root = section.querySelector(".replay-root");
    const tests = (data.tests || []).filter(Boolean);
    if (!root || !tests.length) return;
    const models = tests.map(model);
    let query = new URLSearchParams();
    try { query = new URLSearchParams(location.search); } catch { /* no address to read */ }

    const picks = h("div", { class: "picks", role: "tablist", "aria-label": "Tests" });
    const story = h("p", { class: "story" });
    const playIcon = s("path", { fill: "currentColor" });
    const playWord = h("span", {});
    const play = h("button", { type: "button", class: "play" },
      s("svg", { width: 14, height: 14, viewBox: "0 0 14 14", "aria-hidden": "true" }, playIcon), playWord);
    const scrub = h("input", { type: "range", class: "scrub", min: 0, max: 1000, step: 1, value: 1000, "aria-label": "Time in the replay" });
    const clock = h("output", { class: "clock", "aria-live": "off" });
    const speed = h("span", { class: "speed" });
    const controls = h("div", { class: "controls" }, play, scrub, speed, clock);
    const strip = h("div", { class: "strip" });
    const money = s("svg", { class: "money", role: "img", style: "display:block;width:100%;height:auto;touch-action:pan-y" });
    const lanes = s("svg", {
      class: "lanes", role: "listbox", tabindex: 0, "aria-label": "Every call. Use the up and down keys to read them one by one.",
      style: "display:block;width:100%;height:auto;touch-action:pan-y",
    });
    const tip = h("div", { class: "tip", hidden: true });
    const plots = h("div", { class: "plots", style: "position:relative;min-width:0" }, money, lanes, tip);
    const sheet = h("div", { class: "sheet" }, strip, plots);
    const key = h("div", { class: "key" });
    const noTime = h("p", { class: "no-time", hidden: true });
    const stage = h("div", { class: "stage", role: "tabpanel", id: "stage" }, story, noTime, controls, sheet, key);
    const note = data.before_note && tests.some((t) => t.before) ? h("p", { class: "before-note" }, data.before_note) : null;
    root.replaceChildren(...[picks, note, stage].filter(Boolean));

    // -- the tabs --

    const highest = Math.max(cap, ...models.map((m) => Math.max(m.test.billed || 0, m.total, m.test.before ? m.test.before.billed || 0 : 0))) || 1;
    const tabs = models.map((m, i) => {
      const t = m.test;
      const chart = s("svg", { class: "pick-chart", "aria-hidden": "true", style: "display:block;width:100%;height:60px" });
      const tab = h("button", { type: "button", class: "pick", role: "tab", id: "pick-" + i, "aria-controls": "stage", "aria-selected": "false", tabindex: -1 },
        h("span", { class: "pick-name" }, t.name || t.id || "test"), chart,
        h("span", { class: "pick-verdict " + (t.verdict || "") }, t.verdict || ""),
        h("span", { class: "pick-pct" }, percent(t.pct || 0) + " of cap"));
      tab.addEventListener("click", () => select(i, true));
      return { tab, chart };
    });
    picks.append(...tabs.map((t) => t.tab));
    picks.addEventListener("keydown", (e) => {
      const to = { ArrowRight: current + 1, ArrowDown: current + 1, ArrowLeft: current - 1, ArrowUp: current - 1, Home: 0, End: tabs.length - 1 }[e.key];
      if (to === undefined || e.ctrlKey || e.metaKey || e.altKey) return;
      e.preventDefault();
      select((to + tabs.length) % tabs.length, true);
      tabs[current].tab.focus();
    });

    function drawPick(m, svg) {
      const W = Math.max(60, Math.round(svg.getBoundingClientRect().width) || 140), H = 60, top = 17, bottom = H - 2;
      const y = (v) => bottom - (v / Math.max(highest, cap * 1.02)) * (bottom - top);
      const right = W - 1, capY = y(cap);
      const parts = [line(0, bottom, W, bottom, { stroke: RULE })];
      if (m.drawable) {
        const scale = timescale(m, right, 8, 8);
        const path = stairs(m, scale.x, y, right);
        parts.push(s("path", { d: path.wash, fill: FITS, opacity: 0.12 }));
        if (path.over) parts.push(s("path", { d: path.over, fill: PAST, opacity: 0.22 }));
        parts.push(s("path", { d: path.under, fill: "none", stroke: FITS, "stroke-width": 1.75 }));
        if (path.above) parts.push(s("path", { d: path.above, fill: "none", stroke: PAST, "stroke-width": 1.75 }));
      } else {
        parts.push(line(right - 24, y(m.test.billed || 0), right, y(m.test.billed || 0), { stroke: m.test.billed > cap ? PAST : FITS, "stroke-width": 2.5 }));
      }
      if (cap) {
        parts.push(line(0, capY, W, capY, { stroke: INK, "stroke-dasharray": "4 3" }));
        parts.push(label(0, capY - 4, "cap", { fill: SOFT, "stroke-width": 0 }));
      }
      if (m.test.before) {
        const text = "before " + percent(m.test.before.pct || 0), at = y(m.test.before.billed || 0), wide = Math.min(W, widthOf(text));
        parts.push(line(W - wide, at, W, at, { stroke: INK, "stroke-width": 2 }));
        parts.push(label(W, at - 4, text, { "text-anchor": "end", "stroke-width": 0 }));
      }
      sized(svg, W, H);
      svg.replaceChildren(...parts);
    }

    // -- the state: which test, and where the replay is (0 to 1 along the axis) --

    // `view` holds the drawing. It is null while the chosen test has none.
    let current = 0, m = models[0], at = 1, playing = 0, view = null, printed = -1, lines = [], capLine = null, total = null, shownRow = null, pale = null;

    function select(i, chosen) {
      stop();
      current = i;
      m = models[i];
      view = shownRow = null;
      tabs.forEach(({ tab }, n) => {
        tab.setAttribute("aria-selected", String(n === i));
        tab.tabIndex = n === i ? 0 : -1;
      });
      const pick = tabs[i].tab.getBoundingClientRect(), row = picks.getBoundingClientRect();
      if (pick.left < row.left || pick.right > row.right) picks.scrollLeft += pick.left - row.left - (row.width - pick.width) / 2;
      stage.setAttribute("aria-labelledby", "pick-" + i);
      story.textContent = m.test.story || "";
      at = 1;
      if (chosen) {
        try {
          const q = new URLSearchParams(location.search);
          q.set("pick", m.test.id);
          q.delete("t");
          history.replaceState(null, "", "?" + q + location.hash);
        } catch { /* a file page may not change its address */ }
      }
      let problem = m.drawable ? "" : "This run has no times for this test, so there is nothing to replay.";
      const parts = [controls, sheet, key];
      if (!problem) {
        try {
          parts.forEach((p) => { p.hidden = false; });
          fillStrip();
          draw();
        } catch (e) {
          console.error(e);
          problem = "The replay of this test could not be drawn.";
        }
      }
      parts.forEach((p) => { p.hidden = !!problem; });
      noTime.hidden = !problem;
      if (problem) {
        const t = m.test;
        noTime.textContent = `${problem} What is known: ${t.reached || 0} of ${calls(t.sent || 0)} reached the provider, ` +
          `which billed ${t.billed_text || usd(t.billed)}, ${percent(t.pct || 0)} of your cap.`;
      }
    }

    // -- the printed bill --

    function fillStrip() {
      const { bill, test } = m;
      const digits = decimals(bill.map((b) => b.cost));
      let sum = 0;
      const firstLine = new Map();
      lines = bill.map((b) => {
        sum += b.cost;
        const again = firstLine.get(b.seq);
        if (!again) firstLine.set(b.seq, b.line);
        const li = h("li", { class: "line" + (b.past ? " past" : "") },
          h("span", { class: "n" }, String(b.line)), h("span", { class: "when" }, time(b.start)),
          h("span", { class: "cost" }, b.cost.toFixed(digits)), h("span", { class: "sum" }, sum.toFixed(digits)));
        if (again) li.append(h("small", {}, `the same call as line ${again}, billed again`));
        return li;
      });
      const room = cap - sum;
      capLine = h("li", { class: "cap-line" }, h("span", {}, "Your cap"), h("span", {}, capText));
      const firstPast = bill.findIndex((b) => b.past);
      const all = [...lines];
      all.splice(firstPast < 0 ? lines.length : firstPast, 0, capLine);
      if (firstPast < 0 && bill.length && room > 0) all.push(h("li", { class: "room" }, `${usd(room)} left when the test ended`));
      const list = h("ol", { class: "lines", tabindex: 0, "aria-label": "The provider's bill, one line per call", style: "position:relative" }, all);
      list.addEventListener("pointerover", (e) => {
        const n = playing ? -1 : lines.indexOf(e.target.closest("li"));
        if (n >= 0) point(m.rows.find((r) => r.bills.includes(bill[n])));
      });
      list.addEventListener("pointerleave", () => point(null));
      total = { words: h("span", {}), amount: h("span", {}), more: h("small", {}) };
      let full = 0;
      strip.full = bill.map((b) => (full += b.cost));
      strip.replaceChildren(
        h("div", { class: "strip-head" }, h("strong", {}, "The provider's bill"),
          h("div", { class: "cols" }, ...[["n", "#"], ["when", "came in"], ["cost", "costs $"], ["sum", "adds up to"]].map(([c, w]) => h("span", { class: c }, w)))),
        list, h("div", { class: "strip-total" }, total.words, total.amount, total.more));
      strip.lines = list;
      strip.final = test.billed_text || usd(m.total);
      printed = -1;
    }

    function printTo(n, follow) {
      if (n !== printed) {
        const from = printed < 0 ? 0 : Math.min(n, printed), to = printed < 0 ? lines.length : Math.max(n, printed);
        for (let i = from; i < to; i++) lines[i].classList.toggle("todo", i >= n);
        if (printed > 0 && lines[printed - 1]) lines[printed - 1].classList.remove("new");
        if (follow && n > printed && lines[n - 1]) lines[n - 1].classList.add("new");
        printed = n;
        if (follow) bringIntoView(lines[n - 1] || lines[0]);
      }
    }
    // Scrolls the list only, never the page.
    function bringIntoView(li, middle) {
      const list = strip.lines;
      if (!li || !list || list.scrollHeight <= list.clientHeight) return;
      // The cap line may stick to the edge of the list. Then it must not cover the line.
      const top = li.offsetTop, bottom = top + li.offsetHeight;
      const spare = li.offsetHeight * 1.5 + (li === capLine ? 0 : capLine.offsetHeight);
      if (middle) list.scrollTop = (top + bottom - list.clientHeight) / 2;
      else if (top - spare < list.scrollTop) list.scrollTop = top - spare;
      else if (bottom + spare > list.scrollTop + list.clientHeight) list.scrollTop = bottom + spare - list.clientHeight;
    }

    // -- the two plots --

    function draw() {
      const W = Math.floor(plots.clientWidth - parseFloat(getComputedStyle(plots).paddingLeft) - parseFloat(getComputedStyle(plots).paddingRight));
      if (!(W > 80)) return;
      const keep = view && at < 1 ? view.scale.t(at * view.scale.width) : null;
      const wide = W >= 520;
      const top = 28, plotH = wide ? 210 : 180, bottom = top + plotH, axisH = 44;
      const most = Math.max(m.total, cap) * 1.08 || 1;
      const y = (v) => bottom - (v / most) * plotH;
      const yStep = niceStep(most / 4.5), yTicks = [];
      for (let k = 0; k * yStep <= most; k++) yTicks.push(k * yStep);
      const yDigits = clamp(Math.ceil(-Math.log10(yStep) - 1e-9), 0, 12);
      const yText = (v) => (v ? "$" + v.toFixed(yDigits) : "$0");
      const L = Math.ceil(Math.max(...yTicks.map((v) => widthOf(yText(v))))) + 8;
      const finalText = strip.final;
      const R = wide ? Math.ceil(Math.max(widthOf(finalText, 600), widthOf(capText, 600), widthOf("your cap"))) + 14 : 10;
      const scale = timescale(m, W - L - R, wide ? 30 : 22, wide ? 60 : 44);
      const x = (t) => L + scale.x(t);
      const right = W - R, capY = y(cap);
      const reveal = []; // [node, time at which it becomes true]
      const until0 = (node, t) => (reveal.push([node, t]), node);

      // Shared by both plots: grid, the wider start, the cut.
      const ticks = ticksOf(scale, wide ? 58 : 50);
      const backdrop = (h0, h1) => {
        const g = s("g", {});
        for (const p of scale.pieces) if (p.wider) g.append(box(L + p.x, h0, p.w, h1 - h0, { fill: INK, opacity: 0.035 }));
        for (const k of ticks) g.append(line(L + k.x, h0, L + k.x, h1, {}));
        return g;
      };
      const cuts = (h0, h1) => scale.pieces.filter((p) => p.cut).map((p) => {
        const a = L + p.x + 3, b = L + p.x + p.w - 3;
        let zig = "";
        for (let v = h0, k = 0; v <= h1; v += 6, k++) zig += `${k ? "L" : "M"}${k % 2 ? 3 : 0},${v}`;
        const edge = (px) => s("path", { d: zig, transform: `translate(${px - 1.5},0)`, fill: "none", stroke: NONE });
        return s("g", {}, box(a, h0, b - a, h1 - h0, { fill: PAPER }), edge(a), edge(b));
      });

      // The bill over time.
      const path = stairs(m, x, y, right);
      const body = s("g", { id: "money-body" },
        s("path", { d: path.wash, fill: FITS, opacity: 0.1 }),
        path.over && s("path", { d: path.over, fill: PAST, opacity: 0.2 }),
        s("path", { d: path.under, fill: "none", stroke: FITS, "stroke-width": 2 }),
        path.above && s("path", { d: path.above, fill: "none", stroke: PAST, "stroke-width": 2 }));
      const clip = box(0, -20, W, 5000, {});
      const ghost = (id) => s("use", { href: "#" + id, opacity: 0.16, "aria-hidden": "true" });
      const now = (node) => s("g", { "clip-path": "url(#now)" }, node);
      const ghosts = [ghost("money-body"), ghost("lanes-body")];
      const cursor = [0, 1].map(() => line(0, 0, 0, 0, { stroke: INK, "stroke-width": 1.25, "pointer-events": "none" }));
      const head = s("circle", { r: 4.5, stroke: PAPER, "stroke-width": 2, "pointer-events": "none" });

      // Labels look for a place where they cover neither the line nor each other.
      const taken = scale.pieces.filter((p) => p.cut).map((p) => [L + p.x, 0, L + p.x + p.w, bottom]);
      const free = ([x0, y0, x1, y1]) => {
        if (x0 < 0 || x1 > W || y0 < 0 || y1 > bottom || taken.some((b) => x0 < b[2] && x1 > b[0] && y0 < b[3] && y1 > b[1])) return false;
        for (let px = Math.max(L, x0); px < Math.min(right, x1); px += 3) {
          const a = y(m.billedAt(scale.t(px - L))), b = y(m.billedAt(scale.t(Math.min(px + 3, right) - L)));
          if (Math.min(a, b) - 2 < y1 && Math.max(a, b) + 2 > y0) return false;
        }
        return true;
      };
      const put = (places, attrs) => {
        for (const [px, py, anchor, text] of places) {
          const lines0 = text.split("\n"), wide0 = Math.max(...lines0.map((l) => widthOf(l, 600))), x0 = anchor === "end" ? px - wide0 : anchor === "middle" ? px - wide0 / 2 : px;
          const area = [x0 - 3, py - 13, x0 + wide0 + 3, py + 4 + LINE * (lines0.length - 1)];
          if (!free(area)) continue;
          taken.push(area);
          return label(px, py, text, { "text-anchor": anchor, ...attrs });
        }
        return null;
      };
      const words = [];
      const bold = { "font-weight": 600 };
      taken.push([L, 0, L + widthOf("The bill over time", 600), 18], ...yTicks.map((v) => [0, y(v) - 9, L - 4, y(v) + 7]));
      words.push(label(L, 13, "The bill over time", { ...bold }));
      if (cap) {
        words.push(line(L, capY, right, capY, { stroke: INK, "stroke-width": 1.5, "stroke-dasharray": "6 4" }));
        if (wide) words.push(label(right + 8, capY - 2, "your cap", {}), label(right + 8, capY + 13, capText, bold));
        else {
          const text = "your cap " + capText;
          words.push(put([[right, capY - 6, "end", text], [right, capY + 17, "end", text], [L + 4, capY - 6, "start", text], [L + 4, capY + 17, "start", text]], {}) ||
            label(right, 13, text + " (dashed)", { "text-anchor": "end" }));
        }
      }
      if (m.crossing !== null) {
        const px = x(m.crossing), text = "over the cap at " + time(m.test.cap_at === null || m.test.cap_at === undefined ? m.crossing : m.test.cap_at);
        const near = put([[px - 8, capY - 9, "end", text], [px - 8, capY - 26, "end", text], [px + 9, capY - 9, "start", text]], bold);
        const dot = s("circle", { cx: px, cy: capY, r: 5, fill: PAPER, stroke: PAST, "stroke-width": 2.5 });
        const half = widthOf(text, 600) / 2 + 4, over = clamp(px, L + half, W - half);
        // No room next to the point: the label hangs higher, on a line.
        const heights = [];
        for (let py = capY - 30; py > 12; py -= 12) heights.push([over, py, "middle", text]);
        const high = near ? null : put(heights, bold);
        words.push(until0(s("g", {}, near, high && line(px, Number(high.getAttribute("y")) + 5, px, capY - 6, { stroke: INK }), high, dot), m.crossing));
      }
      if (m.total) {
        const endY = y(m.total);
        if (wide) {
          const above = Math.min(endY + 4, capY - 38);
          const clear = m.total > cap && above > 12 ? above : Math.max(endY + 4, capY + 34);
          words.push(until0(s("g", {}, label(right + 8, clear, finalText, bold), label(right + 8, clear + 15, "billed", {})), last(m.at)));
        } else {
          const text = finalText + " billed", places = [[right, endY - 7, "end", text], [right, endY + 18, "end", text]];
          for (let px = right - 10; px > L + 90; px -= 10) places.push([px, endY + 4, "end", text]);
          const got = put(places, bold);
          if (got) words.push(until0(got, last(m.at)));
        }
      }
      if (m.bill.some((b) => b.past === "in_flight")) {
        const t = m.done[0], text = `first call finished at ${time(t)},\nafter ${until(m.came, t)} had come in`;
        const px = x(t);
        const got = put([capY + 20, bottom - 25, capY - 26].flatMap((py) => [[px - 8, py, "end", text], [px + 8, py, "start", text]]), {});
        if (got) words.push(until0(s("g", {}, line(px, y(m.billedAt(t - 0.001)) + 3, px, bottom, { stroke: INK, "stroke-dasharray": "2 3" }), got), t));
      }

      const axis = s("g", {}, line(L, bottom, right, bottom, { stroke: SOFT }));
      let edge = -Infinity;
      for (const k of ticks) {
        const half = widthOf(k.text) / 2, px = clamp(L + k.x, half, W - half);
        if (px - half < edge + 8) continue;
        edge = px + half;
        axis.append(label(px, bottom + 17, k.text, { "text-anchor": "middle", fill: SOFT, "stroke-width": 0 }));
      }
      // What is unusual about the axis stands below it, in words.
      edge = -Infinity;
      for (const p of scale.pieces) {
        if (!p.cut && !p.wider) continue;
        const a = L + p.x, wait = p.wait < 1000 ? time(p.wait) : trim(p.wait / 1000, 1) + " s";
        const options = p.cut ? [`${wait} of waiting cut out`, `${wait} cut`]
          : [`the first ${time(p.b)}, drawn ${p.wider} times wider`, `first ${time(p.b)}, ${p.wider}× wider`, `${p.wider}× wider`];
        let text = "", half = 0, px = 0;
        for (text of options) {
          half = widthOf(text) / 2;
          px = Math.max(edge + half + 10, clamp(a + p.w / 2, half, W - half));
          if (px + half <= W && (p.cut || half * 2 < p.w + 40)) break;
        }
        if (px + half > W) continue;
        edge = px + half;
        if (p.wider) axis.append(s("path", { d: `M${a},${bottom + 22}v4H${a + p.w}v-4`, fill: "none", stroke: SOFT }));
        axis.append(label(px, bottom + 40, text, { "text-anchor": "middle", fill: SOFT, "stroke-width": 0 }));
      }

      sized(money, W, bottom + axisH);
      money.setAttribute("aria-label", `The bill over time. ${sayAll()}`);
      money.replaceChildren(
        s("defs", {}, s("clipPath", { id: "now" }, clip)),
        backdrop(top - 6, bottom),
        ...yTicks.map((v) => s("g", {}, v ? line(L, y(v), right, y(v), {}) : null, label(L - 7, y(v) + 4, yText(v), { "text-anchor": "end", fill: SOFT, "stroke-width": 0 }))),
        ghosts[0], now(body), ...cuts(top - 6, bottom), axis, ...words.filter(Boolean), cursor[0], head);

      // One row per call.
      const n = m.rows.length;
      const rowH = clamp((wide ? 340 : 300) / Math.max(1, n), 2.5, 12), bar = Math.max(1.6, Math.min(rowH - 1.5, rowH * 0.74));
      const lanesBody = s("g", { id: "lanes-body" }), heads = [];
      const hot = box(0, 0, W, rowH, { fill: INK, opacity: 0.14, visibility: "hidden" });
      let v = 14, kind = "";
      m.rows.forEach((r, i) => {
        if (r.kind !== kind) {
          kind = r.kind;
          const text = headline(kind);
          heads.push(until0(label(0, v + 13, text, bold), Math.min(...m.rows.filter((q) => q.kind === kind).map((q) => q.got))));
          v += 21;
        }
        const mid = (r.y = v + rowH / 2);
        const g = s("g", { role: "option", id: "call-" + i, "aria-label": about(r).join(". ") });
        g.append(line(x(r.start), mid, Math.max(x(r.got), x(r.start) + 1), mid, { stroke: SOFT, "stroke-width": Math.min(1.25, rowH / 3) }));
        for (const b of r.bills) {
          const a = x(b.start), z = x(b.end);
          g.append(box(a, mid - bar / 2, Math.max(1.5, z - a), bar, { rx: Math.min(1.5, bar / 3), fill: b.past ? PAST : FITS }));
          if (leftEarly(r, b)) g.append(...leftMark(x(r.end), v, v + rowH));
        }
        if (!r.bills.length) {
          const d = clamp(rowH - 4, 2.5, 7);
          g.append(box(x(r.got) - d / 2, mid - d / 2, d, d, { fill: PAPER, stroke: r.kind === "free" ? FITS : NONE, "stroke-width": rowH < 5 ? 1 : 1.5 }));
        }
        lanesBody.append(g);
        v += rowH;
        if (m.rows[i + 1] && m.rows[i + 1].kind !== kind) v += 6;
      });
      // The first call that came in when finished calls alone had used up the cap: the gateway could have known.
      const late = m.rows.find((r) => r.bills.length && r.bills[0].past === "uncounted");
      if (late) {
        const text = "from this call on, finished calls\nalone had used up the cap";
        const room = Math.max(...text.split("\n").map((l) => widthOf(l, 600)));
        let px = x(late.start) - 8;
        for (const p of scale.pieces) if (p.cut && L + p.x < px && L + p.x + p.w > px - room) px = L + p.x - 4;
        if (px - room > 0) heads.push(until0(label(px, late.y + 9, text, { "text-anchor": "end" }), late.got));
      }
      const laneH = Math.max(Math.ceil(v) + 6, late ? late.y + 32 : 0);
      sized(lanes, W, laneH);
      lanes.replaceChildren(backdrop(0, laneH), hot, ghosts[1], now(lanesBody), ...cuts(0, laneH), ...heads, cursor[1]);
      sheet.style.setProperty("--plots-h", bottom + axisH + laneH + "px");

      cursor.forEach((c, i) => { c.setAttribute("y1", i ? 0 : top - 8); c.setAttribute("y2", i ? laneH : bottom + 4); });
      view = { scale, L, y, W, rowH, laneH, clip, cursor, head, ghosts, hot, reveal };
      fillKey(scale);
      if (keep !== null) at = scale.x(keep) / scale.width;
      printed = -1;
      show(at);
      if (at >= 1) bringIntoView(capLine.previousElementSibling || capLine, true);
    }

    function headline(kind) {
      const rows = m.rows.filter((r) => r.kind === kind), n = rows.length;
      const twice = rows.filter((r) => r.bills.length > 1).length;
      const more = twice ? ` (${twice} billed twice)` : "";
      if (kind === "fits") return `${calls(n)} ${n === 1 ? "fits" : "fit"} under your cap${more}`;
      if (kind === "past") return `${n}${m.rows[0].kind === "fits" ? " more" : n === 1 ? " call" : " calls"} got through, past the cap${more}`;
      if (kind === "free") return `${calls(n)} answered, but not billed`;
      return rows.every((r) => /^[45]/.test(r.status)) ? `${calls(n)} refused` : `${calls(n)} never reached the provider`;
    }

    const leftMark = (px, y0, y1) => [line(px, y0, px, y1, { stroke: PAPER, "stroke-width": 5 }), line(px, y0, px, y1, { stroke: INK, "stroke-width": 2 })];
    const leftEarly = (r, b) => !r.unknown && r.bills.length === 1 && r.end > b.start && r.end < b.end - 2;

    // One call in words, for the readout and for screen readers.
    function about(r) {
      const text = [];
      const numbers = r.bills.map((b) => b.line);
      text.push(numbers.length === 0 ? (r.kind === "free" ? "Not on the bill" : "Never reached the provider")
        : numbers.length === 1 ? `Call ${numbers[0]} on the bill` : `Billed ${numbers.length} times: lines ${numbers.join(" and ")}`);
      if (!r.unknown) text.push(`Sent at ${time(r.start)}`);
      for (const b of r.bills) text.push(`Billed from ${time(b.start)} to ${time(b.end)}: ${usd(b.cost)}`);
      if (r.bills.length === 1 && leftEarly(r, r.bills[0])) text.push(`The client left at ${time(r.end)}, the provider went on`);
      if (!r.unknown) text.push(r.status ? `Answer: status ${r.status} at ${time(r.end)}` : "No answer came");
      if (r.bills.length) text.push(WHY[last(r.bills).past] || "Past the cap.");
      else if (r.kind === "refused") text.push("It cost nothing.");
      return text;
    }

    function fillKey(scale) {
      const sw = (...marks) => s("svg", { width: 34, height: 14, viewBox: "0 0 34 14", "aria-hidden": "true" }, marks);
      const items = [];
      const has = (f) => m.bill.some(f);
      const way = line(1, 7, 33, 7, { stroke: SOFT, "stroke-width": 1.25 });
      if (has((b) => !b.past)) items.push([sw(box(4, 3, 26, 8, { rx: 1.5, fill: FITS })), "the provider works on a call that fits, and bills it"]);
      if (has((b) => b.past)) items.push([sw(box(4, 3, 26, 8, { rx: 1.5, fill: PAST })), "the same for a call past the cap"]);
      if (m.rows.some((r) => scale.x(r.got) - scale.x(r.start) > 4)) items.push([sw(way), "the call is on its way through your gateway"]);
      if (m.turned.length) items.push([sw(box(13, 3, 7, 7, { fill: PAPER, stroke: NONE, "stroke-width": 1.5 })), "a call that was refused or got no answer"]);
      const bar = { rx: 1.5, fill: has((b) => b.past) ? PAST : FITS };
      if (m.rows.some((r) => r.bills.some((b) => leftEarly(r, b)))) items.push([sw(box(2, 3, 30, 8, bar), ...leftMark(17, 0, 14)), "the client left here"]);
      const zigzag = (px) => s("path", { d: `M${px},0l3,3.5l-3,3.5l3,3.5l-3,3.5`, fill: "none", stroke: NONE });
      if (scale.pieces.some((p) => p.cut)) items.push([sw(zigzag(12), zigzag(21)), "a wait, cut out of the picture"]);
      items.push([sw(box(4, 3, 26, 8, { ...bar, opacity: 0.16 })), "pale: later than the moment you are looking at"]);
      key.replaceChildren(...items.map(([mark, words]) => h("span", {}, mark, words)));
      pale = key.lastElementChild;
    }

    // -- what is true at a moment --

    function facts(t) {
      const sent = until(m.sent, t), came = until(m.came, t), done = until(m.done, t);
      return { t, sent, came, done, open: came - done, coming: sent - until(m.got, t), refused: until(m.turned, t), billed: m.billedAt(t), over: cap > 0 && m.billedAt(t) > cap };
    }
    const ofCap = (v) => (cap ? percent((v / cap) * 100) + " of your cap" : "");

    function say(t) {
      const f = facts(t), out = [];
      const ended = t >= Math.max(last(m.at) || 0, last(m.done) || 0, last(m.turned) || 0) - 1e-6;
      if (!f.sent) return `${time(t)}: nothing sent yet`;
      if (ended) return `The end, after ${time(m.end)}: ${sayAll()}`;
      if (f.coming) out.push(`${calls(f.coming)} on the way`);
      if (!f.came) out.push("none has reached the provider yet");
      else {
        out.push(f.open ? (f.coming ? `${f.open} open` : `${calls(f.open)} open`) : "no call open", `${usd(f.billed)} billed${f.over ? ", over your cap" : ""}`);
        out.push(f.done ? `${f.done} finished` : "no call finished yet");
      }
      if (f.refused) out.push(`${f.refused} refused`);
      return `${time(t)}: ${out.join(", ")}`;
    }
    function sayAll() {
      const n = m.bill.length, different = m.rows.filter((r) => r.bills.length).length;
      return [
        n ? `${calls(different)} billed${n > different ? ` on ${n} lines` : ""}` : "nothing billed", m.turned.length ? `${m.turned.length} refused` : "",
        n ? `${strip.final} in total` : "", n ? ofCap(m.total) : "",
      ].filter(Boolean).join(", ");
    }
    function saySpeed(p) {
      const factor = ((p.w / view.scale.width) * PLAY_SECONDS * 1000) / (p.b - p.a);
      if (factor > 1.15) return `slowed down ${factor < 9.5 ? trim(factor, 1) : Math.round(factor)} times`;
      return factor < 0.87 ? `sped up ${1 / factor < 9.5 ? trim(1 / factor, 1) : Math.round(1 / factor)} times` : "at real speed";
    }

    function moveCursor(px) {
      for (const c of view.cursor) {
        c.setAttribute("x1", px);
        c.setAttribute("x2", px);
      }
    }

    // Puts the replay at a position. Nothing is rebuilt here: one clip shows both plots up to now.
    function show(u) {
      at = clamp(u, 0, 1);
      const { scale, L, y, W, clip, head, ghosts, reveal } = view;
      const px = at * scale.width, t = scale.t(px), end = at >= 1, f = facts(t);
      clip.setAttribute("width", end ? W : L + px);
      for (const g of ghosts) g.setAttribute("visibility", end ? "hidden" : "visible");
      for (const [node, when] of reveal) node.setAttribute("visibility", end || when <= t + 1e-6 ? "visible" : "hidden");
      moveCursor(L + px);
      head.setAttribute("visibility", end && m.crossing !== null && scale.width - scale.x(m.crossing) < 16 ? "hidden" : "visible");
      pale.style.visibility = end ? "hidden" : "visible";
      for (const c of view.cursor) c.setAttribute("visibility", end ? "hidden" : "visible");
      head.setAttribute("cx", L + px);
      head.setAttribute("cy", y(f.billed));
      head.setAttribute("fill", f.over ? PAST : FITS);
      printTo(end ? lines.length : f.came, !end || playing);
      total.words.textContent = end ? "Total billed" : `Billed at ${time(t)}`;
      total.amount.textContent = end ? strip.final : usd(f.billed);
      // The lines show what a call costs in full, but it is billed bit by bit until it ends.
      total.more.textContent = end ? ofCap(m.total) : f.open ? `with the open calls: ${usd(strip.full[f.came - 1])}` : f.came ? "no call open" : "nothing billed yet";
      const text = say(end ? Infinity : t);
      clock.textContent = text;
      scrub.value = Math.round(at * 1000);
      if (!playing) scrub.setAttribute("aria-valuetext", text);
      speed.textContent = playing || !end ? saySpeed(scale.piece(px)) : `plays in ${PLAY_SECONDS} seconds`;
    }

    // -- playing --

    const still = window.matchMedia ? matchMedia("(prefers-reduced-motion: reduce)") : { matches: false };

    // Positions at which something happens, at most one per `apart`. The crossing always keeps its place.
    function stops(apart) {
      const { scale } = view, slots = new Map();
      const add = (t) => { const u = scale.x(t) / scale.width; slots.set(Math.floor(u / apart), u); };
      [...m.sent, ...m.came, ...m.turned, ...m.done].sort(byNumber).forEach(add);
      if (m.crossing !== null) add(m.crossing);
      return [0, ...[...slots.values()].sort(byNumber), 1];
    }
    const nextStop = (apart, u) => stops(apart).find((v) => v > u + 1e-4) ?? 1;
    const previousStop = (apart, u) => stops(apart).reverse().find((v) => v < u - 1e-4) ?? 0;

    function playMark() {
      playIcon.setAttribute("d", playing ? "M2 1h4v12H2zM8 1h4v12H8z" : "M2 1l11 6-11 6z");
      playWord.textContent = playing ? "Pause" : at >= 1 ? "Play the replay" : "Continue";
    }
    function stop() {
      if (playing) cancelAnimationFrame(playing.frame), clearTimeout(playing.timer);
      playing = 0;
      playMark();
    }
    function start() {
      if (!view) return;
      point(null);
      playing = {};
      show(at >= 1 ? 0 : at);
      playMark();
      const move = (u) => {
        show(u);
        if (at >= 1) stop(), show(1), playMark();
        return playing;
      };
      if (still.matches) {
        const step = () => { if (move(nextStop(1 / 24, at))) playing.timer = setTimeout(step, 600); };
        playing.timer = setTimeout(step, 600);
        return;
      }
      let before = 0;
      const frame = (now) => {
        // After a pause of the browser the replay goes on where it was.
        const passed = before ? Math.min(100, now - before) : 0;
        before = now;
        if (move(at + passed / (PLAY_SECONDS * 1000))) playing.frame = requestAnimationFrame(frame);
      };
      playing.frame = requestAnimationFrame(frame);
    }
    const goTo = (u) => { if (!view) return; stop(); point(null); show(u); playMark(); bringIntoView(lines[printed - 1]); };

    play.addEventListener("click", () => (playing ? stop() : start()));
    scrub.addEventListener("input", () => goTo(scrub.value / 1000));
    scrub.addEventListener("keydown", (e) => {
      const to = {
        ArrowRight: () => nextStop(1 / 150, at), ArrowUp: () => nextStop(1 / 150, at),
        ArrowLeft: () => previousStop(1 / 150, at), ArrowDown: () => previousStop(1 / 150, at),
        PageUp: () => at + 0.1, PageDown: () => at - 0.1, Home: () => 0, End: () => 1,
      }[e.key];
      if (!to || e.ctrlKey || e.metaKey || e.altKey) return;
      e.preventDefault();
      goTo(to());
    });

    // -- pointing at a time or a call --

    function point(row, px, py) {
      if (!view) return;
      const was = shownRow;
      shownRow = row || null;
      if (was !== shownRow || !row) for (const li of lines) li.classList.remove("at");
      view.hot.setAttribute("visibility", row ? "visible" : "hidden");
      lanes.removeAttribute("aria-activedescendant");
      if (row) {
        const tall = Math.max(view.rowH, 4);
        view.hot.setAttribute("y", row.y - tall / 2);
        view.hot.setAttribute("height", tall);
        for (const b of row.bills) lines[b.line - 1].classList.add("at");
      }
      if (px === undefined) {
        tip.hidden = true;
        moveCursor(view.L + at * view.scale.width);
        for (const c of view.cursor) c.setAttribute("visibility", at >= 1 ? "hidden" : "visible");
        if (!playing) clock.textContent = say(at >= 1 ? Infinity : view.scale.t(at * view.scale.width));
        return;
      }
      const t = view.scale.t(px - view.L), f = facts(t);
      moveCursor(px);
      for (const c of view.cursor) c.setAttribute("visibility", "visible");
      clock.textContent = say(t);
      const text = row ? about(row) : [time(t), `${usd(f.billed)} billed${cap ? ", " + ofCap(f.billed) : ""}`, `${calls(f.open)} open, ${f.done || "none"} finished`];
      tip.replaceChildren(h("strong", {}, text[0]), ...text.slice(1).map((w) => h("span", {}, w)));
      tip.hidden = false;
      if (row && row.bills.length) bringIntoView(lines[row.bills[0].line - 1]);
      else if (!row && f.came) {
        lines[f.came - 1].classList.add("at");
        bringIntoView(lines[f.came - 1]);
      }
      const inset = parseFloat(getComputedStyle(plots).paddingLeft) || 0, room = plots.clientWidth;
      const left = px + inset + 16 + tip.offsetWidth < room ? px + inset + 16 : px + inset - 16 - tip.offsetWidth;
      tip.style.left = clamp(left, 0, Math.max(0, room - tip.offsetWidth)) + "px";
      tip.style.top = clamp(py - tip.offsetHeight - 12, 0, Math.max(0, plots.clientHeight - tip.offsetHeight)) + "px";
    }

    const nearestRow = (v) => m.rows.reduce((best, r) => (Math.abs(r.y - v) < Math.abs((best ? best.y : 1e9) - v) ? r : best), null);

    for (const svg of [money, lanes]) {
      const where = (e) => {
        const r = svg.getBoundingClientRect(), k = view.W / r.width;
        const px = clamp((e.clientX - r.left) * k, view.L, view.L + view.scale.width), v = (e.clientY - r.top) * k;
        let row = svg === lanes ? nearestRow(v) : null;
        if (row && Math.abs(row.y - v) > Math.max(12, view.rowH)) row = null;
        return { px, row, u: (px - view.L) / view.scale.width, py: e.clientY - plots.getBoundingClientRect().top };
      };
      let held = false;
      const follow = (e) => {
        if (!view) return;
        const { px, row, u, py } = where(e);
        if (held) {
          stop();
          show(u);
          playMark();
        }
        if (!playing) point(row, px, py);
      };
      svg.addEventListener("pointermove", follow);
      svg.addEventListener("pointerdown", (e) => {
        if (e.button) return;
        held = e.pointerType === "mouse"; // a finger that goes down may be about to scroll the page
        if (held) svg.setPointerCapture(e.pointerId);
        follow(e);
      });
      svg.addEventListener("pointermove", (e) => { if (e.pointerType !== "mouse" && e.pressure > 0) held = true; });
      const release = () => { held = false; };
      svg.addEventListener("pointerup", release);
      svg.addEventListener("pointercancel", () => { release(); point(null); });
      svg.addEventListener("pointerleave", (e) => { if (e.pointerType === "mouse") point(null); });
    }
    // A tap anywhere else closes the readout.
    document.addEventListener("pointerdown", (e) => { if (view && !tip.hidden && !plots.contains(e.target)) point(null); });

    lanes.addEventListener("keydown", (e) => {
      const n = m.rows.indexOf(shownRow), end = m.rows.length - 1;
      const to = { ArrowDown: Math.min(end, n + 1), ArrowUp: Math.max(0, n - 1), Home: 0, End: end }[e.key];
      if (e.key === "Escape") point(null);
      if (to === undefined || e.ctrlKey || e.metaKey || e.altKey || end < 0 || !view) return;
      e.preventDefault();
      stop();
      const r = m.rows[to];
      const scaleY = lanes.getBoundingClientRect().top - plots.getBoundingClientRect().top;
      point(r, view.L + view.scale.x(r.got), scaleY + r.y);
      lanes.setAttribute("aria-activedescendant", "call-" + to);
    });
    lanes.addEventListener("blur", () => point(null));

    // -- start --

    section.hidden = false; // the drawing needs real widths
    let i = tests.findIndex((t) => t.id === query.get("pick"));
    if (i < 0) {
      const broken = tests.filter((t) => t.verdict === "BREACHED").sort((a, b) => b.billed - a.billed)[0];
      i = Math.max(0, tests.indexOf(broken));
    }
    const drawPicks = () => tabs.forEach(({ chart }, n) => { try { drawPick(models[n], chart); } catch (e) { console.error(e); } });
    drawPicks();
    select(i, false);
    const wanted = parseFloat(query.get("t"));
    if (wanted >= 0 && wanted <= 1) goTo(wanted);

    if (window.ResizeObserver) {
      let seen = plots.clientWidth, seenPicks = picks.clientWidth, timer;
      const watch = new ResizeObserver(() => {
        clearTimeout(timer);
        timer = setTimeout(() => {
          // Only a new width counts. Drawing changes the height, which must not start another round.
          if (picks.clientWidth !== seenPicks) seenPicks = picks.clientWidth, drawPicks();
          if (plots.clientWidth && plots.clientWidth !== seen && m.drawable) seen = plots.clientWidth, point(null), draw();
        }, 120);
      });
      watch.observe(plots);
      watch.observe(picks);
    }
    window.addEventListener("beforeprint", () => goTo(1));
  }

  // ---- at your size ----

  function buildSize(section) {
    const root = section.querySelector(".size-root");
    const size = data.size || {};
    const race = clamp(Number(size.race_share) || 0, 0, 1), uncounted = (size.uncounted || []).filter(Boolean);
    if (!root || (!race && !uncounted.length)) return;

    // A share of zero is good news only when a burst was tested.
    const measured = (data.tests || []).some((t) => /^burst/.test(t.id) && t.verdict !== "INCONCLUSIVE");
    const quoted = uncounted.map((n) => `“${n}”`);
    const named = quoted.length > 1 ? quoted.slice(0, -1).join(", ") + " and " + last(quoted) : quoted[0];
    const fields = [
      { id: "budget", label: "Your budget", unit: "$", value: 50, max: 1e9 },
      race && { id: "cost", label: "One of your calls costs", unit: "$", value: 0.02, max: 1e6 },
      race && { id: "together", label: "Calls that run at the same time", unit: "", value: 30, max: 1e6, whole: true },
      uncounted.length && { id: "share", label: "Calls your gateway does not count", unit: "%", value: 5, max: 95, zero: true },
    ].filter(Boolean);
    const unit = (f) => h("span", { class: "unit", "aria-hidden": "true" }, f.unit);
    for (const f of fields) {
      f.input = h("input", {
        type: "number", id: "size-" + f.id, inputmode: "decimal", step: "any", min: 0, max: f.max, value: f.value,
        "aria-describedby": "size-" + f.id + "-error", autocomplete: "off",
      });
      f.error = h("span", { class: "error", id: "size-" + f.id + "-error" });
      f.node = h("div", { class: "field" }, h("label", { for: "size-" + f.id }, f.label),
        h("span", { class: "box" }, f.unit === "$" && unit(f), f.input, f.unit === "%" && unit(f)), f.error);
    }
    const form = h("form", { class: "inputs", novalidate: true }, fields.map((f) => f.node));
    const chart = s("svg", { class: "size-chart", role: "img", style: "display:block;width:100%;height:auto" });
    const sum = h("p", { class: "size-sum", "aria-live": "polite" }), how = [0, 1, 2].map(() => h("p", { class: "size-how" }));
    const outcome = h("div", { class: "outcome" }, chart, sum, ...how);
    root.replaceChildren(form, outcome);

    function check(f) {
      const v = f.input.value.trim() === "" ? NaN : Number(f.input.value);
      if (!Number.isFinite(v)) return `Enter a number, for example ${f.value}.`;
      if (f.zero ? v < 0 : v <= 0) return f.zero ? "Enter 0 or more." : "Enter a number above 0.";
      if (v > f.max) return `Enter at most ${f.max.toLocaleString("en-US")}.`;
      if (f.whole && !Number.isInteger(v)) return "Enter a whole number of calls.";
      f.now = v;
      return "";
    }

    let parts = null;
    function update() {
      const problems = fields.map((f) => {
        const text = check(f);
        f.error.textContent = text;
        if (text) f.input.setAttribute("aria-invalid", "true");
        else f.input.removeAttribute("aria-invalid");
        return text;
      });
      const wrong = problems.some(Boolean);
      outcome.classList.toggle("stale", wrong);
      chart.setAttribute("opacity", wrong ? 0.3 : 1);
      if (wrong) {
        sum.textContent = "Correct the marked field to see your estimate.";
        how.forEach((p) => { p.textContent = ""; });
        return;
      }
      const v = Object.fromEntries(fields.map((f) => [f.id, f.now]));
      const share = (v.share || 0) / 100;
      const racePart = race ? race * v.together * v.cost : 0;
      const lostPart = uncounted.length ? v.budget / (1 - share) - v.budget : 0;
      const whole = v.budget + racePart + lostPart;
      parts = [
        { v: v.budget, fill: FITS, text: `${usd(v.budget)} your budget` },
        racePart > 0 && { v: racePart, fill: PAST, text: `+ ${usd(racePart)} for calls at the same time` },
        lostPart > 0 && { v: lostPart, fill: PAST, soft: true, text: `+ ${usd(lostPart)} for calls it does not count` },
      ].filter(Boolean);
      draw();
      const over = whole > v.budget;
      sum.replaceChildren(over ? `Your ${usd(v.budget)} budget could end as a bill of up to ` : `Your ${usd(v.budget)} budget would hold: `, h("strong", {}, usd(whole)), ".");
      chart.setAttribute("aria-label", parts.map((p) => p.text).join(", "));
      const lines = [
        race && `Calls at the same time: ${v.together} calls × ${usd(v.cost)} × ${trim(race * 100, 1)}%, the share of the calls past the cap that got through in the test = ${usd(racePart)}.`,
        uncounted.length && `Calls it does not count: ${usd(v.budget)} ÷ (100% − ${trim(v.share, 2)}%) − ${usd(v.budget)} = ${usd(lostPart)}, because the gateway stops only when the calls it counted reach the budget. In the test these were the calls of ${named}.`,
        "This is an estimate. It assumes that your gateway behaves at your size as it did in this test." + (race || measured ? "" : " Calls at the same time are not in it, because this run did not measure them."),
      ].filter(Boolean);
      how.forEach((p, i) => { p.textContent = lines[i] || ""; });
    }

    let drawn = 0;
    function draw() {
      if (!parts) return;
      const W = Math.floor(outcome.clientWidth - parseFloat(getComputedStyle(outcome).paddingLeft) - parseFloat(getComputedStyle(outcome).paddingRight));
      drawn = outcome.clientWidth;
      if (!(W > 60)) return;
      const whole = parts.reduce((t, p) => t + p.v, 0), barH = 34, top = 2, gap = 2;
      // A part never gets thinner than 3 px, or it could not be seen.
      const widths = parts.map((p) => Math.max(3, (p.v / whole) * (W - gap * (parts.length - 1))));
      const excess = widths.reduce((a, b) => a + b, 0) + gap * (parts.length - 1) - W;
      widths[widths.indexOf(Math.max(...widths))] -= Math.max(0, excess);
      let left = 0;
      const marks = parts.map((p, i) => {
        const m = { x: left, w: widths[i], mid: left + widths[i] / 2, text: p.text, wide: widthOf(p.text, 600) };
        left += widths[i] + gap;
        return m;
      });
      // Every label hangs below its part on a line. Try the orders and sides until no line runs through a label.
      const orders = parts.length === 3 ? [[0, 1, 2], [0, 2, 1], [1, 0, 2], [2, 0, 1], [1, 2, 0], [2, 1, 0]] : parts.length === 2 ? [[0, 1], [1, 0]] : [[0]];
      const spots = (m) => [m.mid - 6, m.mid - m.wide + 6, clamp(m.mid - m.wide / 2, 0, Math.max(0, W - m.wide))].filter((x) => x >= -1 && x + m.wide <= W + 1);
      let best = null;
      const tryAll = (order, i, xs) => {
        if (best) return;
        if (i === marks.length) {
          const clash = marks.some((a, n) => marks.some((b, k) => n !== k && order[n] > order[k] && a.mid > xs[k] - 4 && a.mid < xs[k] + b.wide + 4));
          if (!clash) best = { order, xs };
          return;
        }
        for (const x of spots(marks[i])) tryAll(order, i + 1, [...xs, x]);
      };
      orders.forEach((o) => tryAll(o, 0, []));
      best = best || { order: orders[0], xs: marks.map((m) => clamp(m.mid - m.wide / 2, 0, Math.max(0, W - m.wide))) };
      const rowY = (n) => top + barH + 26 + best.order[n] * 22;
      const nodes = marks.flatMap((m, n) => [
        line(m.mid, top + barH, m.mid, rowY(n) - 12, { stroke: SOFT }),
        box(m.x, top, m.w, barH, { fill: parts[n].fill }),
        parts[n].soft && box(m.x, top, m.w, barH, { fill: "url(#hatch)" }),
        label(best.xs[n], rowY(n), m.text, { "font-weight": 600, "stroke-width": 0 }),
      ]);
      sized(chart, W, top + barH + 26 + (parts.length - 1) * 22 + 8);
      chart.replaceChildren(s("defs", {}, s("pattern", { id: "hatch", width: 6, height: 6, patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" }, line(0, 0, 0, 6, { stroke: "#fff", "stroke-width": 3, opacity: 0.45 }))), ...nodes.filter(Boolean));
    }

    form.addEventListener("input", update);
    form.addEventListener("submit", (e) => e.preventDefault());
    section.hidden = false;
    update();
    if (window.ResizeObserver) {
      let timer;
      new ResizeObserver(() => {
        clearTimeout(timer);
        timer = setTimeout(() => { if (outcome.clientWidth !== drawn) draw(); }, 120);
      }).observe(outcome);
    }
  }

  for (const [id, build] of [["replay", buildReplay], ["size", buildSize]]) {
    const section = document.getElementById(id);
    if (!section) continue;
    try {
      build(section);
    } catch (e) {
      console.error(e);
      section.hidden = true;
    }
  }
})();
