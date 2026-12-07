import { R, g, r, d, P, y, e, o } from "../runtime.js";
import Ie from "./effects/LoopingGlow.vue";
const Il = { class: "glow-cta-button" };
const Ll = ["href", "target", "rel"];
const Dl = {
  __name: "GlowCtaButton",
  props: {
    href: { type: String, required: !0 },
    text: { type: String, required: !0 },
    target: { type: String, default: void 0 },
    rel: { type: String, default: void 0 },
  },
  setup(i) {
    const n = i,
      t = g(() =>
        n.rel ? n.rel : n.target === "_blank" ? "noopener noreferrer" : void 0,
      );
    return (s, a) => (
      r(),
      d("div", Il, [
        P(
          Ie,
          {
            "class-name": "glow-cta-button__glow",
            "edge-sensitivity": 0,
            "glow-color": "258 83 75",
            "background-color": "oklch(0.11 0.012 268)",
            "border-radius": 0,
            "glow-radius": 58,
            "glow-intensity": 1.7,
            "cone-spread": 28,
            animated: !0,
            colors: [
              "oklch(0.88 0.2 268)",
              "oklch(0.78 0.21 305)",
              "oklch(0.88 0.18 214)",
            ],
            "fill-opacity": 0.4,
            "base-border-opacity": 0.16,
            "hover-border-opacity": 0.68,
            "hover-glow-floor": 0.58,
            "visible-transition-ms": 720,
            "hidden-transition-ms": 900,
            "ambient-visible-transition-ms": 760,
            "ambient-hidden-transition-ms": 980,
            "sweep-ramp-duration": 1150,
            "start-on-view": "",
          },
          {
            default: y(() => [
              e(
                "a",
                {
                  class: "glow-cta-button__link",
                  href: i.href,
                  target: i.target,
                  rel: t.value,
                },
                o(i.text),
                9,
                Ll,
              ),
            ]),
            _: 1,
          },
        ),
      ])
    );
  },
};
const je = R(Dl, [["__scopeId", "data-v-57595850"]]);
export { je, je as default };
