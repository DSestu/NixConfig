// The integrator's pet on its project's sidebar line: what it does, and how it
// is drawn. No page access; shared by background.js, content.js (as
// globalThis.PET) and the Node tests.
(function (root) {
  // Copied from the integrator's dashboard (integrator/internal/web/page/app.js);
  // a test fails when the two differ.
  const line = (d, cls) => ["path", { d, class: cls || "" }];
  const disc = (cx, cy, r, cls) => ["circle", { cx, cy, r, class: cls }];
  const group = (attrs, ...parts) => ["g", attrs, ...parts];
  const HEAD = line("M-24 8V-12A24 24 0 0 1 24 -12V8Q24 15 17 15H-17Q-24 15 -24 8Z", "skin");
  const EYES = (y) => [disc(-9, y, 4.5, "dark"), disc(9, y, 4.5, "dark")];
  const POSES = {
    merge: [line("M-47 49Q-45 24 -31 10", "yarn"), line("M47 49Q45 24 31 10", "yarn"), group({ class: "tug" }, line("M-18 12Q-30 20 -31 8")), group({ class: "tug back" }, line("M18 12Q30 20 31 8")), HEAD, ...EYES(-3), line("M-9 16Q-10 26 -5 32M9 16Q10 26 5 32")],
    test: [line("M-14 16Q-18 28 -26 30M-2 16V32M10 16Q12 27 18 32"), HEAD, disc(-8, -6, 4.5, "dark"), line("M5 -6H13", "face"), group({ class: "scan" }, line("M18 14Q34 20 33 10"), disc(33, -3, 13, "lens"), line("M26 -3H40"))],
    land: [...[0, 1, 2].map((i) => line("M-12 43L0 32L12 43", `rise r${i}`)), group({ class: "push" }, line("M-18 0Q-34 -10 -26 -35M18 0Q34 -10 26 -35"), HEAD, ...EYES(-14), line("M-6 3H6", "face"), ["rect", { x: -36, y: -49, width: 72, height: 13, rx: 4, class: "skin" }])],
    think: [line("M-14 16Q-24 22 -16 29M0 16Q-6 25 2 31M14 16Q24 22 16 29"), HEAD, disc(-9, -9, 8, "pale"), disc(9, -9, 8, "pale"), group({ class: "look" }, disc(-9, -9, 3.8, "ink"), disc(9, -9, 3.8, "ink")), group({ class: "turn" }, disc(0, -46, 4.5, "ink"), disc(41, 23, 4.5, "ink"), disc(-41, 23, 4.5, "ink"))],
    idle: [group({ transform: "translate(0 12)" }, line("M-18 13Q-30 22 -40 20M18 13Q30 22 40 20M-7 15Q-10 22 -18 22M7 15Q10 22 18 22"), HEAD, line("M-14 -5q5 5 10 0M4 -5q5 5 10 0", "face"))],
    stopped: [group({ transform: "rotate(-14) translate(0 6)" }, line("M-16 15L-22 34M-5 16L-7 36M7 16L8 36M17 15L24 32"), HEAD, line("M-13 -13l8 8m0 -8l-8 8M5 -13l8 8m0 -8l-8 8", "face"))],
  };
  // end of the copy

  const DOING = {
    merge: ["merge", "Merging"],
    sync: ["merge", "Syncing"],
    test: ["test", "Testing"],
    blame: ["test", "Checking"],
    land: ["land", "Landing"],
  };
  // T3's own status of the thread (PC.statusKind) that means "the user must act".
  const ASKS = new Set(["approval", "input", "action"]);

  // The dashboard's state, cut down to what the sidebar needs. Agent titles
  // and summaries stay behind.
  function briefs(update) {
    return update.changed.flatMap(({ alive, snapshot }) => {
      const self = snapshot?.agents?.find((a) => a.integrator);
      const now = snapshot?.glance?.now;
      if (!alive || !self?.threadId || !now) return [];
      const topic = now.doing?.topic;
      return [{
        threadId: self.threadId,
        link: self.link,
        kind: now.kind,
        reason: now.reason,
        command: now.doing?.command ?? null,
        topic: topic ? snapshot.plan?.topics?.find((t) => t.id === topic)?.title || topic : null,
      }];
    });
  }

  // Pose, a word for the line and more for the tooltip, or null when there is no thread to show.
  function look(brief, status) {
    if (brief.kind === "stopped") return brief.reason === "t3" ? { pose: "stopped", text: "Stopped" } : null;
    if (brief.kind === "you" || brief.reason === "you" || ASKS.has(status)) return { pose: "idle", text: "Needs you", asks: true };
    const doing = brief.kind === "command" && DOING[brief.command];
    if (doing) return { pose: doing[0], text: doing[1], topic: brief.topic };
    if (brief.kind === "waiting") return { pose: "think", text: "Working" };
    if (["thinking", "soon"].includes(brief.kind)) return { pose: "think", text: "Thinking" };
    return { pose: "idle", text: "Idle" };
  }

  const api = { POSES, briefs, look };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.PET = api;
})(globalThis);
