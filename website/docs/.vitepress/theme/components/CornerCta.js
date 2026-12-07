import { R, g, r, d, e, o } from "../runtime.js";
const Cl = ["href", "target", "rel"];
const Sl = { class: "corner-cta-button__label" };
const xl = { class: "corner-cta-button__text" };
const Al = { class: "corner-cta-button__arrow", "aria-hidden": "true" };
const Tl = {
  __name: "CornerCtaButton",
  props: {
    href: { type: String, required: !0 },
    label: { type: String, required: !0 },
    text: { type: String, required: !0 },
    target: { type: String, default: void 0 },
    rel: { type: String, default: void 0 },
    arrow: { type: String, default: "→" },
  },
  setup(i) {
    const n = i,
      t = g(() =>
        n.rel ? n.rel : n.target === "_blank" ? "noopener noreferrer" : void 0,
      );
    return (s, a) => (
      r(),
      d(
        "a",
        {
          class: "corner-cta-button",
          href: i.href,
          target: i.target,
          rel: t.value,
        },
        [
          e("span", Sl, o(i.label), 1),
          e("span", xl, o(i.text), 1),
          e("b", Al, o(i.arrow), 1),
        ],
        8,
        Cl,
      )
    );
  },
};
const Be = R(Tl, [["__scopeId", "data-v-36528bb3"]]);
export { Be, Be as default };
