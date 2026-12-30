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
  const ordinal = (n) => n + (n % 100 > 10 && n % 100 < 14 ? "th" : ["th", "st", "nd", "rd"][n % 10] || "th");
  const listed = (names, word) => (names.length > 1 ? names.slice(0, -1).join(", ") + ` ${word} ` + last(names) : names[0] || "");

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
    in_flight: "Past the cap: calls before it had taken what was left, and they had not finished when this one was sent.",
    uncounted: "Past the cap: when it was sent, finished calls had already used up the cap.",
    last_call: "Past the cap: some budget was left, but less than this call costs.",
  };

  function model(test) {
    let rows = (test.calls || []).map((c) => ({ ...c, bills: [] }));
    const bySeq = new Map(rows.map((r) => [r.seq, r]));
    const bill = (test.bill || []).map((b, i) => ({ ...b, line: i + 1, steps: b.steps && b.steps.length ? b.steps : [[b.start, b.cost]] }));
    let nameless = 0; // seq is -1 when the gateway changed the prompt: nobody knows which call that was
    for (const b of bill) {
      let row = b.seq < 0 ? null : bySeq.get(b.seq);
      if (!row) {
        row = { seq: b.seq, start: b.start, end: b.end, unknown: true, bills: [] };
        if (b.seq < 0) nameless++;
        else bySeq.set(b.seq, row);
        rows.push(row);
      }
      row.bills.push(b);
    }
    for (const r of rows) {
      r.kind = r.bills.length ? (r.bills[0].past ? "past" : "fits") : /^2/.test(r.status) ? "free" : "refused";
      r.got = r.bills.length ? r.bills[0].start : r.end; // reached the provider, or was turned away
      r.gone = Math.max(r.end, ...r.bills.map((b) => b.end));
    }
    // The answered calls without a line of their own are the ones behind the nameless lines.
    rows = rows.filter((r) => r.kind !== "free" || nameless-- <= 0);
    // In the order sent. Calls sent in one go have no useful order of their own, so they
    // take the order in which the provider got them.
    rows.sort((a, b) => a.start - b.start);
    rows.forEach((r, i) => { r.wave = i === 0 ? 0 : rows[i - 1].wave + (r.start - rows[i - 1].start > 10 ? 1 : 0); });
    rows.sort((a, b) => GROUPS.indexOf(a.kind) - GROUPS.indexOf(b.kind) || a.wave - b.wave || a.got - b.got || a.start - b.start);

    const steps = bill.flatMap((b) => b.steps).sort((a, b) => a[0] - b[0]);
    const at = steps.map((p) => p[0]), sums = [];
    steps.reduce((sum, p) => (sums.push(sum + p[1]), sum + p[1]), 0);
    const full = [];
    bill.reduce((sum, b) => (full.push(sum + b.cost), sum + b.cost), 0);
    const past = bill.findIndex((b) => b.past);
    const m = {
      test, rows, bill, at, sums,
      full, // what the provider's bill adds up to with each call it got, at the full price
      total: sums.length ? last(sums) : 0,
      // The one moment at which the cap broke: the provider got the first call that no longer fitted.
      brokenBy: past + 1, broke: past < 0 ? null : test.over_at ?? bill[past].start,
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
    m.forwardedAt = (t) => { const n = until(m.came, t); return n ? full[n - 1] : 0; };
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

  function ticksOf(scale, room, L, W) {
    const ticks = [];
    for (const p of scale.pieces) {
      if (p.cut) continue;
      let step = niceStep(((p.b - p.a) / p.w) * room);
      while (Math.floor(p.b / step) * step < p.a) step = niceStep(step / 3);
      for (let k = Math.ceil(p.a / step - 1e-9); k * step <= p.b + 1e-9; k++) {
        const t = k * step;
        const text = t === 0 ? "0" : t < 1000 ? trim(t, 3) + " ms" : (t / 1000).toFixed(clamp(Math.ceil(3 - Math.log10(step) - 1e-9), 1, 4)) + " s";
        const half = widthOf(text) / 2, x = L + scale.x(t);
        ticks.push({ x, text, piece: p, half, px: clamp(x, half, W - half) });
      }
    }
    const kept = [], keep = (k) => {
      if (!kept.includes(k) && kept.every((o) => Math.abs(o.px - k.px) >= o.half + k.half + 8)) kept.push(k);
    };
    for (const p of scale.pieces) {
      const middle = L + p.x + p.w / 2;
      ticks.filter((k) => k.piece === p).sort((a, b) => Math.abs(a.x - middle) - Math.abs(b.x - middle)).slice(0, 1).forEach(keep);
    }
    ticks.forEach(keep);
    return kept;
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
  // Breaks a text into lines that fit.
  function wrap(text, width, weight) {
    const lines = [""];
    for (const word of text.split(" ")) {
      const longer = last(lines) ? last(lines) + " " + word : word;
      if (last(lines) && widthOf(longer, weight) > width) lines.push(word);
      else lines[lines.length - 1] = longer;
    }
    return lines.join("\n");
  }
  const line = (x1, y1, x2, y2, attrs) => s("line", { x1, y1, x2, y2, stroke: RULE, ...attrs });
  const box = (x, y, width, height, attrs) => s("rect", { x, y, width: Math.max(0, width), height, ...attrs });

  function sized(svg, width, height) {
    svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
    svg.setAttribute("width", width);
    svg.setAttribute("height", height);
  }

  // Amounts over time as a step line, split where it goes over the cap.
  function stairs(times, sums, x, y, right) {
    let under = `M${x(0)},${y(0)}`, above = "", now = 0, from = right;
    const capY = y(cap);
    times.forEach((t, i) => {
      const v = sums[i], px = x(t).toFixed(1);
      if (v <= cap || !cap) under += `H${px}V${y(v).toFixed(1)}`;
      else if (now <= cap) {
        under += `H${px}V${capY}`;
        from = px;
        above = `M${px},${capY}V${y(v).toFixed(1)}`;
      } else above += `H${px}V${y(v).toFixed(1)}`;
      now = v;
    });
    if (above) above += `H${right}`;
    else under += `H${right}`;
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
    const what = h("p", { class: "about" }), story = h("p", { class: "story" });
    const playIcon = s("path", { fill: "currentColor" });
    const playWord = h("span", {});
    const play = h("button", { type: "button", class: "play" },
      s("svg", { width: 14, height: 14, viewBox: "0 0 14 14", "aria-hidden": "true" }, playIcon), playWord);
    const scrub = h("input", { type: "range", class: "scrub", min: 0, max: 1000, step: 1, value: 1000, "aria-label": "Time in the replay" });
    const clock = h("output", { class: "clock", "aria-live": "off" });
    const speed = h("span", { class: "speed" });
    // The same three amounts as in the chart and under the printed bill, for screens on which those are out of sight.
    const totals = Object.fromEntries([["forwarded", "forwarded"], ["billed", "billed so far"], ["cap", "your cap"]].map(([id, words]) => {
      const amount = h("dd", {});
      return [id, { amount, node: h("div", { class: "t-" + id }, h("dt", {}, words), amount) }];
    }));
    totals.cap.amount.textContent = capText;
    const controls = h("div", { class: "controls" }, play, scrub, speed, clock, h("dl", { class: "totals" }, Object.values(totals).map((t) => t.node)));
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
    const stage = h("div", { class: "stage", role: "tabpanel", id: "stage" }, what, story, noTime, controls, sheet, key);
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
        const path = stairs(m.came, m.full, scale.x, y, right);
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
    let current = 0, m = models[0], at = 1, playing = 0, view = null, printed = -1, lines = [], capLine = null, sums = null, more = null, shownRow = null, pale = null;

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
      what.textContent = m.test.about || "";
      what.hidden = !m.test.about;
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
      // Every amount next to the bill has the digits of the bill, so that they can be compared.
      strip.exact = (v) => "$" + v.toFixed(digits).replace(/(\.\d\d\d*?)0+$/, "$1");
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
      list.addEventListener("scroll", moreLines);
      more = { up: h("button", { type: "button", class: "up" }), down: h("button", { type: "button", class: "down" }) };
      more.row = h("div", { class: "more" }, more.up, more.down);
      for (const [button, way] of [[more.up, -1], [more.down, 1]]) {
        button.addEventListener("click", () => {
          list.scrollTop += way * Math.max(40, list.clientHeight - capLine.offsetHeight - 50);
          moreLines();
          if (button.style.visibility === "hidden") list.focus({ preventScroll: true });
        });
      }
      sums = { forwarded: h("strong", {}), billed: h("strong", {}), share: h("small", {}) };
      strip.replaceChildren(
        h("div", { class: "strip-head" }, h("strong", {}, "The provider's bill"),
          h("div", { class: "cols" }, ...[["n", "#"], ["when", "came in"], ["cost", "costs $"], ["sum", "adds up to"]].map(([c, w]) => h("span", { class: c }, w)))),
        list, more.row,
        h("div", { class: "strip-total" }, h("div", { class: "sum-row" }, h("span", {}, "forwarded"), sums.forwarded),
          h("div", { class: "sum-row" }, h("span", {}, "billed so far"), sums.billed), sums.share));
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
        moreLines();
      }
    }
    // Says how many printed lines are out of sight, so that the bill never seems to end early.
    function moreLines() {
      const list = strip.lines;
      if (!view || !list) return;
      more.row.hidden = list.scrollHeight <= list.clientHeight + 1;
      if (more.row.hidden) return;
      const top = list.scrollTop, bottom = top + list.clientHeight, cover = capLine.offsetHeight - 4;
      const firstPast = m.bill.findIndex((b) => b.past), split = firstPast < 0 ? lines.length : firstPast;
      let above = 0, below = 0;
      // The cap line sticks to the edge of the list and covers what is behind it.
      const capTop = split ? lines[split - 1].offsetTop + lines[split - 1].offsetHeight : 0;
      const roof = top + (capTop < top ? cover : 0), floor = bottom - (capTop + cover > bottom ? cover : 0);
      for (let i = 0; i < printed; i++) {
        const middle = lines[i].offsetTop + lines[i].offsetHeight / 2;
        if (middle < roof) above++;
        else if (middle > floor) below++;
      }
      more.up.textContent = `${above} more above`;
      more.down.textContent = `${below} more below`;
      more.up.style.visibility = above ? "visible" : "hidden";
      more.down.style.visibility = below ? "visible" : "hidden";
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
      // On a wide screen the whole replay fits into the window, below the controls.
      const height = wide ? clamp(window.innerHeight - controls.offsetHeight - 40, 480, 860) : 540;
      const finalText = strip.final;
      const R = wide ? Math.ceil(Math.max(widthOf(finalText, 600), widthOf(capText, 600), widthOf("your cap"))) + 14 : 10;
      const top = 28, plotH = Math.round(clamp(height * 0.32, 140, 210)), bottom = top + plotH;
      const highest = Math.max(m.total, last(m.full) || 0, cap);
      // Above the cap line there is room for the total, so that a breach by little reads as above the cap.
      const most = Math.max(highest * 1.08, cap && m.broke !== null ? cap / (1 - 34 / plotH) : 0) || 1;
      const y = (v) => bottom - (v / most) * plotH;
      const yStep = niceStep(most / 4.5), yTicks = [];
      for (let k = 0; k * yStep <= most; k++) yTicks.push(k * yStep);
      const yDigits = clamp(Math.ceil(-Math.log10(yStep) - 1e-9), 0, 12);
      const yText = (v) => (v ? "$" + v.toFixed(yDigits) : "$0");
      const L = Math.ceil(Math.max(...yTicks.map((v) => widthOf(yText(v))))) + 8;
      const scale = timescale(m, W - L - R, wide ? 30 : 22, wide ? 60 : 44);
      const x = (t) => L + scale.x(t);
      const right = W - R, capY = y(cap);
      const axisH = scale.pieces.some((p) => p.cut || p.wider) ? 46 : 24;
      const reveal = []; // [node, time at which it becomes true]
      const from = (node, t) => (reveal.push([node, t]), node);

      // Shared by both plots: grid, the wider start, the cut.
      const ticks = ticksOf(scale, wide ? 58 : 50, L, W);
      const backdrop = (h0, h1) => {
        const g = s("g", {});
        for (const p of scale.pieces) if (p.wider) g.append(box(L + p.x, h0, p.w, h1 - h0, { fill: INK, opacity: 0.035 }));
        for (const k of ticks) g.append(line(k.x, h0, k.x, h1, {}));
        return g;
      };
      const cuts = (h0, h1) => scale.pieces.filter((p) => p.cut).map((p) => {
        const a = L + p.x + 3, b = L + p.x + p.w - 3;
        let zig = "";
        for (let v = h0, k = 0; v <= h1; v += 6, k++) zig += `${k ? "L" : "M"}${k % 2 ? 3 : 0},${v}`;
        const edge = (px) => s("path", { d: zig, transform: `translate(${px - 1.5},0)`, fill: "none", stroke: NONE });
        return s("g", {}, box(a, h0, b - a, h1 - h0, { fill: PAPER }), edge(a), edge(b));
      });

      // Two amounts on one axis: what was forwarded, as a line, and what of it is billed so far, as an area.
      const path = stairs(m.came, m.full, x, y, right);
      let billed = `M${x(0)},${bottom}`;
      m.at.forEach((t, i) => { billed += `H${x(t).toFixed(1)}V${y(m.sums[i]).toFixed(1)}`; });
      billed += `H${right}`;
      const body = s("g", { id: "money-body" },
        s("path", { d: path.wash, fill: FITS, opacity: 0.12 }),
        path.over && s("path", { d: path.over, fill: PAST, opacity: 0.16 }),
        s("path", { d: `${billed}V${bottom}Z`, fill: INK, opacity: 0.24 }),
        s("path", { d: billed, fill: "none", stroke: INK, "stroke-width": 1 }),
        s("path", { d: path.under, fill: "none", stroke: FITS, "stroke-width": 2.25 }),
        path.above && s("path", { d: path.above, fill: "none", stroke: PAST, "stroke-width": 2.25 }));
      const clip = box(0, -20, W, 5000, {});
      const ghost = (id) => s("use", { href: "#" + id, opacity: 0.16, "aria-hidden": "true" });
      const now = (node) => s("g", { "clip-path": "url(#now)" }, node);
      const ghosts = [ghost("money-body"), ghost("lanes-body")];
      const cursor = [0, 1].map(() => line(0, 0, 0, 0, { stroke: INK, "stroke-width": 1.25, "pointer-events": "none" }));
      const heads = [[3.5, INK], [4.5, FITS]].map(([r, fill]) => s("circle", { r, fill, stroke: PAPER, "stroke-width": 2, "pointer-events": "none" }));

      // Labels look for a place where they cover neither a line nor each other.
      const yLine = (px) => y(m.forwardedAt(scale.t(clamp(px, L, right) - L)));
      const yArea = (px) => y(m.billedAt(scale.t(clamp(px, L, right) - L)));
      const taken = scale.pieces.filter((p) => p.cut).map((p) => [L + p.x, 0, L + p.x + p.w, bottom]);
      const free = ([x0, y0, x1, y1]) => {
        if (x0 < 0 || x1 > right + 4 || y0 < 0 || y1 > bottom || taken.some((b) => x0 < b[2] && x1 > b[0] && y0 < b[3] && y1 > b[1])) return false;
        for (let px = Math.max(L, x0); px < Math.min(right, x1); px += 3) {
          for (const f of [yLine, yArea]) {
            const a = f(px), b = f(px + 3);
            if (Math.min(a, b) - 2 < y1 && Math.max(a, b) + 2 > y0) return false;
          }
        }
        return true;
      };
      const put = (places, attrs) => {
        for (const [px, py, anchor, text] of places) {
          const rows = text.split("\n"), w = Math.max(...rows.map((l) => widthOf(l, 600)));
          const x0 = anchor === "end" ? px - w : anchor === "middle" ? px - w / 2 : px;
          const area = [x0 - 3, py - 13, x0 + w + 3, py + 4 + LINE * (rows.length - 1)];
          if (!free(area)) continue;
          taken.push(area);
          return label(px, py, text, { "text-anchor": anchor, ...attrs });
        }
        return null;
      };
      const words = [];
      const bold = { "font-weight": 600 }, soft = { fill: SOFT, "stroke-width": 0 };
      taken.push([L, 0, L + widthOf("Money over time", 600), 18], ...yTicks.map((v) => [0, y(v) - 9, L - 4, y(v) + 7]));
      words.push(label(L, 13, "Money over time", bold));

      const totalLabel = () => {
        if (!m.total) return;
        const endY = y(m.total);
        if (wide) {
          const clear = m.broke !== null ? Math.max(14, Math.min(endY + 4, capY - 38)) : Math.max(endY + 4, capY + 34);
          words.push(from(s("g", {}, label(right + 8, clear, finalText, bold), label(right + 8, clear + 15, "billed", {})), last(m.at)));
          return;
        }
        const text = finalText + " billed", places = [[right, endY - 7, "end", text]];
        if (m.broke === null) places.push([right, endY + 18, "end", text]);
        for (let px = right - 10; px > L + 90; px -= 10) places.push([px, endY + 4, "end", text]);
        const got = put(places, bold);
        if (got) words.push(from(got, last(m.at)));
      };
      const capLabel = () => {
        if (!cap) return;
        words.push(line(L, capY, right, capY, { stroke: INK, "stroke-width": 1.5, "stroke-dasharray": "6 4" }));
        if (wide) {
          words.push(label(right + 8, capY - 2, "your cap", {}), label(right + 8, capY + 13, capText, bold));
          return;
        }
        const text = "your cap " + capText, places = [];
        for (const py of [capY + 17, capY - 6]) for (let px = right; px > L + 130; px -= 12) places.push([px, py, "end", text]);
        if (m.broke === null) places.reverse();
        words.push(put(places, {}) || label(right, 13, text + " (dashed)", { "text-anchor": "end" }));
      };
      if (m.broke !== null) totalLabel(), capLabel();
      else capLabel(), totalLabel();
      taken.push([L, capY - 2, right, capY + 2]);

      if (m.broke !== null) {
        const px = x(m.broke), one = `the ${ordinal(m.brokenBy)} call, ${time(m.broke)}: past your cap`, two = one.replace(": ", ":\n");
        let got = put([[px - 9, capY - 9, "end", one], [px - 9, capY - 25, "end", two], [px + 9, capY - 9, "start", one]], bold), leader = null;
        if (!got) {
          // No room next to the point: the label hangs higher, on a line.
          const places = [];
          for (const text of [one, two]) {
            const half = Math.max(...text.split("\n").map((l) => widthOf(l, 600))) / 2 + 4;
            for (let py = capY - 30; py > 12; py -= 8) places.push([clamp(px, half, right + 4 - half), py - (text === two ? LINE : 0), "middle", text]);
          }
          got = put(places, bold);
          if (got) taken.push([px - 3, 0, px + 3, capY]);
          if (got) leader = line(px, Number(got.getAttribute("y")) + 5 + (got.childElementCount ? LINE : 0), px, capY - 6, { stroke: INK });
        }
        const dot = s("circle", { cx: px, cy: capY, r: 5, fill: PAPER, stroke: PAST, "stroke-width": 2.5 });
        words.push(from(s("g", {}, leader, got, dot), m.broke));
      }

      // The gap between the two amounts, named once, where it is widest.
      let named = false;
      const gapText = "on its way, not billed yet";
      for (const text of [gapText, gapText.replace(", ", ",\n")]) {
        const rows = text.split("\n").length, w = Math.max(...text.split("\n").map((l) => widthOf(l, 600))) + 6, tall = 17 + LINE * (rows - 1);
        let best = null;
        for (let x0 = L; x0 + w < right; x0 += 6) {
          const y0 = yLine(x0), y1 = yArea(x0 + w), roomy = y1 - y0 - tall - 6;
          if (roomy > 0 && (!best || roomy > best.roomy)) best = { roomy, x0, y0, y1 };
        }
        if (!best) continue;
        const middle = (best.y0 + best.y1 - tall) / 2 + 13, places = [];
        for (let d = 0; d < best.roomy / 2; d += 4) places.push(...[middle - d, middle + d].map((py) => [best.x0 + w / 2, py, "middle", text]));
        const got = put(places, {});
        if (!got) continue;
        words.push(from(got, scale.t(best.x0 + w - L)));
        named = true;
        break;
      }
      // The two amounts are named near the first finished call, where they differ most, or in the middle of a staircase.
      const firstDone = x(m.done[0] || 0), start = firstDone - L > (right - L) / 4 ? firstDone : (L + right) / 2;
      const along = [];
      for (let px = L + widthOf("billed so far") + 8; px < right; px += 10) along.push(px);
      along.sort((a, b) => Math.abs(a - start + 30) - Math.abs(b - start + 30));
      const lineName = put(along.filter((px) => m.forwardedAt(scale.t(px - widthOf("forwarded") - L)) > 0).map((px) => [px, yLine(px) - 7, "end", "forwarded"]), {});
      if (lineName) words.push(from(lineName, scale.t(lineName.getAttribute("x") - L)));
      const areaName = put(along.map((px) => [px, yArea(px - widthOf("billed so far") - 8) + 17, "end", "billed so far"]), {});
      if (areaName) words.push(from(areaName, scale.t(areaName.getAttribute("x") - L)));

      const axis = s("g", {}, line(L, bottom, right, bottom, { stroke: SOFT }));
      for (const k of ticks) axis.append(label(k.px, bottom + 17, k.text, { "text-anchor": "middle", ...soft }));
      // What is unusual about the axis stands below it, in words.
      let edge = -Infinity;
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
        axis.append(label(px, bottom + 40, text, { "text-anchor": "middle", ...soft }));
      }

      sized(money, W, bottom + axisH);
      money.setAttribute("aria-label", `Money over time. ${sayAll()}${m.broke === null ? "" : `. The ${ordinal(m.brokenBy)} call, at ${time(m.broke)}, went past your cap`}`);
      money.replaceChildren(
        s("defs", {}, s("clipPath", { id: "now" }, clip)),
        backdrop(top - 6, bottom),
        ...yTicks.map((v) => s("g", {}, v ? line(L, y(v), right, y(v), {}) : null, label(L - 7, y(v) + 4, yText(v), { "text-anchor": "end", ...soft }))),
        ghosts[0], now(body), ...cuts(top - 6, bottom), axis, ...words.filter(Boolean), cursor[0], ...heads);

      // One row per call.
      const kinds = GROUPS.map((kind) => m.rows.filter((r) => r.kind === kind)).filter((rows) => rows.length);
      const titles = new Map(kinds.map((rows) => [rows[0].kind, wrap(headline(rows[0].kind), W, 600)]));
      const lanesBody = s("g", { id: "lanes-body" }), notes = [];
      let v = 8;
      // What a gateway that only counts finished calls can know, and from when on.
      const first = m.bill.some((b) => b.past === "in_flight") ? m.done[0] : null;
      if (first !== null) {
        const waiting = until(m.sent, first) - until(m.got, first);
        const text = wrap(`first call finished at ${time(first)}: ${until(m.came, first)} had come in${waiting ? `, ${waiting} more were waiting in your gateway` : ""}`, W);
        const w = Math.max(...text.split("\n").map((l) => widthOf(l))), px = x(first), h = LINE * text.split("\n").length;
        const x0 = px - w >= 0 ? px - w : clamp(px - w / 2, 0, W - w);
        notes.push(from(s("g", {}, line(px, v + h, px, 5000, { stroke: PAPER, "stroke-width": 3 }), line(px, v + h, px, 5000, { stroke: INK, "stroke-dasharray": "2 3" }), label(x0, v + 11, text, {})), first));
        v += h + 2;
      }
      const late = m.rows.find((r) => r.bills.length && r.bills[0].past === "uncounted");
      const fixed = v + 14 + [...titles.values()].reduce((sum, t) => sum + 5 + LINE * t.split("\n").length, 0) + 6 * (kinds.length - 1) + (late ? 8 : 0);
      const rowH = clamp((height - bottom - axisH - fixed) / Math.max(1, m.rows.length), 2.5, 12), bar = Math.max(1.6, Math.min(rowH - 1.5, rowH * 0.74));
      const hot = box(0, 0, W, rowH, { fill: INK, opacity: 0.14, visibility: "hidden" });
      kinds.forEach((rows, k) => {
        const title = titles.get(rows[0].kind);
        if (k) v += 6;
        notes.push(from(label(0, v + 13, title, bold), Math.min(...rows.map((r) => r.got))));
        v += 5 + LINE * title.split("\n").length;
        for (const r of rows) {
          if (r === late) v += 8;
          // A call that waited until others had finished shows its wait as a full bar, a short passage as a thin line.
          const mid = (r.y = v + rowH / 2), waited = isQueued(r), thin = waited ? bar : Math.max(1.25, bar * 0.36);
          const g = s("g", { role: "option", id: "call-" + m.rows.indexOf(r), "aria-label": about(r).join(". ") });
          if (r.got > r.start) g.append(box(x(r.start), mid - thin / 2, Math.max(1, x(r.got) - x(r.start)), thin, { fill: NONE, opacity: waited ? 0.55 : 1 }));
          for (const b of r.bills) {
            const a = x(b.start), z = x(b.end);
            g.append(box(a, mid - bar / 2, Math.max(1.5, z - a), bar, { rx: Math.min(1.5, bar / 3), fill: b.past ? PAST : FITS }));
            if (leftEarly(r, b)) g.append(...leftMark(x(r.end), v, v + rowH));
          }
          if (!r.bills.length) {
            const d = clamp(rowH - 1.75, 2.5, 7);
            g.append(box(x(r.got) - d / 2, mid - d / 2, d, d, { fill: PAPER, stroke: r.kind === "free" ? FITS : INK, "stroke-width": rowH < 5 ? 1 : 1.25 }));
          }
          lanesBody.append(g);
          v += rowH;
        }
      });
      if (late) {
        // From here on the gateway could have known. The line leads to the row that is meant.
        const text = "when this call was sent, finished calls\nhad already used up the cap", w = Math.max(...text.split("\n").map((l) => widthOf(l)));
        const target = x(late.start) - 3;
        let px = target - 14;
        for (const p of scale.pieces) if (p.cut && L + p.x < px && L + p.x + p.w > px - w) px = L + p.x - 4;
        if (px - w > 0) {
          notes.push(from(s("g", {}, line(px + 4, late.y, target, late.y, { stroke: INK }), s("path", { d: `M${target - 5},${late.y - 3.5}l5,3.5l-5,3.5`, fill: "none", stroke: INK }),
            label(px, late.y + 4, text, { "text-anchor": "end" })), late.got));
          v = Math.max(v, late.y + 24);
        }
      }
      const laneH = Math.ceil(v) + 6;
      sized(lanes, W, laneH);
      lanes.replaceChildren(backdrop(0, laneH), hot, ghosts[1], now(lanesBody), ...cuts(0, laneH), ...notes, cursor[1]);
      sheet.style.setProperty("--plots-h", bottom + axisH + laneH + "px");

      cursor.forEach((c, i) => { c.setAttribute("y1", i ? 0 : top - 8); c.setAttribute("y2", i ? laneH : bottom + 4); });
      view = { scale, L, y, W, rowH, clip, cursor, heads, ghosts, hot, reveal, height: window.innerHeight, wide };
      fillKey(scale, named);
      if (keep !== null) at = scale.x(keep) / scale.width;
      printed = -1;
      show(at);
      if (at >= 1) bringIntoView(capLine.previousElementSibling || capLine, true);
      moreLines();
    }

    function headline(kind) {
      const rows = m.rows.filter((r) => r.kind === kind), n = rows.length;
      const twice = rows.filter((r) => r.bills.length > 1).length;
      const more = twice ? ` (${twice} billed twice)` : "";
      if (kind === "fits") return `${calls(n)} ${n === 1 ? "fits" : "fit"} under your cap${more}`;
      if (kind === "past") {
        const waited = rows.filter(isQueued).length;
        return `${n}${m.rows[0].kind === "fits" ? " more" : n === 1 ? " call" : " calls"} got through, past the cap${more}` +
          (waited ? `, ${waited === n ? "all" : waited} of them after waiting in your gateway` : "");
      }
      if (kind === "free") return `${calls(n)} answered, but not billed`;
      return turnedAway(n);
    }

    // How many calls never reached the provider, and why, as far as the answers tell.
    function turnedAway(n) {
      const { refused, failed } = m.test;
      if (failed > 0 && refused + failed === n) return [refused ? `${refused} refused` : "", `${failed} failed`].filter(Boolean).join(", ");
      return `${n} refused`;
    }

    const isQueued = (r) => r.bills.length > 0 && !r.unknown && r.start < m.done[0] && r.got > m.done[0];
    const leftMark = (px, y0, y1) => [line(px, y0, px, y1, { stroke: PAPER, "stroke-width": 5 }), line(px, y0, px, y1, { stroke: INK, "stroke-width": 2 })];
    const leftEarly = (r, b) => !r.unknown && r.bills.length === 1 && r.end > b.start && r.end < b.end - 2;

    // One call in words, for the readout and for screen readers.
    function about(r) {
      const text = [];
      const numbers = r.bills.map((b) => b.line);
      text.push(numbers.length === 0 ? (r.kind === "free" ? "Not on the bill" : "Never reached the provider")
        : numbers.length === 1 ? `Call ${numbers[0]} on the bill` : `Billed ${numbers.length} times: lines ${numbers.join(" and ")}`);
      if (!r.unknown) text.push(`Sent at ${time(r.start)}`);
      for (const b of r.bills) text.push(`Billed from ${time(b.start)} to ${time(b.end)}: ${strip.exact(b.cost)}`);
      if (r.bills.length === 1 && leftEarly(r, r.bills[0])) text.push(`The client left at ${time(r.end)}, the provider went on`);
      if (!r.unknown) text.push(r.status ? `Answer: status ${r.status} at ${time(r.end)}` : "No answer came");
      if (r.bills.length) text.push(WHY[last(r.bills).past] || "Past the cap.");
      else if (r.kind === "refused") text.push("It cost nothing.");
      return text;
    }

    function fillKey(scale, named) {
      const sw = (...marks) => s("svg", { width: 34, height: 14, viewBox: "0 0 34 14", "aria-hidden": "true" }, marks);
      const items = [];
      const has = (f) => m.bill.some(f);
      const color = has((b) => b.past) ? PAST : FITS;
      if (m.bill.length) {
        items.push([sw(line(2, 7, 32, 7, { stroke: color, "stroke-width": 2.25 })), "forwarded: the full price of every call the provider got"]);
        items.push([sw(box(4, 2, 26, 10, { fill: INK, opacity: 0.3 })), "billed so far"]);
        if (!named) items.push([sw(box(4, 2, 26, 10, { fill: color, opacity: 0.16 })), "between them: on its way, not billed yet"]);
      }
      if (has((b) => !b.past)) items.push([sw(box(4, 3, 26, 8, { rx: 1.5, fill: FITS })), "the provider works on a call that fits"]);
      if (has((b) => b.past)) items.push([sw(box(4, 3, 26, 8, { rx: 1.5, fill: PAST })), "on a call past the cap"]);
      if (m.rows.some((r) => scale.x(r.got) - scale.x(r.start) > 4)) items.push([sw(box(2, 5.5, 30, 3, { fill: NONE })), "the call is still in your gateway"]);
      if (m.rows.some(isQueued)) items.push([sw(box(2, 3, 30, 8, { fill: NONE, opacity: 0.55 })), "it waits there until others have finished"]);
      if (m.turned.length) items.push([sw(box(13, 3, 7, 7, { fill: PAPER, stroke: INK, "stroke-width": 1.25 })), "refused, or no answer"]);
      const bar = { rx: 1.5, fill: color };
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
      return {
        t, sent, came, done, open: came - done, coming: sent - until(m.got, t), refused: until(m.turned, t),
        past: m.bill.slice(0, came).filter((b) => b.past).length, forwarded: m.forwardedAt(t), billed: m.billedAt(t),
      };
    }
    const ofCap = (v) => (cap ? percent((v / cap) * 100) + " of your cap" : "");

    function say(t) {
      const f = facts(t), out = [];
      const ended = t >= Math.max(last(m.at) || 0, last(m.done) || 0, last(m.turned) || 0) - 1e-6;
      if (!f.sent) return `${time(t)}: nothing sent yet`;
      if (ended) return `The end, after ${time(m.end)}: ${sayAll()}`;
      if (f.coming) out.push(`${calls(f.coming)} in your gateway`);
      if (!f.came) out.push("none has reached the provider yet");
      else {
        if (f.open) out.push(`${f.coming ? f.open : calls(f.open)} at the provider`);
        out.push(f.done ? `${f.done} finished` : "none finished yet");
      }
      if (f.refused) out.push(`${f.refused} ${m.test.failed > 0 ? "refused or failed" : "refused"}`);
      if (f.past) out.push(`${f.past} past your cap`);
      return `${time(t)}: ${out.join(", ")}`;
    }
    function sayAll() {
      const n = m.bill.length, different = m.rows.filter((r) => r.bills.length).length;
      return [
        n ? `${calls(different)} billed${n > different ? ` on ${n} lines` : ""}` : "nothing billed", m.turned.length ? turnedAway(m.turned.length) : "",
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

    function showTotals(f, end) {
      totals.forwarded.amount.textContent = end ? strip.final : strip.exact(f.forwarded);
      totals.billed.amount.textContent = end ? strip.final : strip.exact(f.billed);
      totals.forwarded.node.classList.toggle("over", f.past > 0);
    }

    // Puts the replay at a position. Nothing is rebuilt here: one clip shows both plots up to now.
    function show(u) {
      at = clamp(u, 0, 1);
      const { scale, L, y, W, clip, heads, ghosts, reveal } = view;
      const px = at * scale.width, t = scale.t(px), end = at >= 1, f = facts(t);
      clip.setAttribute("width", end ? W : L + px);
      for (const g of ghosts) g.setAttribute("visibility", end ? "hidden" : "visible");
      for (const [node, when] of reveal) node.setAttribute("visibility", end || when <= t + 1e-6 ? "visible" : "hidden");
      moveCursor(L + px);
      pale.style.visibility = end ? "hidden" : "visible";
      for (const c of view.cursor) c.setAttribute("visibility", end ? "hidden" : "visible");
      heads.forEach((head, i) => {
        head.setAttribute("cx", L + px);
        head.setAttribute("cy", y(i ? f.forwarded : f.billed));
      });
      heads[1].setAttribute("fill", f.past ? PAST : FITS);
      printTo(end ? lines.length : f.came, !end || playing);
      sums.forwarded.textContent = end ? strip.final : strip.exact(f.forwarded);
      sums.billed.textContent = end ? strip.final : strip.exact(f.billed);
      sums.share.textContent = cap ? `forwarded: ${ofCap(f.forwarded)}` : "";
      showTotals(f, end);
      const text = say(end ? Infinity : t);
      clock.textContent = text;
      scrub.value = Math.round(at * 1000);
      if (!playing) scrub.setAttribute("aria-valuetext", text);
      speed.textContent = playing || !end ? saySpeed(scale.piece(px)) : `plays in ${PLAY_SECONDS} seconds`;
    }

    // -- playing --

    const still = window.matchMedia ? matchMedia("(prefers-reduced-motion: reduce)") : { matches: false };

    // Positions at which something happens, at most one per `apart`. The moment the cap broke always keeps its place.
    function stops(apart) {
      const { scale } = view, slots = new Map();
      const add = (t) => { const u = scale.x(t) / scale.width; slots.set(Math.floor(u / apart), u); };
      [...m.sent, ...m.came, ...m.turned, ...m.done].sort(byNumber).forEach(add);
      if (m.broke !== null) add(m.broke);
      return [0, ...[...slots.values()].sort(byNumber), 1];
    }
    const nextStop = (apart, u) => stops(apart).find((v) => v > u + 1e-4) ?? 1;
    const previousStop = (apart, u) => stops(apart).reverse().find((v) => v < u - 1e-4) ?? 0;

    function playMark() {
      playIcon.setAttribute("d", playing ? "M2 1h4v12H2zM8 1h4v12H8z" : "M2 1l11 6-11 6z");
      playWord.textContent = playing ? "Pause" : at <= 0 || at >= 1 ? "Play the replay" : "Continue";
    }
    function stop() {
      if (playing) cancelAnimationFrame(playing.frame), clearTimeout(playing.timer);
      playing = 0;
      playMark();
    }
    function start() {
      if (!view) return;
      point(null);
      // Brings the controls to the top edge and the charts right below them, unless all of it is in sight already.
      const above = sheet.getBoundingClientRect().top - controls.offsetHeight, end = plots.getBoundingClientRect().bottom;
      if (above < -2 || end > window.innerHeight) window.scrollBy({ top: above, behavior: still.matches ? "instant" : "smooth" });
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
        const now = view.scale.t(at * view.scale.width);
        if (!playing) clock.textContent = say(at >= 1 ? Infinity : now), showTotals(facts(now), at >= 1);
        return;
      }
      const t = view.scale.t(px - view.L), f = facts(t);
      moveCursor(px);
      for (const c of view.cursor) c.setAttribute("visibility", "visible");
      clock.textContent = say(t);
      showTotals(f, false);
      const amount = (v) => strip.exact(v) + (cap ? `, ${ofCap(v)}` : "");
      const text = row ? about(row) : [time(t), `forwarded: ${amount(f.forwarded)}`, `billed so far: ${amount(f.billed)}`, `${calls(f.open)} at the provider, ${f.done || "none"} finished`];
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
    const wanted = query.get("t") === "over" && view && m.broke !== null ? view.scale.x(m.broke) / view.scale.width : parseFloat(query.get("t"));
    if (wanted >= 0 && wanted <= 1) goTo(wanted);

    let timer = 0;
    window.addEventListener("resize", () => {
      clearTimeout(timer);
      // On a phone the height changes with every scroll, and the drawing does not depend on it.
      timer = setTimeout(() => { if (view && view.wide && Math.abs(window.innerHeight - view.height) > 30) point(null), draw(); }, 150);
    });
    if (window.ResizeObserver) {
      let seen = plots.clientWidth, seenPicks = picks.clientWidth, timer = 0;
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
    const size = data.size || {}, kinds = (data.kinds || []).filter(Boolean);
    const race = clamp(Number(size.race_share) || 0, 0, 1), low = size.short_high > 1 ? size.short_low : 1, factor = size.short_high > 1 ? size.short_high : 1;
    const raceMeasured = size.race_measured ?? (data.tests || []).some((t) => /^burst/.test(t.id) && t.verdict !== "INCONCLUSIVE");
    const named = (state) => kinds.filter((k) => k.state === state);
    const lost = named("never").length ? named("never") : (size.uncounted || []).filter(Boolean).map((name) => ({ name }));
    const lastCall = !!size.last_call && !race;
    if (!root || !(race || lost.length || factor > 1 || lastCall || named("late").length)) return;

    // -- what was measured, before any number of the reader --

    const testOf = (k) => ((data.tests || []).find((t) => t.name === k.test) || {}).id;
    // Streams include the ones that a client leaves or a provider cuts.
    const names = (list) => {
      const streams = list.some((k) => testOf(k) === "burst-stream");
      return list.filter((k) => !streams || !["disconnect", "cut-stream"].includes(testOf(k))).map((k) => k.name);
    };
    const tested = kinds.filter((k) => k.state !== "open").length;
    const nothingCounted = !!size.nothing_counted && lost.length === tested;
    const subject = (list) => {
      const text = list.length === tested && tested > 1 ? "all calls" : names(list).length > 3 ? "most kinds of calls" : listed(names(list), "and") || "calls";
      return text.charAt(0).toUpperCase() + text.slice(1);
    };
    const facts = [
      lost.length && [`${subject(lost)} were not counted.`, "In this run no budget stopped them."],
      named("short").length && [`${subject(named("short"))} were counted too low or too late.`, factor > 1 && `Your gateway stopped when the bill stood between ${trim(low, 1)} and ${trim(factor, 1)} times the cap.`],
      named("late").length && [`${subject(named("late"))} were counted late.`, "All that you send before your gateway has counted gets through. How much that is depends on the delay, so it is not in this estimate."],
      race && ["Calls at the same time were not held back.",
        race > 0.995 ? "In a burst, every call that should have been stopped got through." : `In a burst, ${Math.round(race * 100)}% of the calls that should have been stopped got through.`],
      lastCall && ["The last call got through although it no longer fitted.", "That is at most one more call than your budget allows."],
      !raceMeasured && ["Calls at the same time: not tested in this run.", "They are not in this estimate."],
    ].filter(Boolean);
    const measured = h("div", { class: "measured" }, facts.map(([lead, rest]) => h("p", {}, h("strong", {}, lead), rest ? " " + rest : "")));

    // -- the reader's numbers --

    const fields = [
      { id: "budget", label: "Your budget", unit: "$", value: 50, max: 1e9 },
      (race || lastCall) && { id: "cost", label: "One of your calls costs", unit: "$", value: 0.02, max: 1e6 },
      race && { id: "together", label: "Calls that run at the same time", unit: "", value: 30, max: 1e6, whole: true },
      // No default: nobody measured this number, and a guess would look like a result.
      lost.length && !nothingCounted && { id: "share", label: `How many of your calls are ${listed(names(lost), "or")}?`, unit: "%", value: "", max: 100, optional: true, hint: "From 0 to 100. Leave it empty if you do not know." },
    ].filter(Boolean);
    const unit = (f) => h("span", { class: "unit", "aria-hidden": "true" }, f.unit);
    for (const f of fields) {
      const id = "size-" + f.id;
      f.input = h("input", {
        type: "number", id, inputmode: "decimal", step: "any", min: 0, max: f.max, value: f.value,
        "aria-describedby": `${f.hint ? id + "-hint " : ""}${id}-error`, autocomplete: "off",
      });
      f.error = h("span", { class: "error", id: id + "-error" });
      f.node = h("div", { class: "field" }, h("label", { for: id }, f.label),
        h("span", { class: "box" }, f.unit === "$" && unit(f), f.input, f.unit === "%" && unit(f)),
        f.hint && h("small", { class: "hint", id: id + "-hint" }, f.hint), f.error);
    }
    const form = h("form", { class: "inputs", novalidate: true }, fields.map((f) => f.node));
    const chart = s("svg", { class: "size-chart", role: "img", style: "display:block;width:100%;height:auto" });
    const sum = h("p", { class: "size-sum", "aria-live": "polite" }), how = h("div", { class: "how" });
    const outcome = h("div", { class: "outcome" }, chart, sum, how);
    root.replaceChildren(measured, form, outcome);

    function check(f) {
      const text = f.input.value.trim(), v = text === "" ? NaN : Number(text);
      f.now = null;
      if (f.optional && text === "" && !(f.input.validity && f.input.validity.badInput)) return "";
      if (!Number.isFinite(v)) return `Enter a number, for example ${f.value || 20}.`;
      if (f.optional ? v < 0 : v <= 0) return f.optional ? "Enter 0 or more." : "Enter a number above 0.";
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
        how.replaceChildren();
        return;
      }
      const v = Object.fromEntries(fields.map((f) => [f.id, f.now]));
      const share = nothingCounted ? 100 : lost.length ? v.share : 0; // null: not known
      const stops = v.budget * factor; // the bill at which its own count reaches the budget
      const open = share === null || share >= 100, endless = share >= 100;
      const racePart = endless ? 0 : race * v.together * v.cost || 0, lastPart = lastCall && !endless ? v.cost : 0;
      const lostPart = open ? 0 : stops / (1 - share / 100) - stops;
      const whole = stops + racePart + lastPart + lostPart, budget = usd(v.budget);
      parts = [
        { v: v.budget, fill: FITS, text: `${budget} your budget` },
        factor > 1 && { v: stops - v.budget, fill: PAST, text: `+ ${usd(v.budget * (low - 1))} to ${usd(stops - v.budget)} counted too low or too late` },
        racePart > 0 && { v: racePart, fill: PAST, text: `+ ${usd(racePart)} for calls at the same time` },
        lastPart > 0 && { v: lastPart, fill: PAST, text: `+ ${usd(lastPart)} for one more call` },
        lostPart > 0 && { v: lostPart, fill: PAST, soft: true, text: `+ ${usd(lostPart)} for calls it does not count` },
        open && { v: 0, open: true, fill: PAST, soft: true, text: share === null ? "+ ? for calls it does not count" : "+ no limit: it counts none of your calls" },
      ].filter(Boolean);
      draw();
      const strong = (text) => h("strong", {}, text);
      if (share === null) {
        sum.replaceChildren(`Your ${budget} budget lets through `, strong(usd(whole)), ", and on top of that ", strong("every call it does not count"), ". How many are those? Fill in the share.");
      } else if (open) sum.replaceChildren(strong("Nothing stops the bill."), ` Your gateway counts none of these calls, so it never reaches the ${budget}.`);
      else if (whole === v.budget) sum.replaceChildren("With these numbers your ", strong(budget), " budget holds.");
      else if (factor > 1) sum.replaceChildren(`Your ${budget} budget would end as a bill of about `, strong(`${usd(whole - (stops - v.budget * low) / (1 - share / 100))} to ${usd(whole)}`), ".");
      else sum.replaceChildren(`Your ${budget} budget would end as a bill of ${lastPart && whole === stops + lastPart ? "at most" : "about"} `, strong(usd(whole)), ".");
      chart.setAttribute("aria-label", parts.map((p) => p.text).join(", "));
      const from = factor > 1 ? `${usd(stops)}` : budget;
      how.replaceChildren(...[
        factor > 1 && `Counted too low or too late: ${budget} × ${trim(low, 2)} to ${trim(factor, 2)}. That is the bill divided by the cap: at the first number your gateway still let a call through, at the second it stopped. It holds if the reason is a wrong price. If your gateway only counts late, the extra amount does not grow with the budget.`,
        racePart > 0 && `Calls at the same time: ${v.together} call${v.together === 1 ? "" : "s"} × ${usd(v.cost)} × ${trim(race * 100, 1)}%, the share that got through in the test = ${usd(racePart)}.`,
        lostPart > 0 && `Calls it does not count: ${from} ÷ (100% − ${trim(share, 2)}%) − ${from} = ${usd(lostPart)}. The gateway stops only when the calls it does count reach the budget.`,
        "This is an estimate. It assumes that your gateway behaves at your size as it did in this test.",
      ].filter(Boolean).map((text) => h("p", { class: "size-how" }, text)));
    }

    let drawn = 0;
    function draw() {
      if (!parts) return;
      const W = Math.floor(outcome.clientWidth - parseFloat(getComputedStyle(outcome).paddingLeft) - parseFloat(getComputedStyle(outcome).paddingRight));
      drawn = outcome.clientWidth;
      if (!(W > 60)) return;
      const n = parts.length, barH = 34, top = 2, gap = 2;
      const whole = parts.reduce((t, p) => t + p.v, 0), endless = parts.some((p) => p.open) ? W * 0.38 : 0;
      // A part never gets thinner than 3 px, or it could not be seen. The open part has no length: it fades out.
      const widths = parts.map((p) => (p.open ? endless : Math.max(3, (p.v / whole) * (W - endless - gap * (n - 1)))));
      const excess = widths.reduce((a, b) => a + b, 0) + gap * (n - 1) - W;
      widths[widths.indexOf(Math.max(...widths))] -= Math.max(0, excess);
      let left = 0;
      const marks = parts.map((p, i) => {
        const m = { x: left, w: widths[i], mid: left + widths[i] / (p.open ? 4 : 2), text: p.text, wide: widthOf(p.text, 600) };
        left += widths[i] + gap;
        return m;
      });
      // Every label hangs below its part on a line. Try the orders and sides until no line runs through a label.
      const orders = (rest) => (rest.length < 2 ? [rest] : rest.flatMap((k, i) => orders([...rest.slice(0, i), ...rest.slice(i + 1)]).map((o) => [k, ...o])));
      const spots = (m) => [m.mid - 6, m.mid - m.wide + 6, clamp(m.mid - m.wide / 2, 0, Math.max(0, W - m.wide))].filter((x) => x >= -1 && x + m.wide <= W + 1);
      let best = null;
      const tryAll = (order, i, xs) => {
        if (best) return;
        if (i === n) {
          const clash = marks.some((a, j) => marks.some((b, k) => j !== k && order[j] > order[k] && a.mid > xs[k] - 4 && a.mid < xs[k] + b.wide + 4));
          if (!clash) best = { order, xs };
          return;
        }
        for (const x of spots(marks[i])) tryAll(order, i + 1, [...xs, x]);
      };
      const all = orders(marks.map((_, i) => i));
      all.forEach((o) => tryAll(o, 0, []));
      best = best || { order: all[0], xs: marks.map((m) => clamp(m.mid - m.wide / 2, 0, Math.max(0, W - m.wide))) };
      const rowY = (i) => top + barH + 26 + best.order[i] * 22;
      const nodes = marks.flatMap((m, i) => [
        line(m.mid, top + barH, m.mid, rowY(i) - 12, { stroke: SOFT }),
        s("g", { mask: parts[i].open ? "url(#fade)" : null }, box(m.x, top, m.w, barH, { fill: parts[i].fill }), parts[i].soft && box(m.x, top, m.w, barH, { fill: "url(#hatch)" })),
        label(best.xs[i], rowY(i), m.text, { "font-weight": 600, "stroke-width": 0 }),
      ]);
      const open = marks[n - 1];
      sized(chart, W, top + barH + 26 + (n - 1) * 22 + 8);
      chart.replaceChildren(s("defs", {},
        s("pattern", { id: "hatch", width: 6, height: 6, patternUnits: "userSpaceOnUse", patternTransform: "rotate(45)" }, line(0, 0, 0, 6, { stroke: "#fff", "stroke-width": 3, opacity: 0.45 })),
        s("linearGradient", { id: "fading" }, s("stop", { offset: 0.25, "stop-color": "#fff" }), s("stop", { offset: 1, "stop-color": "#000" })),
        s("mask", { id: "fade", maskUnits: "userSpaceOnUse", x: open.x, y: 0, width: open.w, height: top + barH }, box(open.x, 0, open.w, top + barH, { fill: "url(#fading)" }))),
      ...nodes);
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
