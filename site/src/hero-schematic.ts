const SVG_NS = "http://www.w3.org/2000/svg";

function el<K extends keyof SVGElementTagNameMap>(
  tag: K,
  attrs: Record<string, string | number> = {},
): SVGElementTagNameMap[K] {
  const node = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    node.setAttribute(k, String(v));
  }
  return node;
}

interface DotCell {
  rect: SVGRectElement;
  diag: number;
}

export interface HeroSchematicController {
  triggerBranch: (branch: "vm1" | "vm2") => void;
  destroy: () => void;
}

/**
 * Renders and animates the Swiss-industrial Hero schematic SVG:
 * Intake rail (TRIGGERS · WEBHOOKS · CRON) -> EDGE router node ->
 * parallel isolated sandbox chambers (VM-01 // CODEX & VM-02 // CLAUDE · AGY) ->
 * converging burnt-orange Draft PR output block (factory/* · DRAFT PR).
 */
export function mountHeroSchematic(container: HTMLElement): HeroSchematicController {
  container.innerHTML = "";

  const svg = el("svg", {
    viewBox: "0 0 760 440",
    class: "hero-schematic-svg",
    role: "img",
    "aria-label":
      "Open Software Factory schematic: webhooks and cron triggers enter EDGE router, fan out to isolated VM-01 (Codex) and VM-02 (Claude Code and Antigravity) sandboxes, and converge into a verified Draft PR.",
  });

  // 1. Containment dashed boundary around both VMs (with overshot corners matching drafting specs)
  const boundaryGroup = el("g", { class: "schem-boundary" });
  boundaryGroup.append(
    el("line", { x1: 294, y1: 36, x2: 546, y2: 36 }),
    el("line", { x1: 294, y1: 404, x2: 546, y2: 404 }),
    el("line", { x1: 312, y1: 16, x2: 312, y2: 424 }),
    el("line", { x1: 528, y1: 16, x2: 528, y2: 424 }),
    el("line", { x1: 312, y1: 220, x2: 528, y2: 220 }),
  );
  svg.appendChild(boundaryGroup);

  // 2. Intake bracket & double rail -> EDGE router
  svg.append(
    el("path", {
      d: "M 14 196 H 32 V 244 H 14",
      class: "schem-rail-thin",
    }),
    el("path", { d: "M 32 213 H 215", class: "schem-rail" }),
    el("path", { d: "M 32 227 H 215", class: "schem-rail" }),
    el("path", { d: "M 32 220 H 215", class: "schem-dash" }),
  );

  // 3. Branching double rails from EDGE -> VM-01 & VM-02
  svg.append(
    // Upper branch double rails
    el("path", { d: "M 230 212 L 274 112 H 356", class: "schem-rail" }),
    el("path", { d: "M 236 220 L 282 124 H 356", class: "schem-rail" }),
    el("path", { d: "M 233 216 L 278 118 H 356", class: "schem-dash" }),
    // Lower branch double rails
    el("path", { d: "M 236 220 L 282 316 H 356", class: "schem-rail" }),
    el("path", { d: "M 230 228 L 274 328 H 356", class: "schem-rail" }),
    el("path", { d: "M 233 224 L 278 322 H 356", class: "schem-dash" }),
  );

  // 4. Hidden animation centerlines queried via getPointAtLength()
  const intakeTrack = el("path", { d: "M 32 220 H 224", class: "schem-hidden-track" });
  const vm1InTrack = el("path", { d: "M 224 220 L 278 118 H 358", class: "schem-hidden-track" });
  const vm2InTrack = el("path", { d: "M 224 220 L 278 322 H 358", class: "schem-hidden-track" });
  const vm1OutTrack = el("path", { d: "M 482 118 H 532 L 592 220", class: "schem-hidden-track" });
  const vm2OutTrack = el("path", { d: "M 482 322 H 532 L 592 220", class: "schem-hidden-track" });
  const prOutTrack = el("path", { d: "M 592 220 H 656", class: "schem-hidden-track" });
  svg.append(intakeTrack, vm1InTrack, vm2InTrack, vm1OutTrack, vm2OutTrack, prOutTrack);

  // 5. Exit rails converging into Draft PR square
  svg.append(
    el("path", { d: "M 482 118 H 532 L 588 214", class: "schem-rail-thin" }),
    el("path", { d: "M 482 322 H 532 L 588 226", class: "schem-rail-thin" }),
    el("line", { x1: 598, y1: 220, x2: 656, y2: 220, class: "schem-accent-rail" }),
  );

  // 6. Isolated Sandbox Chambers (VM-01 & VM-02)
  const buildChamber = (yTop: number, label: string, labelBelow: boolean, id: "vm1" | "vm2") => {
    const group = el("g", {
      class: "schem-chamber",
      "data-chamber": id,
      tabindex: "0",
      role: "button",
      "aria-label": `Trigger pulse through ${label}`,
    });
    const outer = el("rect", {
      x: 358,
      y: yTop,
      width: 124,
      height: 124,
      class: "schem-chamber-outer",
    });
    const inner = el("rect", {
      x: 365,
      y: yTop + 7,
      width: 110,
      height: 110,
      class: "schem-chamber-inner",
    });
    group.append(outer, inner);

    const dots: DotCell[] = [];
    const cols = 13;
    const rows = 13;
    const xStart = 374;
    const yStart = yTop + 16;
    const step = 7.6;
    for (let r = 0; r < rows; r++) {
      for (let c = 0; c < cols; c++) {
        const dot = el("rect", {
          x: (xStart + c * step).toFixed(1),
          y: (yStart + r * step).toFixed(1),
          width: 2.2,
          height: 2.2,
          class: "schem-dot",
        });
        dots.push({ rect: dot, diag: r + c });
        group.appendChild(dot);
      }
    }

    const inPort = el("circle", {
      cx: 358,
      cy: yTop + 62,
      r: 4,
      class: "schem-port",
    });
    const outPort = el("circle", {
      cx: 482,
      cy: yTop + 62,
      r: 4,
      class: "schem-port",
    });
    const caption = el("text", {
      x: 420,
      y: labelBelow ? yTop + 144 : yTop - 14,
      "text-anchor": "middle",
      class: "schem-label",
    });
    caption.textContent = label;

    group.append(inPort, outPort, caption);
    svg.appendChild(group);
    return { group, outer, inPort, outPort, dots };
  };

  const vm1 = buildChamber(56, "VM-01 // CODEX", false, "vm1");
  const vm2 = buildChamber(260, "VM-02 // CLAUDE · AGY", true, "vm2");

  // 7. Junction nodes + Labels
  const edgeRing = el("circle", { cx: 224, cy: 220, r: 9.5, class: "schem-edge-node" });
  const edgePulseRing = el("circle", { cx: 224, cy: 220, r: 9.5, class: "schem-edge-pulse" });
  const mergeDot = el("circle", { cx: 592, cy: 220, r: 4.5, class: "schem-port" });

  const triggersText = el("text", { x: 124, y: 196, "text-anchor": "middle", class: "schem-label schem-label-intake" });
  triggersText.textContent = "TRIGGERS · WEBHOOKS · CRON";

  const edgeText = el("text", { x: 224, y: 248, "text-anchor": "middle", class: "schem-label" });
  edgeText.textContent = "EDGE";

  const prHalo = el("rect", {
    x: 656,
    y: 195,
    width: 50,
    height: 50,
    class: "schem-pr-halo",
  });
  const prSquare = el("rect", {
    x: 656,
    y: 195,
    width: 50,
    height: 50,
    class: "schem-pr-square",
  });
  const prLabel = el("text", { x: 681, y: 268, "text-anchor": "middle", class: "schem-label schem-label-pr" });
  prLabel.textContent = "factory/* · DRAFT PR";

  svg.append(edgeRing, edgePulseRing, mergeDot, triggersText, edgeText, prHalo, prSquare, prLabel);

  // 8. Moving packet glyphs
  const packetGlow = el("circle", { cx: -20, cy: -20, r: 6.5, class: "schem-packet-halo" });
  const packetCore = el("circle", { cx: -20, cy: -20, r: 3.4, class: "schem-packet" });
  svg.append(packetGlow, packetCore);

  container.appendChild(svg);

  // Interactive handlers on chambers & EDGE node
  const reducedMotion =
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(prefers-reduced-motion: reduce)").matches;

  let activeBranch: "vm1" | "vm2" = "vm1";
  let cycleStart = performance.now();
  const CYCLE_MS = 4600;

  const setPacket = (pt: DOMPoint | null, orange: boolean) => {
    if (!pt) {
      packetCore.setAttribute("opacity", "0");
      packetGlow.setAttribute("opacity", "0");
      return;
    }
    packetCore.setAttribute("cx", pt.x.toFixed(1));
    packetCore.setAttribute("cy", pt.y.toFixed(1));
    packetGlow.setAttribute("cx", pt.x.toFixed(1));
    packetGlow.setAttribute("cy", pt.y.toFixed(1));
    packetCore.setAttribute("opacity", "1");
    packetGlow.setAttribute("opacity", "0.35");
    packetCore.setAttribute("fill", orange ? "#E86A2C" : "#F4F3EF");
    packetGlow.setAttribute("fill", orange ? "#E86A2C" : "#F4F3EF");
  };

  const resetDots = (dots: DotCell[]) => {
    for (const d of dots) {
      d.rect.style.fill = "";
      d.rect.style.opacity = "";
    }
  };

  let rafId = 0;

  const frame = (now: number) => {
    const elapsed = now - cycleStart;
    if (elapsed >= CYCLE_MS) {
      cycleStart = now - (elapsed % CYCLE_MS);
      activeBranch = activeBranch === "vm1" ? "vm2" : "vm1";
    }
    const t = (now - cycleStart) / CYCLE_MS; // 0..1
    const ch = activeBranch === "vm1" ? vm1 : vm2;
    const other = activeBranch === "vm1" ? vm2 : vm1;
    const inTrack = activeBranch === "vm1" ? vm1InTrack : vm2InTrack;
    const outTrack = activeBranch === "vm1" ? vm1OutTrack : vm2OutTrack;

    resetDots(other.dots);
    other.outer.classList.remove("is-active");
    other.inPort.classList.remove("is-active");
    other.outPort.classList.remove("is-active");

    if (t < 0.22) {
      // Beat 1: Intake rail -> EDGE
      const p = t / 0.22;
      const len = intakeTrack.getTotalLength();
      setPacket(intakeTrack.getPointAtLength(p * len), false);
      edgePulseRing.setAttribute("opacity", "0");
      prHalo.setAttribute("opacity", "0");
      ch.outer.classList.remove("is-active");
      resetDots(ch.dots);
    } else if (t < 0.44) {
      // Beat 2: EDGE pulses + packet travels down selected branch to chamber
      const p = (t - 0.22) / 0.22;
      const len = inTrack.getTotalLength();
      setPacket(inTrack.getPointAtLength(p * len), false);
      const ringOpacity = p < 0.45 ? 1 - p / 0.45 : 0;
      edgePulseRing.setAttribute("r", (9.5 + p * 12).toFixed(1));
      edgePulseRing.setAttribute("opacity", ringOpacity.toFixed(2));
      if (p > 0.85) {
        ch.inPort.classList.add("is-active");
      }
    } else if (t < 0.72) {
      // Beat 3: Sandbox chamber active, dot-matrix ripple
      const p = (t - 0.44) / 0.28;
      setPacket(null, false);
      edgePulseRing.setAttribute("opacity", "0");
      ch.outer.classList.add("is-active");
      ch.inPort.classList.add("is-active");
      const maxDiag = 24;
      const waveHead = p * (maxDiag + 6) - 2;
      for (const d of ch.dots) {
        const dist = Math.abs(d.diag - waveHead);
        if (dist < 2.2) {
          d.rect.style.fill = d.diag > 18 ? "#E86A2C" : "#F4F3EF";
          d.rect.style.opacity = "0.95";
        } else if (dist < 4.5) {
          d.rect.style.fill = "#F4F3EF";
          d.rect.style.opacity = "0.45";
        } else {
          d.rect.style.fill = "";
          d.rect.style.opacity = "";
        }
      }
      if (p > 0.78) {
        ch.outPort.classList.add("is-active");
      }
    } else if (t < 0.92) {
      // Beat 4: Verified patch exits chamber -> orange PR rail -> DRAFT PR square
      const p = (t - 0.72) / 0.2;
      resetDots(ch.dots);
      ch.outer.classList.remove("is-active");
      ch.inPort.classList.remove("is-active");
      ch.outPort.classList.add("is-active");
      if (p < 0.6) {
        const sub = p / 0.6;
        const len = outTrack.getTotalLength();
        setPacket(outTrack.getPointAtLength(sub * len), sub > 0.75);
      } else {
        const sub = (p - 0.6) / 0.4;
        const len = prOutTrack.getTotalLength();
        setPacket(prOutTrack.getPointAtLength(sub * len), true);
      }
    } else {
      // Beat 4 confirmation halo on DRAFT PR square
      const p = (t - 0.92) / 0.08;
      setPacket(null, true);
      ch.outPort.classList.remove("is-active");
      const expand = p * 12;
      prHalo.setAttribute("x", (656 - expand / 2).toFixed(1));
      prHalo.setAttribute("y", (195 - expand / 2).toFixed(1));
      prHalo.setAttribute("width", (50 + expand).toFixed(1));
      prHalo.setAttribute("height", (50 + expand).toFixed(1));
      prHalo.setAttribute("opacity", ((1 - p) * 0.75).toFixed(2));
    }

    rafId = requestAnimationFrame(frame);
  };

  if (!reducedMotion) {
    rafId = requestAnimationFrame(frame);
  }

  const triggerBranch = (branch: "vm1" | "vm2") => {
    activeBranch = branch;
    cycleStart = performance.now() - CYCLE_MS * 0.22;
  };

  for (const [id, ch] of [
    ["vm1", vm1],
    ["vm2", vm2],
  ] as const) {
    ch.group.addEventListener("click", () => triggerBranch(id));
    ch.group.addEventListener("keydown", (evt) => {
      if (evt.key === "Enter" || evt.key === " ") {
        evt.preventDefault();
        triggerBranch(id);
      }
    });
  }

  return {
    triggerBranch,
    destroy: () => {
      if (rafId) {
        cancelAnimationFrame(rafId);
      }
    },
  };
}
