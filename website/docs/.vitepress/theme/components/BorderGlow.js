import { R, j, le, ie, de, g, r, d, H, ue, e, $ } from "../runtime.js";
const Vt = { class: "border-glow__content" };
const Rt = {
  __name: "BorderGlow",
  props: {
    className: { type: String, default: "" },
    edgeSensitivity: { type: Number, default: 30 },
    glowColor: { type: String, default: "40 80 80" },
    backgroundColor: { type: String, default: "#060010" },
    borderRadius: { type: Number, default: 28 },
    glowRadius: { type: Number, default: 40 },
    glowIntensity: { type: Number, default: 1 },
    coneSpread: { type: Number, default: 25 },
    animated: { type: Boolean, default: !1 },
    loop: { type: Boolean, default: !1 },
    loopDelay: { type: Number, default: 900 },
    interactive: { type: Boolean, default: !0 },
    colors: { type: Array, default: () => ["#c084fc", "#f472b6", "#38bdf8"] },
    fillOpacity: { type: Number, default: 0.5 },
    hoverBorderOpacity: { type: Number, default: 0 },
    baseBorderOpacity: { type: Number, default: 0 },
    baseBorderGradient: { type: String, default: "" },
    hoverGlowFloor: { type: Number, default: 0 },
    startOnView: { type: Boolean, default: !1 },
    viewRootMargin: { type: String, default: "0px 0px -12% 0px" },
    viewThreshold: { type: Number, default: 0.18 },
    visibleTransitionMs: { type: Number, default: 250 },
    hiddenTransitionMs: { type: Number, default: 750 },
    ambientVisibleTransitionMs: { type: Number, default: 220 },
    ambientHiddenTransitionMs: { type: Number, default: 550 },
    sweepRampDuration: { type: Number, default: 500 },
  },
  setup(i) {
    const n = i,
      t = [
        "80% 55%",
        "69% 34%",
        "8% 6%",
        "41% 38%",
        "86% 85%",
        "82% 18%",
        "51% 4%",
      ],
      s = [0, 1, 2, 0, 1, 2, 1],
      a = j(null),
      l = j(!1),
      c = j(45),
      p = j(0),
      v = j(!1),
      k = j(!n.animated),
      x = j(!n.startOnView),
      _ = [];
    let w = 0,
      T = null;
    function D(J) {
      const W = J.match(/([\d.]+)\s*([\d.]+)%?\s*([\d.]+)%?/);
      return W
        ? { h: parseFloat(W[1]), s: parseFloat(W[2]), l: parseFloat(W[3]) }
        : { h: 40, s: 80, l: 80 };
    }
    function C(J, W) {
      const { h: Z, s: se, l: ae } = D(J),
        ye = `${Z}deg ${se}% ${ae}%`;
      return [
        [0, 0, 0, 1, 100, !0],
        [0, 0, 1, 0, 60, !0],
        [0, 0, 3, 0, 50, !0],
        [0, 0, 6, 0, 40, !0],
        [0, 0, 15, 0, 30, !0],
        [0, 0, 25, 2, 20, !0],
        [0, 0, 50, 2, 10, !0],
        [0, 0, 1, 0, 60, !1],
        [0, 0, 3, 0, 50, !1],
        [0, 0, 6, 0, 40, !1],
        [0, 0, 15, 0, 30, !1],
        [0, 0, 25, 2, 20, !1],
        [0, 0, 50, 2, 10, !1],
      ]
        .map(([fe, _e, Je, Ge, We, la]) => {
          const Xe = Math.min(We * W, 100);
          return `${la ? "inset " : ""}${fe}px ${_e}px ${Je}px ${Ge}px hsl(${ye} / ${Xe}%)`;
        })
        .join(", ");
    }
    function V(J) {
      return 1 - Math.pow(1 - J, 3);
    }
    function U(J) {
      return J * J * J;
    }
    function b(J) {
      return J;
    }
    function m({
      start: J = 0,
      end: W = 100,
      duration: Z = 1e3,
      delay: se = 0,
      ease: ae = V,
      onUpdate: ye,
      onEnd: he,
    }) {
      if (typeof window > "u") return () => {};
      const fe = performance.now() + se;
      let _e = 0,
        Je = 0,
        Ge = !1;
      function We() {
        if (Ge) return;
        const la = performance.now() - fe,
          Xe = Math.min(la / Z, 1);
        if ((ye(J + (W - J) * ae(Xe)), Xe < 1)) {
          _e = requestAnimationFrame(We);
          return;
        }
        he == null || he();
      }
      return (
        (Je = window.setTimeout(() => {
          _e = requestAnimationFrame(We);
        }, se)),
        () => {
          ((Ge = !0), window.clearTimeout(Je), cancelAnimationFrame(_e));
        }
      );
    }
    function h(J) {
      const W = [];
      for (let Z = 0; Z < 7; Z += 1) {
        const se = J[Math.min(s[Z], J.length - 1)];
        W.push(`radial-gradient(at ${t[Z]}, ${se} 0px, transparent 50%)`);
      }
      return (W.push(`linear-gradient(${J[0]} 0 100%)`), W);
    }
    function B(J) {
      const { width: W, height: Z } = J.getBoundingClientRect();
      return [W / 2, Z / 2];
    }
    function Y(J, W, Z) {
      const [se, ae] = B(J),
        ye = W - se,
        he = Z - ae;
      let fe = 1 / 0,
        _e = 1 / 0;
      return (
        ye !== 0 && (fe = se / Math.abs(ye)),
        he !== 0 && (_e = ae / Math.abs(he)),
        Math.min(Math.max(1 / Math.min(fe, _e), 0), 1)
      );
    }
    function u(J, W, Z) {
      const [se, ae] = B(J),
        ye = W - se,
        he = Z - ae;
      if (ye === 0 && he === 0) return 0;
      let fe = Math.atan2(he, ye) * (180 / Math.PI) + 90;
      return (fe < 0 && (fe += 360), fe);
    }
    function oe(J) {
      if (!n.interactive) return;
      const W = a.value;
      if (!W) return;
      const Z = W.getBoundingClientRect(),
        se = J.clientX - Z.left,
        ae = J.clientY - Z.top;
      ((p.value = Y(W, se, ae)), (c.value = u(W, se, ae)));
    }
    function ce() {
      n.interactive && (l.value = !0);
    }
    function pe() {
      l.value = !1;
    }
    function ee() {
      (_.splice(0).forEach((J) => J()), window.clearTimeout(w));
    }
    function S() {
      (T == null || T.disconnect(), (T = null));
    }
    function O() {
      if (typeof window > "u" || !n.startOnView || x.value) return;
      const J = a.value;
      if (J) {
        if (!("IntersectionObserver" in window)) {
          x.value = !0;
          return;
        }
        (S(),
          (T = new IntersectionObserver(
            ([W]) => {
              W != null && W.isIntersecting && ((x.value = !0), S());
            },
            { rootMargin: n.viewRootMargin, threshold: n.viewThreshold },
          )),
          T.observe(J));
      }
    }
    function te({ markIntroDone: J = !1 } = {}) {
      if ((ee(), typeof window > "u")) return;
      const W = (ae) => {
          _.push(ae);
        },
        Z = 110,
        se = 465;
      if (((v.value = !0), (c.value = Z), n.loop)) {
        ((p.value = 1),
          W(
            m({
              ease: b,
              duration: 3200,
              onUpdate: (ae) => {
                c.value = (se - Z) * (ae / 100) + Z;
              },
              onEnd: () => {
                (J && (k.value = !0),
                  (w = window.setTimeout(() => {
                    te();
                  }, n.loopDelay)));
              },
            }),
          ));
        return;
      }
      (W(
        m({
          duration: n.sweepRampDuration,
          onUpdate: (ae) => {
            p.value = ae / 100;
          },
        }),
      ),
        W(
          m({
            ease: U,
            duration: 1500,
            end: 50,
            onUpdate: (ae) => {
              c.value = (se - Z) * (ae / 100) + Z;
            },
          }),
        ),
        W(
          m({
            ease: V,
            delay: 1500,
            duration: 2250,
            start: 50,
            end: 100,
            onUpdate: (ae) => {
              c.value = (se - Z) * (ae / 100) + Z;
            },
          }),
        ),
        W(
          m({
            ease: U,
            delay: 2500,
            duration: 1500,
            start: 100,
            end: 0,
            onUpdate: (ae) => {
              p.value = ae / 100;
            },
            onEnd: () => {
              ((v.value = !1),
                J && (k.value = !0),
                n.loop &&
                  (w = window.setTimeout(() => {
                    te();
                  }, n.loopDelay)));
            },
          }),
        ));
    }
    (le(
      () => [n.animated, n.loop, n.startOnView, x.value],
      ([J, W, Z, se]) => {
        if (!(typeof window > "u")) {
          if (!J && !W) {
            (ee(), (v.value = !1), (k.value = !0));
            return;
          }
          if (Z && !se) {
            (ee(), (v.value = !1), (k.value = !J));
            return;
          }
          ((k.value = !J), te({ markIntroDone: J }));
        }
      },
      { immediate: !0 },
    ),
      le(
        () => n.startOnView,
        (J) => {
          ((x.value = !J), J ? O() : S());
        },
      ),
      ie(() => {
        O();
      }),
      de(() => {
        (ee(), S());
      }));
    const K = g(() => n.edgeSensitivity + 20),
      N = g(() => l.value || v.value),
      I = g(() => (l.value ? Math.max(p.value, n.hoverGlowFloor) : p.value)),
      M = g(() =>
        N.value ? Math.max(0, (I.value * 100 - K.value) / (100 - K.value)) : 0,
      ),
      X = g(() =>
        N.value
          ? Math.max(
              0,
              (I.value * 100 - n.edgeSensitivity) / (100 - n.edgeSensitivity),
            )
          : 0,
      ),
      ne = g(() => h(n.colors)),
      Ve = g(() => ne.value.map((J) => `${J} border-box`)),
      Ue = g(() => ne.value.map((J) => `${J} padding-box`)),
      ia = g(() => `${c.value.toFixed(3)}deg`),
      ra = g(() =>
        N.value
          ? `opacity ${n.visibleTransitionMs}ms ease-out`
          : `opacity ${n.hiddenTransitionMs}ms ease-in-out`,
      ),
      ut = g(() => ({
        background: n.backgroundColor,
        borderRadius: `${n.borderRadius}px`,
        transform: "translate3d(0, 0, 0.01px)",
        boxShadow:
          "rgba(0, 0, 0, 0.1) 0 1px 2px, rgba(0, 0, 0, 0.1) 0 2px 4px, rgba(0, 0, 0, 0.1) 0 4px 8px, rgba(0, 0, 0, 0.1) 0 8px 16px, rgba(0, 0, 0, 0.1) 0 16px 32px, rgba(0, 0, 0, 0.1) 0 32px 64px",
      })),
      La = g(
        () =>
          `conic-gradient(from ${ia.value} at center, black ${n.coneSpread}%, transparent ${n.coneSpread + 15}%, transparent ${100 - n.coneSpread - 15}%, black ${100 - n.coneSpread}%)`,
      ),
      pt = g(() => ({
        border: "1px solid transparent",
        background: [
          `linear-gradient(${n.backgroundColor} 0 100%) padding-box`,
          "linear-gradient(rgb(255 255 255 / 0%) 0% 100%) border-box",
          ...Ve.value,
        ].join(", "),
        opacity: M.value,
        maskImage: La.value,
        WebkitMaskImage: La.value,
        transition: ra.value,
      })),
      vt = g(() => ({
        border: "1px solid transparent",
        background: [
          `linear-gradient(${n.backgroundColor} 0 100%) padding-box`,
          ...(n.baseBorderGradient
            ? [`${n.baseBorderGradient} border-box`]
            : Ve.value),
        ].join(", "),
        opacity: l.value ? n.hoverBorderOpacity : n.baseBorderOpacity,
        transition: N.value
          ? `opacity ${n.ambientVisibleTransitionMs}ms ease-out`
          : `opacity ${n.ambientHiddenTransitionMs}ms ease-in-out`,
      })),
      Da = g(() =>
        [
          "linear-gradient(to bottom, black, black)",
          "radial-gradient(ellipse at 50% 50%, black 40%, transparent 65%)",
          "radial-gradient(ellipse at 66% 66%, black 5%, transparent 40%)",
          "radial-gradient(ellipse at 33% 33%, black 5%, transparent 40%)",
          "radial-gradient(ellipse at 66% 33%, black 5%, transparent 40%)",
          "radial-gradient(ellipse at 33% 66%, black 5%, transparent 40%)",
          `conic-gradient(from ${ia.value} at center, transparent 5%, black 15%, black 85%, transparent 95%)`,
        ].join(", "),
      ),
      mt = g(() => ({
        border: "1px solid transparent",
        background: Ue.value.join(", "),
        maskImage: Da.value,
        WebkitMaskImage: Da.value,
        maskComposite: "subtract, add, add, add, add, add",
        WebkitMaskComposite:
          "source-out, source-over, source-over, source-over, source-over, source-over",
        opacity: M.value * n.fillOpacity,
        mixBlendMode: "soft-light",
        transition: ra.value,
      })),
      Ea = g(
        () =>
          `conic-gradient(from ${ia.value} at center, black 2.5%, transparent 10%, transparent 90%, black 97.5%)`,
      ),
      ht = g(() => ({
        inset: `-${n.glowRadius}px`,
        maskImage: Ea.value,
        WebkitMaskImage: Ea.value,
        opacity: X.value,
        mixBlendMode: "plus-lighter",
        transition: ra.value,
      })),
      ft = g(() => ({
        inset: `${n.glowRadius}px`,
        boxShadow: C(n.glowColor, n.glowIntensity),
      }));
    return (J, W) => (
      r(),
      d(
        "div",
        {
          ref_key: "cardRef",
          ref: a,
          class: H([
            "border-glow",
            [i.className, { "border-glow--intro-done": k.value }],
          ]),
          style: ue(ut.value),
          onPointermove: oe,
          onPointerenter: ce,
          onPointerleave: pe,
        },
        [
          e(
            "div",
            { class: "border-glow__ambient", style: ue(vt.value) },
            null,
            4,
          ),
          e(
            "div",
            { class: "border-glow__border", style: ue(pt.value) },
            null,
            4,
          ),
          e(
            "div",
            { class: "border-glow__fill", style: ue(mt.value) },
            null,
            4,
          ),
          e(
            "span",
            { class: "border-glow__outer", style: ue(ht.value) },
            [
              e(
                "span",
                { class: "border-glow__inner", style: ue(ft.value) },
                null,
                4,
              ),
            ],
            4,
          ),
          e("div", Vt, [$(J.$slots, "default", {}, void 0, !0)]),
        ],
        38,
      )
    );
  },
};
const Ie = R(Rt, [["__scopeId", "data-v-7b3ec14f"]]);
export { Ie, Ie as default };
