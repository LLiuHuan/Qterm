import { ie, de } from "../runtime.js";
const yl = { threshold: 0, rootMargin: "0px 0px -100px 0px" };
const kl = "#07070a";
const wl = "black-translucent";
function Va(i, n) {
  let t = document.head.querySelector(`meta[name="${i}"]`);
  const s = (t == null ? void 0 : t.getAttribute("content")) ?? null,
    a = !t;
  return (
    t ||
      ((t = document.createElement("meta")),
      t.setAttribute("name", i),
      document.head.appendChild(t)),
    t.setAttribute("content", n),
    () => {
      if (a) {
        t.remove();
        return;
      }
      if (s === null) {
        t.removeAttribute("content");
        return;
      }
      t.setAttribute("content", s);
    }
  );
}
function _l(i, n, t) {
  const s = new IntersectionObserver((a) => {
    a.forEach((l) => {
      l.isIntersecting &&
        (l.target.classList.add("visible"), s.unobserve(l.target));
    });
  }, t);
  return (
    document.querySelectorAll(i).forEach((a) => {
      [...(a.matches(n) ? [a] : []), ...a.querySelectorAll(n)].forEach(
        (c, p) => {
          ((c.style.transitionDelay = `${p * 0.08}s`), s.observe(c));
        },
      );
    }),
    () => s.disconnect()
  );
}
function Pl(i) {
  (i.dataset.tickerOriginalHtml || (i.dataset.tickerOriginalHtml = i.innerHTML),
    (i.innerHTML = i.dataset.tickerOriginalHtml));
}
function Ra(i) {
  document.querySelectorAll(i).forEach((n) => {
    const t = Array.from(n.querySelectorAll(":scope > div")),
      s = t[0];
    if (!s) return;
    (t.slice(1).forEach((p) => p.remove()), Pl(s));
    const a = Array.from(s.children).map((p) => p.cloneNode(!0));
    let l = 0;
    for (; s.scrollWidth < n.clientWidth && l < 8;)
      (a.forEach((p) => {
        s.appendChild(p.cloneNode(!0));
      }),
        (l += 1));
    const c = s.cloneNode(!0);
    (c.setAttribute("aria-hidden", "true"), n.appendChild(c));
  });
}
function $l(i) {
  if (!i) return () => {};
  const n = window.matchMedia(
      "(hover: hover) and (pointer: fine) and (min-width: 1101px)",
    ),
    t = window.matchMedia("(prefers-reduced-motion: reduce)");
  if (!n.matches || t.matches) return () => {};
  const s = [];
  return (
    document.querySelectorAll(i).forEach((a) => {
      let l = 0,
        c = 0,
        p = 0;
      const v = () => {
          (a.style.setProperty("--fc-tilt-x", `${c.toFixed(2)}deg`),
            a.style.setProperty("--fc-tilt-y", `${p.toFixed(2)}deg`),
            (l = 0));
        },
        k = () => {
          !n.matches ||
            t.matches ||
            (a.classList.contains("visible") &&
              (a.style.transitionDelay = "0s"),
            a.classList.add("is-pointer-tilting"));
        },
        x = (D) => {
          if (!n.matches || t.matches) {
            _();
            return;
          }
          (a.classList.contains("visible") && (a.style.transitionDelay = "0s"),
            a.classList.add("is-pointer-tilting"));
          const C = a.getBoundingClientRect(),
            V = (D.clientX - C.left) / C.width - 0.5;
          ((c = ((D.clientY - C.top) / C.height - 0.5) * -9),
            (p = V * 11),
            l || (l = requestAnimationFrame(v)));
        },
        _ = () => {
          (cancelAnimationFrame(l),
            (l = 0),
            a.classList.remove("is-pointer-tilting"),
            a.style.removeProperty("--fc-tilt-x"),
            a.style.removeProperty("--fc-tilt-y"));
        },
        w = (D) => {
          (D.relatedTarget && a.contains(D.relatedTarget)) || _();
        },
        T = (D) => {
          if (!a.classList.contains("is-pointer-tilting")) return;
          const C = a.getBoundingClientRect();
          (D.clientX < C.left ||
            D.clientX > C.right ||
            D.clientY < C.top ||
            D.clientY > C.bottom) &&
            _();
        };
      (a.addEventListener("pointerenter", k),
        a.addEventListener("pointermove", x),
        a.addEventListener("pointerleave", _),
        a.addEventListener("pointerout", w),
        document.addEventListener("pointermove", T, { passive: !0 }),
        s.push(() => {
          (_(),
            a.removeEventListener("pointerenter", k),
            a.removeEventListener("pointermove", x),
            a.removeEventListener("pointerleave", _),
            a.removeEventListener("pointerout", w),
            document.removeEventListener("pointermove", T));
        }));
    }),
    () => s.forEach((a) => a())
  );
}
function Se({
  pageClass: i = "lumen-home-page",
  containerSelector: n = "section, footer",
  revealSelector: t = ".animate-on-scroll",
  tickerSelector: s = ".feature-ticker",
  tiltSelector: a = "",
  enableTickers: l = !1,
  themeColor: c = kl,
  statusBarStyle: p = wl,
  onReady: v,
} = {}) {
  let k = () => {},
    x = () => {},
    _ = () => {},
    w = () => {},
    T = 0;
  function D() {
    (cancelAnimationFrame(T), (T = requestAnimationFrame(() => Ra(s))));
  }
  (ie(() => {
    (document.documentElement.classList.add(i),
      (x = Va("theme-color", c)),
      (_ = Va("apple-mobile-web-app-status-bar-style", p)),
      (k = _l(n, t, yl)),
      (w = $l(a)),
      l && (Ra(s), window.addEventListener("resize", D)),
      v == null || v());
  }),
    de(() => {
      (document.documentElement.classList.remove(i),
        x(),
        _(),
        k(),
        w(),
        window.removeEventListener("resize", D),
        cancelAnimationFrame(T));
    }));
}
export { Se, Se as default };
