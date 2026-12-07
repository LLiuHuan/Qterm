export {
  ref as j,
  watch as le,
  onMounted as ie,
  onUnmounted as de,
  computed as g,
  openBlock as r,
  createElementBlock as d,
  createElementVNode as e,
  normalizeStyle as ue,
  renderSlot as $,
  normalizeClass as H,
  unref as f,
  toDisplayString as o,
  Fragment as L,
  renderList as F,
  withKeys as Ke,
  createBlock as z,
  withCtx as y,
  createTextVNode as A,
  resolveDynamicComponent as re,
  createVNode as P,
  createCommentVNode as E,
  defineComponent as q,
  createStaticVNode as Q,
} from "vue";
export { useData as ya, withBase as $e } from "vitepress";
export function R(component, props) {
  const target = component.__vccOpts || component;
  for (const [key, value] of props) target[key] = value;
  return target;
}

export const sa = (load) => load();
